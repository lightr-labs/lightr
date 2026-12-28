package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// Thresholds defines alert threshold settings (global or per-service override).
type Thresholds struct {
	CPUWarnPct       float64 `json:"cpu_warn_pct"`
	RAMWarnPct       float64 `json:"ram_warn_pct"`
	DiskWarnPct      float64 `json:"disk_warn_pct"`
	PIDsWarnPct      float64 `json:"pids_warn_pct"`
	BreachWindow     int     `json:"breach_window"`
	CooldownSec      int     `json:"cooldown_sec"`
	RestartLoopLimit int     `json:"restart_loop_limit"`
	DownThreshold    int     `json:"down_threshold"`
}

// Replica describes one running replica container on an org bridge network.
type Replica struct {
	ID   string `json:"id"`
	IP   string `json:"ip"`
	Port int    `json:"port"`
}

func ParseReplicas(raw string) []Replica {
	var out []Replica
	if raw == "" || raw == "[]" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func MarshalReplicas(list []Replica) string {
	if len(list) == 0 {
		return "[]"
	}
	b, err := json.Marshal(list)
	if err != nil {
		return "[]"
	}
	return string(b)
}

type Service struct {
	ID           string `json:"id"`
	OrgID        string `json:"org_id"`
	NodeID       string `json:"node_id"`
	ParentID     string `json:"parent_id,omitempty"`
	ProviderID   string `json:"provider_id,omitempty"`
	RegistryID   string `json:"registry_id,omitempty"`
	Kind         string `json:"kind"`   // app, database, compose, preview
	Engine       string `json:"engine"` // auto, dockerfile, railpack, nixpacks, buildpacks, static, image, compose, postgres, mysql, mariadb, redis, mongo, valkey, clickhouse, pgvector
	Name         string `json:"name"`
	Code         string `json:"code"` // Immutable internal DNS alias: <sanitized_name>-<6_alnum>
	Environment  string `json:"environment"` // prod, staging, dev, or custom label
	SpecJSON     string `json:"-"`           // Hydrated internally from normalized service_* tables; never exposed raw.
	State        string `json:"state"`
	ContainerID  string `json:"container_id,omitempty"`
	ContainerIP  string `json:"container_ip,omitempty"`
	ReplicasJSON string `json:"-"` // Hydrated internally from service_replicas; never exposed raw.
	Port         int    `json:"port"`
	AutoPort     bool   `json:"auto_port"`
	Image        string `json:"image,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// ProxySpec configures upstream protocol and timeout tuning for Caddy reverse_proxy.
type ProxySpec struct {
	FlushInterval   int  `json:"flush_interval,omitempty"` // -1 for SSE unbuffered streaming
	WSKeepalive     bool `json:"ws_keepalive,omitempty"`
	H2C             bool `json:"h2c,omitempty"` // gRPC / HTTP/2 cleartext upstream
	DialTimeoutSec  int  `json:"dial_timeout_sec,omitempty"`
	ReadTimeoutSec  int  `json:"read_timeout_sec,omitempty"`
	WriteTimeoutSec int  `json:"write_timeout_sec,omitempty"`
}

// AppSpec holds typed configuration stored in service_apps (+ child tables).
type AppSpec struct {
	RepoURL         string            `json:"repo_url,omitempty"`
	Branch          string            `json:"branch,omitempty"`
	Dockerfile      string            `json:"dockerfile,omitempty"`
	Context         string            `json:"context,omitempty"`
	PublishDir      string            `json:"publish_dir,omitempty"`
	WatchPaths      []string          `json:"watch_paths,omitempty"`
	BuildCmd        string            `json:"build_cmd,omitempty"`
	StartCmd        string            `json:"start_cmd,omitempty"`
	PreDeployCmd    string            `json:"pre_deploy_cmd,omitempty"`
	PostDeployCmd   string            `json:"post_deploy_cmd,omitempty"`
	CustomCmd       string            `json:"custom_cmd,omitempty"`
	HealthcheckPath string            `json:"healthcheck_path,omitempty"`
	MemoryMB        int               `json:"memory_mb,omitempty"`
	CPULimit        float64           `json:"cpu_limit,omitempty"`
	PIDsLimit       int               `json:"pids_limit,omitempty"`
	RestartPolicy   string            `json:"restart_policy,omitempty"`
	Labels          map[string]string `json:"labels,omitempty"`
	ExtraNetworks   []string          `json:"extra_networks,omitempty"`
	AutoDeploy      bool              `json:"auto_deploy,omitempty"`
	PreviewEnabled  bool              `json:"preview_enabled,omitempty"`
	PreviewTemplate string            `json:"preview_template,omitempty"`
	Runtime         string            `json:"runtime,omitempty"`
	RootDir         string            `json:"root_dir,omitempty"`
	DetectedEngine  string            `json:"detected_engine,omitempty"`
	HookHash        string            `json:"hook_hash,omitempty"`
	ImageRetention  int               `json:"image_retention,omitempty"`
	Replicas        int               `json:"replicas,omitempty"`
	ShmSizeMB       int               `json:"shm_size_mb,omitempty"`
	StopGraceSec    int               `json:"stop_grace_sec,omitempty"`
	DependsOn       []string          `json:"depends_on,omitempty"`
	PublicStatus    bool              `json:"public_status,omitempty"`
	Proxy           *ProxySpec        `json:"proxy,omitempty"`
	Thresholds      *Thresholds       `json:"thresholds,omitempty"`
}

// DBSpec holds typed configuration stored in service_databases.
type DBSpec struct {
	Version        string      `json:"version,omitempty"`
	DBName         string      `json:"db_name,omitempty"`
	Username       string      `json:"username,omitempty"`
	PasswordEnc    string      `json:"password_enc,omitempty"`
	PasswordPlain  string      `json:"password_plain,omitempty"`
	Encrypted      bool        `json:"encrypted"`
	ExposeExternal   bool        `json:"expose_external,omitempty"`
	ExternalDisabled bool        `json:"external_disabled,omitempty"`
	ExternalPort     int         `json:"external_port,omitempty"`
	TLSEnabled     bool        `json:"tls_enabled,omitempty"`
	ShmSizeMB      int         `json:"shm_size_mb,omitempty"`
	VolumePath     string      `json:"volume_path,omitempty"`
	MemoryMB       int         `json:"memory_mb,omitempty"`
	CPULimit       float64     `json:"cpu_limit,omitempty"`
	PublicStatus   bool        `json:"public_status,omitempty"`
	Thresholds     *Thresholds `json:"thresholds,omitempty"`
}

// ComposeSpec holds typed configuration stored in service_composes.
type ComposeSpec struct {
	SourceType  string   `json:"source_type,omitempty"` // inline, git
	RepoURL     string   `json:"repo_url,omitempty"`
	Branch      string   `json:"branch,omitempty"`
	ComposePath string   `json:"compose_path,omitempty"`
	ComposeYAML string   `json:"compose_yaml,omitempty"`
	DependsOn   []string `json:"depends_on,omitempty"`
}

// PreviewSpec holds typed configuration stored in service_previews.
type PreviewSpec struct {
	PRNumber  int    `json:"pr_number"`
	Branch    string `json:"branch"`
	CommitSHA string `json:"commit_sha,omitempty"`
	Hostname  string `json:"hostname"`
}

func ValidateServiceSpec(kind, raw string) error {
	if raw == "" {
		raw = "{}"
	}
	switch kind {
	case "app":
		var sp AppSpec
		return json.Unmarshal([]byte(raw), &sp)
	case "database":
		var sp DBSpec
		return json.Unmarshal([]byte(raw), &sp)
	case "compose":
		var sp ComposeSpec
		return json.Unmarshal([]byte(raw), &sp)
	case "preview":
		var sp PreviewSpec
		return json.Unmarshal([]byte(raw), &sp)
	default:
		return fmt.Errorf("invalid service kind %q", kind)
	}
}

const serviceCols = `id, org_id, node_id, parent_id, provider_id, registry_id, kind, engine, name, code, environment,
	state, container_id, container_ip, port, auto_port, image, created_at, updated_at`

func scanService(sc interface{ Scan(...any) error }) (*Service, error) {
	var s Service
	var parentID, provID, regID, cid, cip, img sql.NullString
	var autoPort int
	if err := sc.Scan(
		&s.ID, &s.OrgID, &s.NodeID, &parentID, &provID, &regID, &s.Kind, &s.Engine, &s.Name, &s.Code, &s.Environment,
		&s.State, &cid, &cip, &s.Port, &autoPort, &img, &s.CreatedAt, &s.UpdatedAt,
	); err != nil {
		return nil, err
	}
	s.ParentID = parentID.String
	s.ProviderID = provID.String
	s.RegistryID = regID.String
	s.ContainerID = cid.String
	s.ContainerIP = cip.String
	s.ReplicasJSON = "[]"
	s.SpecJSON = "{}"
	if s.Environment == "" {
		s.Environment = "prod"
	}
	s.AutoPort = autoPort != 0
	s.Image = img.String
	return &s, nil
}

func (d *DB) loadServiceThreshold(ctx context.Context, svcID string) *Thresholds {
	var th Thresholds
	err := d.sql.QueryRowContext(ctx, `
		SELECT cpu_warn_pct, ram_warn_pct, disk_warn_pct, pids_warn_pct, breach_window, cooldown_sec, restart_loop_limit, down_threshold
		FROM service_thresholds WHERE service_id = ?`, svcID).
		Scan(&th.CPUWarnPct, &th.RAMWarnPct, &th.DiskWarnPct, &th.PIDsWarnPct, &th.BreachWindow, &th.CooldownSec, &th.RestartLoopLimit, &th.DownThreshold)
	if err != nil {
		return nil
	}
	return &th
}

func (d *DB) hydrateService(ctx context.Context, s *Service) {
	// Hydrate replicas from service_replicas.
	if rows, err := d.sql.QueryContext(ctx, `SELECT container_id, ip, port FROM service_replicas WHERE service_id = ? ORDER BY created_at ASC`, s.ID); err == nil {
		var reps []Replica
		for rows.Next() {
			var r Replica
			if rows.Scan(&r.ID, &r.IP, &r.Port) == nil {
				reps = append(reps, r)
			}
		}
		_ = rows.Close()
		s.ReplicasJSON = MarshalReplicas(reps)
	}
	// Hydrate typed spec from normalized child table.
	switch s.Kind {
	case "app":
		var sp AppSpec
		var autoDep, prevEn, pubSt, pWS, pH2C int
		var pFlush, pDial, pRead, pWrite int
		err := d.sql.QueryRowContext(ctx, `
			SELECT repo_url, branch, dockerfile, context, publish_dir, build_cmd, start_cmd,
			       pre_deploy_cmd, post_deploy_cmd, custom_cmd, healthcheck_path, memory_mb, cpu_limit,
			       pids_limit, restart_policy, auto_deploy, preview_enabled, preview_template, runtime,
			       root_dir, detected_engine, hook_hash, image_retention, desired_replicas, shm_size_mb,
			       stop_grace_sec, public_status, proxy_flush_interval, proxy_ws_keepalive, proxy_h2c,
			       proxy_dial_timeout_sec, proxy_read_timeout_sec, proxy_write_timeout_sec
			FROM service_apps WHERE service_id = ?`, s.ID).
			Scan(&sp.RepoURL, &sp.Branch, &sp.Dockerfile, &sp.Context, &sp.PublishDir, &sp.BuildCmd, &sp.StartCmd,
				&sp.PreDeployCmd, &sp.PostDeployCmd, &sp.CustomCmd, &sp.HealthcheckPath, &sp.MemoryMB, &sp.CPULimit,
				&sp.PIDsLimit, &sp.RestartPolicy, &autoDep, &prevEn, &sp.PreviewTemplate, &sp.Runtime,
				&sp.RootDir, &sp.DetectedEngine, &sp.HookHash, &sp.ImageRetention, &sp.Replicas, &sp.ShmSizeMB,
				&sp.StopGraceSec, &pubSt, &pFlush, &pWS, &pH2C, &pDial, &pRead, &pWrite)
		if err == nil {
			sp.AutoDeploy = autoDep != 0
			sp.PreviewEnabled = prevEn != 0
			sp.PublicStatus = pubSt != 0
			if pFlush != 0 || pWS != 0 || pH2C != 0 || pDial != 0 || pRead != 0 || pWrite != 0 {
				sp.Proxy = &ProxySpec{FlushInterval: pFlush, WSKeepalive: pWS != 0, H2C: pH2C != 0, DialTimeoutSec: pDial, ReadTimeoutSec: pRead, WriteTimeoutSec: pWrite}
			}
		}
		if rows, err := d.sql.QueryContext(ctx, `SELECT depends_on_id FROM service_dependencies WHERE service_id = ? ORDER BY depends_on_id ASC`, s.ID); err == nil {
			for rows.Next() {
				var dID string
				if rows.Scan(&dID) == nil {
					sp.DependsOn = append(sp.DependsOn, dID)
				}
			}
			_ = rows.Close()
		}
		if rows, err := d.sql.QueryContext(ctx, `SELECT key, value FROM service_labels WHERE service_id = ? ORDER BY key ASC`, s.ID); err == nil {
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					if sp.Labels == nil {
						sp.Labels = map[string]string{}
					}
					sp.Labels[k] = v
				}
			}
			_ = rows.Close()
		}
		if rows, err := d.sql.QueryContext(ctx, `SELECT kind, value FROM service_list_items WHERE service_id = ? ORDER BY kind ASC, value ASC`, s.ID); err == nil {
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					if k == "watch_path" {
						sp.WatchPaths = append(sp.WatchPaths, v)
					} else if k == "extra_network" {
						sp.ExtraNetworks = append(sp.ExtraNetworks, v)
					}
				}
			}
			_ = rows.Close()
		}
		sp.Thresholds = d.loadServiceThreshold(ctx, s.ID)
		if b, err := json.Marshal(sp); err == nil {
			s.SpecJSON = string(b)
		}
	case "database":
		var sp DBSpec
		var enc, ext, tlsEn, pubSt int
		err := d.sql.QueryRowContext(ctx, `
			SELECT version, db_name, username, password_enc, password_plain, encrypted,
			       expose_external, external_port, tls_enabled, shm_size_mb, volume_path, memory_mb, cpu_limit, public_status
			FROM service_databases WHERE service_id = ?`, s.ID).
			Scan(&sp.Version, &sp.DBName, &sp.Username, &sp.PasswordEnc, &sp.PasswordPlain, &enc,
				&ext, &sp.ExternalPort, &tlsEn, &sp.ShmSizeMB, &sp.VolumePath, &sp.MemoryMB, &sp.CPULimit, &pubSt)
		if err == nil {
			sp.Encrypted = enc != 0
			sp.ExposeExternal = ext != 0
			sp.TLSEnabled = tlsEn != 0
			sp.PublicStatus = pubSt != 0
		}
		sp.Thresholds = d.loadServiceThreshold(ctx, s.ID)
		if b, err := json.Marshal(sp); err == nil {
			s.SpecJSON = string(b)
		}
	case "compose":
		var sp ComposeSpec
		_ = d.sql.QueryRowContext(ctx, `
			SELECT source_type, repo_url, branch, compose_path, compose_yaml
			FROM service_composes WHERE service_id = ?`, s.ID).
			Scan(&sp.SourceType, &sp.RepoURL, &sp.Branch, &sp.ComposePath, &sp.ComposeYAML)
		if rows, err := d.sql.QueryContext(ctx, `SELECT depends_on_id FROM service_dependencies WHERE service_id = ? ORDER BY depends_on_id ASC`, s.ID); err == nil {
			for rows.Next() {
				var dID string
				if rows.Scan(&dID) == nil {
					sp.DependsOn = append(sp.DependsOn, dID)
				}
			}
			_ = rows.Close()
		}
		if b, err := json.Marshal(sp); err == nil {
			s.SpecJSON = string(b)
		}
	case "preview":
		var sp PreviewSpec
		_ = d.sql.QueryRowContext(ctx, `
			SELECT pr_number, branch, commit_sha, hostname
			FROM service_previews WHERE service_id = ?`, s.ID).
			Scan(&sp.PRNumber, &sp.Branch, &sp.CommitSHA, &sp.Hostname)
		if b, err := json.Marshal(sp); err == nil {
			s.SpecJSON = string(b)
		}
	}
}

// SaveServiceChildrenConn writes normalized service_* child rows inside an existing SQLite conn/tx.
func SaveServiceChildrenConn(ctx context.Context, conn *sql.Conn, s *Service) error {
	now := NowUTC()
	if _, err := conn.ExecContext(ctx, `DELETE FROM service_replicas WHERE service_id = ?`, s.ID); err != nil {
		return err
	}
	for _, rep := range ParseReplicas(s.ReplicasJSON) {
		if rep.ID == "" {
			continue
		}
		if _, err := conn.ExecContext(ctx, `INSERT OR REPLACE INTO service_replicas (id, service_id, container_id, ip, port, state, created_at) VALUES (?, ?, ?, ?, ?, 'running', ?)`,
			migID(), s.ID, rep.ID, rep.IP, rep.Port, now); err != nil {
			return err
		}
	}
	raw := s.SpecJSON
	if raw == "" {
		raw = "{}"
	}
	switch s.Kind {
	case "app":
		var sp AppSpec
		if err := json.Unmarshal([]byte(raw), &sp); err != nil {
			return err
		}
		var pFlush, pDial, pRead, pWrite, pWS, pH2C int
		if sp.Proxy != nil {
			pFlush = sp.Proxy.FlushInterval
			pWS = boolToInt(sp.Proxy.WSKeepalive)
			pH2C = boolToInt(sp.Proxy.H2C)
			pDial = sp.Proxy.DialTimeoutSec
			pRead = sp.Proxy.ReadTimeoutSec
			pWrite = sp.Proxy.WriteTimeoutSec
		}
		reps := sp.Replicas
		if reps <= 0 {
			reps = 1
		}
		if _, err := conn.ExecContext(ctx, `
			INSERT OR REPLACE INTO service_apps (
				service_id, repo_url, branch, dockerfile, context, publish_dir, build_cmd, start_cmd,
				pre_deploy_cmd, post_deploy_cmd, custom_cmd, healthcheck_path, memory_mb, cpu_limit,
				pids_limit, restart_policy, auto_deploy, preview_enabled, preview_template, runtime,
				root_dir, detected_engine, hook_hash, image_retention, desired_replicas, shm_size_mb,
				stop_grace_sec, public_status, proxy_flush_interval, proxy_ws_keepalive, proxy_h2c,
				proxy_dial_timeout_sec, proxy_read_timeout_sec, proxy_write_timeout_sec
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, sp.RepoURL, sp.Branch, sp.Dockerfile, sp.Context, sp.PublishDir, sp.BuildCmd, sp.StartCmd,
			sp.PreDeployCmd, sp.PostDeployCmd, sp.CustomCmd, sp.HealthcheckPath, sp.MemoryMB, sp.CPULimit,
			sp.PIDsLimit, sp.RestartPolicy, boolToInt(sp.AutoDeploy), boolToInt(sp.PreviewEnabled), sp.PreviewTemplate, sp.Runtime,
			sp.RootDir, sp.DetectedEngine, sp.HookHash, sp.ImageRetention, reps, sp.ShmSizeMB,
			sp.StopGraceSec, boolToInt(sp.PublicStatus), pFlush, pWS, pH2C, pDial, pRead, pWrite,
		); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM service_dependencies WHERE service_id = ?`, s.ID); err != nil {
			return err
		}
		for _, dep := range sp.DependsOn {
			if dep != "" && dep != s.ID {
				_, _ = conn.ExecContext(ctx, `INSERT OR IGNORE INTO service_dependencies (service_id, depends_on_id) VALUES (?, ?)`, s.ID, dep)
			}
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM service_labels WHERE service_id = ?`, s.ID); err != nil {
			return err
		}
		for k, v := range sp.Labels {
			if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO service_labels (service_id, key, value) VALUES (?, ?, ?)`, s.ID, k, v); err != nil {
				return err
			}
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM service_list_items WHERE service_id = ?`, s.ID); err != nil {
			return err
		}
		for _, wp := range sp.WatchPaths {
			if wp != "" {
				_, _ = conn.ExecContext(ctx, `INSERT OR IGNORE INTO service_list_items (service_id, kind, value) VALUES (?, 'watch_path', ?)`, s.ID, wp)
			}
		}
		for _, en := range sp.ExtraNetworks {
			if en != "" {
				_, _ = conn.ExecContext(ctx, `INSERT OR IGNORE INTO service_list_items (service_id, kind, value) VALUES (?, 'extra_network', ?)`, s.ID, en)
			}
		}
		if sp.Thresholds != nil {
			th := sp.Thresholds
			if _, err := conn.ExecContext(ctx, `
				INSERT INTO service_thresholds (id, service_id, cpu_warn_pct, ram_warn_pct, disk_warn_pct, pids_warn_pct, breach_window, cooldown_sec, restart_loop_limit, down_threshold, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(service_id) DO UPDATE SET
					cpu_warn_pct = excluded.cpu_warn_pct, ram_warn_pct = excluded.ram_warn_pct, disk_warn_pct = excluded.disk_warn_pct,
					pids_warn_pct = excluded.pids_warn_pct, breach_window = excluded.breach_window, cooldown_sec = excluded.cooldown_sec,
					restart_loop_limit = excluded.restart_loop_limit, down_threshold = excluded.down_threshold, updated_at = excluded.updated_at`,
				migID(), s.ID, th.CPUWarnPct, th.RAMWarnPct, th.DiskWarnPct, th.PIDsWarnPct, th.BreachWindow, th.CooldownSec, th.RestartLoopLimit, th.DownThreshold, now,
			); err != nil {
				return err
			}
		}
	case "database":
		var sp DBSpec
		if err := json.Unmarshal([]byte(raw), &sp); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `
			INSERT OR REPLACE INTO service_databases (
				service_id, version, db_name, username, password_enc, password_plain, encrypted,
				expose_external, external_port, tls_enabled, shm_size_mb, volume_path, memory_mb, cpu_limit, public_status
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, sp.Version, sp.DBName, sp.Username, sp.PasswordEnc, sp.PasswordPlain, boolToInt(sp.Encrypted),
			boolToInt(sp.ExposeExternal), sp.ExternalPort, boolToInt(sp.TLSEnabled), sp.ShmSizeMB, sp.VolumePath,
			sp.MemoryMB, sp.CPULimit, boolToInt(sp.PublicStatus),
		); err != nil {
			return err
		}
		if sp.Thresholds != nil {
			th := sp.Thresholds
			if _, err := conn.ExecContext(ctx, `
				INSERT INTO service_thresholds (id, service_id, cpu_warn_pct, ram_warn_pct, disk_warn_pct, pids_warn_pct, breach_window, cooldown_sec, restart_loop_limit, down_threshold, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(service_id) DO UPDATE SET
					cpu_warn_pct = excluded.cpu_warn_pct, ram_warn_pct = excluded.ram_warn_pct, disk_warn_pct = excluded.disk_warn_pct,
					pids_warn_pct = excluded.pids_warn_pct, breach_window = excluded.breach_window, cooldown_sec = excluded.cooldown_sec,
					restart_loop_limit = excluded.restart_loop_limit, down_threshold = excluded.down_threshold, updated_at = excluded.updated_at`,
				migID(), s.ID, th.CPUWarnPct, th.RAMWarnPct, th.DiskWarnPct, th.PIDsWarnPct, th.BreachWindow, th.CooldownSec, th.RestartLoopLimit, th.DownThreshold, now,
			); err != nil {
				return err
			}
		}
	case "compose":
		var sp ComposeSpec
		if err := json.Unmarshal([]byte(raw), &sp); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `
			INSERT OR REPLACE INTO service_composes (service_id, source_type, repo_url, branch, compose_path, compose_yaml)
			VALUES (?, ?, ?, ?, ?, ?)`,
			s.ID, sp.SourceType, sp.RepoURL, sp.Branch, sp.ComposePath, sp.ComposeYAML,
		); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM service_dependencies WHERE service_id = ?`, s.ID); err != nil {
			return err
		}
		for _, dep := range sp.DependsOn {
			if dep != "" && dep != s.ID {
				_, _ = conn.ExecContext(ctx, `INSERT OR IGNORE INTO service_dependencies (service_id, depends_on_id) VALUES (?, ?)`, s.ID, dep)
			}
		}
	case "preview":
		var sp PreviewSpec
		if err := json.Unmarshal([]byte(raw), &sp); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `
			INSERT OR REPLACE INTO service_previews (service_id, pr_number, branch, commit_sha, hostname)
			VALUES (?, ?, ?, ?, ?)`,
			s.ID, sp.PRNumber, sp.Branch, sp.CommitSHA, sp.Hostname,
		); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) CreateService(ctx context.Context, s *Service) error {
	if err := ValidateServiceSpec(s.Kind, s.SpecJSON); err != nil {
		return err
	}
	now := NowUTC()
	if s.CreatedAt == "" {
		s.CreatedAt = now
	}
	if s.UpdatedAt == "" {
		s.UpdatedAt = now
	}
	if s.Environment == "" {
		s.Environment = "prod"
	}
	if s.SpecJSON == "" {
		s.SpecJSON = "{}"
	}
	if s.ReplicasJSON == "" {
		s.ReplicasJSON = "[]"
	}
	if s.Code == "" {
		code, err := d.AllocateServiceCode(ctx, s.Name)
		if err != nil {
			return fmt.Errorf("allocate service code: %w", err)
		}
		s.Code = code
	}
	if s.NodeID == "" {
		s.NodeID = LocalNodeID
	}
	if s.State == "" {
		s.State = "stopped"
	}
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO services (`+serviceCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, s.OrgID, s.NodeID, nullString(s.ParentID), nullString(s.ProviderID), nullString(s.RegistryID),
			s.Kind, s.Engine, s.Name, s.Code, s.Environment, s.State, nullString(s.ContainerID), nullString(s.ContainerIP),
			s.Port, boolToInt(s.AutoPort), nullString(s.Image), s.CreatedAt, s.UpdatedAt,
		); err != nil {
			return fmt.Errorf("create service: %w", err)
		}
		return SaveServiceChildrenConn(ctx, conn, s)
	})
}

func (d *DB) GetService(ctx context.Context, id string) (*Service, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+serviceCols+` FROM services WHERE id = ?`, id)
	s, err := scanService(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.hydrateService(ctx, s)
	return s, nil
}

func (d *DB) ListServices(ctx context.Context, orgID, kind string) ([]Service, error) {
	q := `SELECT ` + serviceCols + ` FROM services WHERE 1=1`
	var args []any
	if orgID != "" {
		q += ` AND org_id = ?`
		args = append(args, orgID)
	}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY created_at DESC, id ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Service{}
	for rows.Next() {
		s, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		d.hydrateService(ctx, &out[i])
	}
	return out, nil
}

func (d *DB) ListChildServices(ctx context.Context, parentID string) ([]Service, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+serviceCols+` FROM services WHERE parent_id = ? ORDER BY created_at DESC`, parentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Service{}
	for rows.Next() {
		s, err := scanService(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		d.hydrateService(ctx, &out[i])
	}
	return out, nil
}

func (d *DB) UpdateService(ctx context.Context, s *Service) error {
	if err := ValidateServiceSpec(s.Kind, s.SpecJSON); err != nil {
		return err
	}
	if s.Environment == "" {
		s.Environment = "prod"
	}
	if s.ReplicasJSON == "" {
		s.ReplicasJSON = "[]"
	}
	s.UpdatedAt = NowUTC()
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `
			UPDATE services SET
				provider_id = ?, registry_id = ?, engine = ?, name = ?, environment = ?,
				state = ?, container_id = ?, container_ip = ?, port = ?, auto_port = ?, image = ?, updated_at = ?
			WHERE id = ?`,
			nullString(s.ProviderID), nullString(s.RegistryID), s.Engine, s.Name, s.Environment,
			s.State, nullString(s.ContainerID), nullString(s.ContainerIP), s.Port, boolToInt(s.AutoPort),
			nullString(s.Image), s.UpdatedAt, s.ID,
		)
		if err != nil {
			return err
		}
		if err := checkAffected(res, "update service"); err != nil {
			return err
		}
		return SaveServiceChildrenConn(ctx, conn, s)
	})
}

func (d *DB) DeleteService(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM services WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete service")
}
