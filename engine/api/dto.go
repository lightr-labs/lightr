package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"engine/core"
	"engine/crypto"
)

// DBConnectionDTO exposes structured internal and external connection details for a database service.
type DBConnectionDTO struct {
	Engine          string `json:"engine"`
	Version         string `json:"version"`
	InternalHost    string `json:"internal_host"`
	InternalPort    int    `json:"internal_port"`
	Database        string `json:"database"`
	Username        string `json:"username"`
	Password        string `json:"password,omitempty"`
	InternalURI     string `json:"internal_uri"`
	InternalHTTPURI string `json:"internal_http_uri,omitempty"`
	ExternalEnabled bool   `json:"external_enabled"`
	ExternalHost    string `json:"external_host,omitempty"`
	ExternalIP      string `json:"external_ip,omitempty"`
	ExternalDomain  string `json:"external_domain,omitempty"`
	ExternalPort    int    `json:"external_port,omitempty"`
	ExternalURI     string `json:"external_uri,omitempty"`
	ExternalIPURI   string `json:"external_ip_uri,omitempty"`
	ExternalHTTPURI string `json:"external_http_uri,omitempty"`
	TLSEnabled      bool   `json:"tls_enabled,omitempty"`
}

// ServiceDTO is the strict API response projection for core.Service.
// Never exposes raw spec_json (DB passwords / hook hashes) or replicas_json.
type ServiceDTO struct {
	ID            string           `json:"id"`
	OrgID         string           `json:"org_id"`
	NodeID        string           `json:"node_id"`
	ParentID      string           `json:"parent_id,omitempty"`
	ProviderID    string           `json:"provider_id,omitempty"`
	RegistryID    string           `json:"registry_id,omitempty"`
	Kind          string           `json:"kind"`
	Engine        string           `json:"engine"`
	Name          string           `json:"name"`
	Code          string           `json:"code"`
	Environment   string           `json:"environment"`
	State         string           `json:"state"`
	ContainerID   string           `json:"container_id,omitempty"`
	ContainerIP   string           `json:"container_ip,omitempty"`
	Port          int              `json:"port"`
	AutoPort      bool             `json:"auto_port"`
	Image         string           `json:"image,omitempty"`
	RestartPolicy string           `json:"restart_policy,omitempty"`
	MemoryMB      int              `json:"memory_mb,omitempty"`
	CPULimit      float64          `json:"cpu_limit,omitempty"`
	PIDsLimit     int              `json:"pids_limit,omitempty"`
	DBVersion     string           `json:"db_version,omitempty"`
	VolumePath    string           `json:"volume_path,omitempty"`
	HasPassword   bool             `json:"has_password,omitempty"`
	HasHookToken  bool             `json:"has_hook_token,omitempty"`
	ReplicaCount  int              `json:"replica_count,omitempty"`
	QueuedJobID   string           `json:"queued_job_id,omitempty"`
	QueuePosition int              `json:"queue_position,omitempty"`
	Connection    *DBConnectionDTO `json:"connection,omitempty"`
	CreatedAt     string           `json:"created_at"`
	UpdatedAt     string           `json:"updated_at"`
}

func toServiceDTO(s core.Service) ServiceDTO {
	dto := ServiceDTO{
		ID: s.ID, OrgID: s.OrgID, NodeID: s.NodeID, ParentID: s.ParentID,
		ProviderID: s.ProviderID, RegistryID: s.RegistryID, Kind: s.Kind, Engine: s.Engine,
		Name: s.Name, Code: s.Code, Environment: s.Environment, State: s.State,
		ContainerID: s.ContainerID, ContainerIP: s.ContainerIP, Port: s.Port,
		AutoPort: s.AutoPort, Image: s.Image, CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
		ReplicaCount:  len(core.ParseReplicas(s.ReplicasJSON)),
		RestartPolicy: "unless-stopped",
	}
	switch s.Kind {
	case "app":
		var sp core.AppSpec
		if json.Unmarshal([]byte(s.SpecJSON), &sp) == nil {
			dto.HasHookToken = sp.HookHash != ""
			if sp.RestartPolicy != "" {
				dto.RestartPolicy = sp.RestartPolicy
			}
			dto.MemoryMB = sp.MemoryMB
			dto.CPULimit = sp.CPULimit
			dto.PIDsLimit = sp.PIDsLimit
		}
	case "database":
		var dsp core.DBSpec
		if json.Unmarshal([]byte(s.SpecJSON), &dsp) == nil {
			dto.HasPassword = dsp.PasswordEnc != "" || dsp.PasswordPlain != ""
			dto.DBVersion = dsp.Version
			dto.VolumePath = dsp.VolumePath
			dto.MemoryMB = dsp.MemoryMB
			dto.CPULimit = dsp.CPULimit
		}
	}
	return dto
}

func toServiceDTOs(list []core.Service) []ServiceDTO {
	out := make([]ServiceDTO, 0, len(list))
	for _, s := range list {
		out = append(out, toServiceDTO(s))
	}
	return out
}

// JobDTO strips internal host log_path from API responses.
type JobDTO struct {
	ID          string `json:"id"`
	ServiceID   string `json:"service_id,omitempty"`
	ScheduleID  string `json:"schedule_id,omitempty"`
	ProviderID  string `json:"provider_id,omitempty"`
	Kind          string `json:"kind"`
	Status        string `json:"status"`
	QueuePosition int    `json:"queue_position,omitempty"`
	CommitSHA     string `json:"commit_sha,omitempty"`
	ImageTag      string `json:"image_tag,omitempty"`
	ArtifactKey   string `json:"artifact_key,omitempty"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256,omitempty"`
	ExitCode      *int64 `json:"exit_code,omitempty"`
	CreatedAt     string `json:"created_at"`
	StartedAt     string `json:"started_at,omitempty"`
	FinishedAt    string `json:"finished_at,omitempty"`
}

func toJobDTO(j core.Job) JobDTO {
	return JobDTO{
		ID: j.ID, ServiceID: j.ServiceID, ScheduleID: j.ScheduleID, ProviderID: j.ProviderID,
		Kind: j.Kind, Status: j.Status, QueuePosition: j.QueuePosition, CommitSHA: j.CommitSHA, ImageTag: j.ImageTag,
		ArtifactKey: j.ArtifactKey, SizeBytes: j.SizeBytes, SHA256: j.SHA256,
		ExitCode: j.ExitCode, CreatedAt: j.CreatedAt, StartedAt: j.StartedAt, FinishedAt: j.FinishedAt,
	}
}

// MountDTO strips internal host_path and encrypted/plain content from general API responses.
type MountDTO struct {
	ID         string `json:"id"`
	ServiceID  string `json:"service_id"`
	Kind       string `json:"kind"`
	TargetPath string `json:"target_path"`
	Readonly   bool   `json:"readonly"`
	Encrypted  bool   `json:"encrypted"`
	Mode       string `json:"mode"`
	HasContent bool   `json:"has_content,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

func toMountDTO(m core.Mount) MountDTO {
	return MountDTO{
		ID: m.ID, ServiceID: m.ServiceID, Kind: m.Kind, TargetPath: m.TargetPath,
		Readonly: m.Readonly, Encrypted: m.Encrypted, Mode: m.Mode,
		HasContent: m.ContentEnc != "" || m.ContentPlain != "",
		CreatedAt:  m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}

// RedactCaddyConfig recursively scrubs embedded secrets (e.g. Cloudflare api_token,
// bcrypt password hashes, auth headers) before returning proxy config JSON.
func RedactCaddyConfig(v any) any {
	switch tv := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(tv))
		for k, val := range tv {
			lk := strings.ToLower(k)
			if lk == "api_token" || lk == "auth_token" || lk == "secret" || lk == "client_secret" || lk == "password" || lk == "authorization" {
				out[k] = "[redacted]"
				continue
			}
			out[k] = RedactCaddyConfig(val)
		}
		return out
	case []any:
		out := make([]any, len(tv))
		for i, el := range tv {
			out[i] = RedactCaddyConfig(el)
		}
		return out
	default:
		return v
	}
}

// writeRevealAudit records an immutable audit log entry for secret reveal reads.
func (s *Server) writeRevealAudit(ctx context.Context, r *http.Request, orgID, resource, targetID string) {
	p, _ := currentPrincipal(ctx)
	id, err := crypto.NewID()
	if err != nil {
		return
	}
	_ = s.d.DB.CreateAudit(ctx, &core.Audit{
		ID: id, KeyID: p.keyID, UserID: p.userID, OrgID: orgID,
		Method: r.Method, Path: r.URL.Path, Resource: resource, TargetID: targetID,
		Status: http.StatusOK, IP: clientIP(r),
	})
}

// safeErr logs internal details server-side and returns a generic message to clients on 5xx.
func safeErr(w http.ResponseWriter, code int, publicMsg string, err error) {
	if err != nil {
		slog.Error("api error", "status", code, "msg", publicMsg, "err", err)
	}
	writeErr(w, code, publicMsg)
}
