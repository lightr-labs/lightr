package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"engine/core"
	"engine/crypto"
)

// ExportBundle is the validated payload accepted by POST /v1/system/import.
type ExportBundle struct {
	Version   int             `json:"version,omitempty"`
	Settings  []core.Setting  `json:"settings"`
	Providers []core.Provider `json:"providers"`
	Projects  []core.Project  `json:"projects"`
	Services  []core.Service  `json:"services"`
	Envs      []core.Env      `json:"envs"`
	Domains   []core.Domain   `json:"domains"`
	Rules     []core.Rule     `json:"rules"`
	Mounts    []core.Mount    `json:"mounts"`
	Schedules []core.Schedule `json:"schedules"`
}

// ImportSummary describes planned or applied counts and validation conflicts.
type ImportSummary struct {
	DryRun    bool     `json:"dry_run"`
	Create    map[string]int `json:"create"`
	Skip      map[string]int `json:"skip"`
	Conflicts []string `json:"conflicts,omitempty"`
	Applied   bool     `json:"applied"`
}

func Import(ctx context.Context, db *core.DB, cipher *crypto.Cipher, raw []byte, dryRun bool) (ImportSummary, error) {
	var b ExportBundle
	if err := json.Unmarshal(raw, &b); err != nil {
		return ImportSummary{}, fmt.Errorf("invalid import json: %w", err)
	}
	if b.Version != 0 && b.Version != 1 {
		return ImportSummary{}, fmt.Errorf("unsupported export schema version %d", b.Version)
	}

	sum := ImportSummary{
		DryRun: dryRun,
		Create: map[string]int{},
		Skip:   map[string]int{},
	}

	projIDs := map[string]bool{}
	projNames := map[string]bool{}
	if ex, err := db.ListProjects(ctx); err == nil {
		for _, p := range ex {
			projIDs[p.ID] = true
			projNames[strings.ToLower(p.Name)] = true
		}
	}
	for _, p := range b.Projects {
		if p.ID == "" || p.Name == "" {
			sum.Conflicts = append(sum.Conflicts, "project missing id or name")
			continue
		}
		if projIDs[p.ID] {
			sum.Skip["projects"]++
			continue
		}
		if projNames[strings.ToLower(p.Name)] {
			sum.Conflicts = append(sum.Conflicts, fmt.Sprintf("project name conflict: %s", p.Name))
			continue
		}
		projIDs[p.ID] = true
		projNames[strings.ToLower(p.Name)] = true
		sum.Create["projects"]++
	}

	svcIDs := map[string]bool{}
	if ex, err := db.ListServices(ctx, "", ""); err == nil {
		for _, s := range ex {
			svcIDs[s.ID] = true
		}
	}
	for _, s := range b.Services {
		if err := core.ValidateServiceSpec(s.Kind, s.SpecJSON); err != nil {
			sum.Conflicts = append(sum.Conflicts, fmt.Sprintf("service %s invalid spec: %v", s.Name, err))
			continue
		}
		if !projIDs[s.ProjectID] {
			sum.Conflicts = append(sum.Conflicts, fmt.Sprintf("service %s references unknown project %s", s.Name, s.ProjectID))
			continue
		}
		if svcIDs[s.ID] {
			sum.Skip["services"]++
			continue
		}
		svcIDs[s.ID] = true
		sum.Create["services"]++
	}

	domHosts := map[string]bool{}
	domIDs := map[string]bool{}
	if ex, err := db.ListDomains(ctx, ""); err == nil {
		for _, d := range ex {
			domIDs[d.ID] = true
			domHosts[strings.ToLower(d.Hostname)] = true
		}
	}
	for _, d := range b.Domains {
		if !svcIDs[d.ServiceID] {
			sum.Conflicts = append(sum.Conflicts, fmt.Sprintf("domain %s references unknown service %s", d.Hostname, d.ServiceID))
			continue
		}
		if domIDs[d.ID] {
			sum.Skip["domains"]++
			continue
		}
		if domHosts[strings.ToLower(d.Hostname)] {
			sum.Conflicts = append(sum.Conflicts, fmt.Sprintf("domain hostname conflict: %s", d.Hostname))
			continue
		}
		domIDs[d.ID] = true
		domHosts[strings.ToLower(d.Hostname)] = true
		sum.Create["domains"]++
	}

	sum.Create["settings"] = len(b.Settings)
	sum.Create["providers"] = len(b.Providers)
	sum.Create["envs"] = len(b.Envs)
	sum.Create["rules"] = len(b.Rules)
	sum.Create["mounts"] = len(b.Mounts)
	sum.Create["schedules"] = len(b.Schedules)

	if len(sum.Conflicts) > 0 {
		return sum, errors.New("import validation failed with conflicts")
	}
	if dryRun {
		return sum, nil
	}

	allowedSettings := map[string]bool{
		"ui_origin": true, "hostname": true, "magic_base_domain": true, "trusted_proxies": true,
		"preview_wildcard_domain": true, "preview_wildcard_verified": true, "preview_dns_provider_id": true,
		"max_upload_bytes": true, "max_concurrent_builds": true, "build_timeout_sec": true,
		"log_retention_days": true, "log_max_mb": true, "passwordless_only": true,
	}
	for _, st := range b.Settings {
		if st.Secret || !allowedSettings[strings.ToLower(strings.TrimSpace(st.Key))] {
			return sum, fmt.Errorf("disallowed or secret setting key %q in import bundle", st.Key)
		}
		if _, err := db.SetSetting(ctx, st.Key, st.Value); err != nil {
			return sum, err
		}
	}
	for _, p := range b.Providers {
		if _, err := db.GetProvider(ctx, p.ID); err == nil {
			continue
		}
		if p.Encrypted && p.ConfigPlain != "" {
			if cipher == nil {
				return sum, errors.New("cipher required to encrypt imported provider")
			}
			ct, err := cipher.Encrypt(p.ConfigPlain, crypto.AAD("providers", "config_enc", p.ID))
			if err != nil {
				return sum, err
			}
			p.ConfigEnc = ct
			p.ConfigPlain = ""
		}
		if err := db.CreateProvider(ctx, &p); err != nil {
			return sum, err
		}
	}
	for _, p := range b.Projects {
		if _, err := db.GetProject(ctx, p.ID); err == nil {
			continue
		}
		if err := db.CreateProject(ctx, &p); err != nil {
			return sum, err
		}
	}
	for _, s := range b.Services {
		if _, err := db.GetService(ctx, s.ID); err == nil {
			continue
		}
		if err := db.CreateService(ctx, &s); err != nil {
			return sum, err
		}
	}
	for _, e := range b.Envs {
		if _, err := db.GetEnv(ctx, e.ID); err == nil {
			continue
		}
		if e.Encrypted && e.ValuePlain != "" {
			if cipher == nil {
				return sum, errors.New("cipher required to encrypt imported env")
			}
			ct, err := cipher.Encrypt(e.ValuePlain, crypto.AAD("envs", "value_enc", e.ID))
			if err != nil {
				return sum, err
			}
			e.ValueEnc = ct
			e.ValuePlain = ""
		}
		if err := db.CreateEnv(ctx, &e); err != nil {
			return sum, err
		}
	}
	for _, d := range b.Domains {
		if _, err := db.GetDomain(ctx, d.ID); err == nil {
			continue
		}
		if err := db.CreateDomain(ctx, &d); err != nil {
			return sum, err
		}
	}
	for _, r := range b.Rules {
		if _, err := db.GetRule(ctx, r.ID); err == nil {
			continue
		}
		if r.Encrypted && r.ConfigPlain != "" {
			if cipher == nil {
				return sum, errors.New("cipher required to encrypt imported rule")
			}
			ct, err := cipher.Encrypt(r.ConfigPlain, crypto.AAD("rules", "config_enc", r.ID))
			if err != nil {
				return sum, err
			}
			r.ConfigEnc = ct
			r.ConfigPlain = ""
		}
		if err := db.CreateRule(ctx, &r); err != nil {
			return sum, err
		}
	}
	for _, m := range b.Mounts {
		if _, err := db.GetMount(ctx, m.ID); err == nil {
			continue
		}
		if m.Encrypted && m.ContentPlain != "" {
			if cipher == nil {
				return sum, errors.New("cipher required to encrypt imported mount")
			}
			ct, err := cipher.Encrypt(m.ContentPlain, crypto.AAD("mounts", "content_enc", m.ID))
			if err != nil {
				return sum, err
			}
			m.ContentEnc = ct
			m.ContentPlain = ""
		}
		if err := db.CreateMount(ctx, &m); err != nil {
			return sum, err
		}
	}
	for _, sc := range b.Schedules {
		if _, err := db.GetSchedule(ctx, sc.ID); err == nil {
			continue
		}
		if err := db.CreateSchedule(ctx, &sc); err != nil {
			return sum, err
		}
	}
	sum.Applied = true
	return sum, nil
}
