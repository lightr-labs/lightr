package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"engine/core"
	"engine/jobs"
)

var leadingMajorRe = regexp.MustCompile(`^(?:pg)?(\d+)`)

// UpgradePlan describes the preflight result for upgrading any service (db, app, or compose).
type UpgradePlan struct {
	ServiceID           string   `json:"service_id"`
	Kind                string   `json:"kind"`
	Engine              string   `json:"engine"`
	UpgradeType         string   `json:"upgrade_type"` // major_db | minor_db | app | compose
	FromVersion         string   `json:"from_version"`
	ToVersion           string   `json:"to_version"`
	FromMajor           int      `json:"from_major,omitempty"`
	ToMajor             int      `json:"to_major,omitempty"`
	RequiresLogicalDump bool     `json:"requires_logical_dump"`
	QuarantineHours     int      `json:"quarantine_hours"`
	Warnings            []string `json:"warnings,omitempty"`
}

// UpgradeOutcome reports the final state produced by an executed upgrade.
type UpgradeOutcome struct {
	NewContainerID  string `json:"new_container_id"`
	NewVolume       string `json:"new_volume,omitempty"`
	OldContainerID  string `json:"old_container_id,omitempty"`
	OldVolume       string `json:"old_volume,omitempty"`
	QuarantineUntil string `json:"quarantine_until,omitempty"`
	BackupArtifact  string `json:"backup_artifact,omitempty"`
	TargetVersion   string `json:"target_version"`
	RolledBack      bool   `json:"rolled_back"`
}

// ParseMajor extracts the leading major version integer from tags like "17-alpine", "pg16", "8.4.2".
func ParseMajor(ver string) (int, bool) {
	v := strings.TrimSpace(strings.ToLower(ver))
	if idx := strings.LastIndexByte(v, ':'); idx >= 0 {
		v = v[idx+1:]
	}
	v = strings.TrimPrefix(v, "v")
	m := leadingMajorRe.FindStringSubmatch(v)
	if len(m) < 2 {
		return 0, false
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return 0, false
	}
	return n, true
}

// IsMajorBump returns true when fromVer and toVer represent different major versions.
func IsMajorBump(fromVer, toVer string) (bool, int, int) {
	fm, fok := ParseMajor(fromVer)
	tm, tok := ParseMajor(toVer)
	if !fok || !tok {
		return false, fm, tm
	}
	return tm != fm, fm, tm
}

// BuildUpgradePlan performs a non-destructive preflight classification for any service.
func BuildUpgradePlan(sv core.Service, targetVersion string, quarantineHours int) (UpgradePlan, error) {
	target := strings.TrimSpace(targetVersion)
	if target == "" {
		return UpgradePlan{}, errors.New("target_version is required")
	}
	if quarantineHours <= 0 {
		quarantineHours = 24
	}
	plan := UpgradePlan{
		ServiceID:       sv.ID,
		Kind:            sv.Kind,
		Engine:          sv.Engine,
		ToVersion:       target,
		QuarantineHours: quarantineHours,
	}
	switch sv.Kind {
	case "database":
		var sp core.DBSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		from := sp.Version
		if from == "" {
			if spec, ok := LookupDB(sv.Engine); ok {
				from = spec.DefaultVer
			}
		}
		plan.FromVersion = from
		major, fm, tm := IsMajorBump(from, target)
		plan.FromMajor, plan.ToMajor = fm, tm
		if major {
			plan.UpgradeType = "major_db"
			plan.RequiresLogicalDump = true
			plan.Warnings = append(plan.Warnings, fmt.Sprintf("major %s upgrade (%s -> %s): will take verified logical dump, restore into isolated volume, verify, and quarantine old volume for %dh", sv.Engine, from, target, quarantineHours))
			if tm < fm {
				plan.Warnings = append(plan.Warnings, "target major version is lower than current version (downgrade); verify logical dump compatibility")
			}
		} else {
			plan.UpgradeType = "minor_db"
			plan.Warnings = append(plan.Warnings, "compatible minor/patch database upgrade with safety snapshot and auto-rollback")
		}
	case "compose":
		plan.FromVersion = sv.Image
		plan.UpgradeType = "compose"
		plan.Warnings = append(plan.Warnings, "compose stack upgrade with safety snapshot and rollback on failure")
	default:
		plan.FromVersion = sv.Image
		plan.UpgradeType = "app"
	}
	return plan, nil
}

// MajorUpgradeReq carries parameters for a transactional major database upgrade.
type MajorUpgradeReq struct {
	ServiceID       string
	Network         string
	ServiceCode     string
	OldContainerID  string
	OldVolume       string
	NewVolume       string
	TargetImage     string
	TargetVersion   string
	QuarantineHours int
}

// UpgradeOps abstracts container, backup, volume, restore, verify, alias swap, and proxy sync steps
// so upgrade state transitions are strictly testable without a live Docker daemon.
type UpgradeOps interface {
	DumpLogical(ctx context.Context, emit jobs.Emit) (artifactPath string, err error)
	CreateVolume(ctx context.Context, name string) error
	RemoveVolume(ctx context.Context, name string) error
	StartCandidate(ctx context.Context, image, volumeName, network string) (containerID string, err error)
	WaitReady(ctx context.Context, containerID string) error
	RestoreLogical(ctx context.Context, containerID, artifactPath string, emit jobs.Emit) error
	VerifyCandidate(ctx context.Context, containerID string, emit jobs.Emit) error
	SwapAlias(ctx context.Context, network, oldCID, newCID, alias string) error
	StopAndRemove(ctx context.Context, containerID string) error
	SyncProxy(ctx context.Context) error
}

// RunMajorDBUpgrade executes the 5-step zero-data-loss major database upgrade pipeline.
// On any failure prior to final cutover, the candidate container and isolated volume are removed
// and the original database remains running untouched.
func RunMajorDBUpgrade(ctx context.Context, ops UpgradeOps, req MajorUpgradeReq, emit jobs.Emit) (UpgradeOutcome, error) {
	out := UpgradeOutcome{
		OldContainerID: req.OldContainerID,
		OldVolume:      req.OldVolume,
		TargetVersion:  req.TargetVersion,
	}
	log := func(stage, msg string) {
		if emit != nil {
			emit("stdout", "[stage:"+stage+"] "+msg)
		}
	}

	// 1. Verified logical dump of the running source database.
	log("backup", "taking verified logical dump of source database")
	dumpPath, err := ops.DumpLogical(ctx, emit)
	if err != nil {
		out.RolledBack = true
		return out, fmt.Errorf("upgrade aborted: logical backup failed: %w", err)
	}
	out.BackupArtifact = dumpPath
	log("backup", "logical dump verified: "+dumpPath)

	// 2. Provision fresh isolated volume and boot candidate WITHOUT live internal alias.
	log("provision", "creating isolated volume "+req.NewVolume)
	if err := ops.CreateVolume(ctx, req.NewVolume); err != nil {
		out.RolledBack = true
		return out, fmt.Errorf("upgrade aborted: create target volume: %w", err)
	}
	cleanupCandidate := func(cid string) {
		if cid != "" {
			_ = ops.StopAndRemove(context.Background(), cid)
		}
		_ = ops.RemoveVolume(context.Background(), req.NewVolume)
	}
	log("provision", "starting candidate container ("+req.TargetImage+") without live alias")
	candCID, err := ops.StartCandidate(ctx, req.TargetImage, req.NewVolume, req.Network)
	if err != nil {
		cleanupCandidate("")
		out.RolledBack = true
		return out, fmt.Errorf("upgrade aborted: start candidate: %w", err)
	}

	// 3. Wait for candidate readiness.
	log("ready", "waiting for candidate database readiness")
	if err := ops.WaitReady(ctx, candCID); err != nil {
		cleanupCandidate(candCID)
		out.RolledBack = true
		return out, fmt.Errorf("upgrade aborted: candidate readiness failed: %w", err)
	}

	// 4. Restore logical dump into candidate container & verify.
	log("restore", "restoring logical dump into candidate database")
	if err := ops.RestoreLogical(ctx, candCID, dumpPath, emit); err != nil {
		cleanupCandidate(candCID)
		out.RolledBack = true
		return out, fmt.Errorf("upgrade aborted: restore failed (source DB untouched): %w", err)
	}
	log("verify", "running automated post-restore verification checks")
	if err := ops.VerifyCandidate(ctx, candCID, emit); err != nil {
		cleanupCandidate(candCID)
		out.RolledBack = true
		return out, fmt.Errorf("upgrade aborted: post-restore verification failed (source DB untouched): %w", err)
	}

	// 5. Atomic cutover: swap permanent internal alias, sync proxy, quarantine old volume.
	log("cutover", "swapping internal DNS alias "+req.ServiceCode+" atomically")
	if req.ServiceCode != "" {
		if err := ops.SwapAlias(ctx, req.Network, req.OldContainerID, candCID, req.ServiceCode); err != nil {
			cleanupCandidate(candCID)
			out.RolledBack = true
			return out, fmt.Errorf("upgrade aborted: alias swap failed (source DB untouched): %w", err)
		}
	}
	if err := ops.SyncProxy(ctx); err != nil && emit != nil {
		emit("stderr", "[stage:cutover] proxy sync warning: "+err.Error())
	}
	if req.OldContainerID != "" {
		_ = ops.StopAndRemove(context.Background(), req.OldContainerID)
	}
	qh := req.QuarantineHours
	if qh <= 0 {
		qh = 24
	}
	out.NewContainerID = candCID
	out.NewVolume = req.NewVolume
	out.QuarantineUntil = time.Now().UTC().Add(time.Duration(qh) * time.Hour).Format(time.RFC3339)
	log("done", fmt.Sprintf("upgrade complete; old volume quarantined until %s", out.QuarantineUntil))
	return out, nil
}
