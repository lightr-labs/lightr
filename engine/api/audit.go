package api

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"

	"engine/core"
	"engine/crypto"
)

type auditKeyType string

const auditMetaKey auditKeyType = "audit_meta"

type auditMeta struct {
	keyID  string
	userID string
	orgID  string
}

func setAuditOrg(ctx context.Context, orgID string) {
	if m, ok := ctx.Value(auditMetaKey).(*auditMeta); ok && m != nil {
		m.orgID = orgID
	}
}

func setAuditKey(ctx context.Context, keyID string) {
	if m, ok := ctx.Value(auditMetaKey).(*auditMeta); ok && m != nil {
		m.keyID = keyID
	}
}

func setAuditUser(ctx context.Context, userID string) {
	if m, ok := ctx.Value(auditMetaKey).(*auditMeta); ok && m != nil {
		m.userID = userID
	}
}

type statusRec struct {
	http.ResponseWriter
	status int
}

func (sr *statusRec) WriteHeader(code int) {
	sr.status = code
	sr.ResponseWriter.WriteHeader(code)
}

func (sr *statusRec) Flush() {
	if f, ok := sr.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (sr *statusRec) Unwrap() http.ResponseWriter { return sr.ResponseWriter }

func (s *Server) audit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			next.ServeHTTP(w, r)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		meta := &auditMeta{}
		rec := &statusRec{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r.WithContext(context.WithValue(r.Context(), auditMetaKey, meta)))

		id, err := crypto.NewID()
		if err != nil {
			return
		}
		auditPath := r.URL.Path
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/"), "/")
		res, tid := "", ""
		if len(parts) > 0 {
			res = parts[0]
		}
		if len(parts) > 1 {
			tid = parts[1]
		}
		// Never store plaintext deploy hook tokens in the audit trail.
		if res == "hooks" && len(parts) > 1 && parts[1] != "" {
			tid = "[redacted]"
			parts[1] = "[redacted]"
			auditPath = "/v1/" + strings.Join(parts, "/")
		}
		ip := r.RemoteAddr
		if h, _, err := net.SplitHostPort(ip); err == nil {
			ip = h
		}
		_ = s.d.DB.CreateAudit(r.Context(), &core.Audit{
			ID: id, KeyID: meta.keyID, UserID: meta.userID, OrgID: meta.orgID, Method: r.Method, Path: auditPath,
			Resource: res, TargetID: tid, Status: rec.status, IP: ip,
		})
	})
}

func (s *Server) listAudits(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.d.DB.ListAudits(r.Context(), core.AuditFilter{
		Method: r.URL.Query().Get("method"), Resource: r.URL.Query().Get("resource"),
		TargetID: r.URL.Query().Get("target_id"), Limit: max(limit, 500),
	})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list audits", err)
		return
	}
	pp := ParsePage(r, 50, map[string]bool{"created_at": true, "status": true, "resource": true}, "created_at")
	sortSlice(list, pp.Order, func(a, b core.Audit) bool {
		switch pp.Sort {
		case "status":
			return a.Status < b.Status
		case "resource":
			return a.Resource < b.Resource
		default:
			return a.CreatedAt < b.CreatedAt
		}
	})
	win, meta := SlicePage(list, pp)
	writeJSON(w, http.StatusOK, map[string]any{"audits": win, "pagination": meta})
}
