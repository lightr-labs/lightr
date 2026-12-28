package api

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
	"engine/shield"
)

const sessionCookieName = "lightr_session"

type principalKeyType string

const principalKey principalKeyType = "principal"

type principal struct {
	userID    string
	keyID     string
	sessionID string
	orgID     string // Active org (session) or bound org (API key)
	role      string // owner | admin | developer | viewer
}

func roleRank(role string) int {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner":
		return 4
	case "admin":
		return 3
	case "developer", "member":
		return 2
	case "viewer":
		return 1
	default:
		return 0
	}
}

func currentPrincipal(ctx context.Context) (principal, bool) {
	p, ok := ctx.Value(principalKey).(principal)
	return p, ok
}

func (s *Server) extractAuthToken(r *http.Request) string {
	hdr := r.Header.Get("Authorization")
	if strings.HasPrefix(hdr, "Bearer ") {
		if tok := strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer ")); tok != "" {
			return tok
		}
	}
	if c, err := r.Cookie(sessionCookieName); err == nil && strings.TrimSpace(c.Value) != "" {
		return strings.TrimSpace(c.Value)
	}
	return ""
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		hdr := r.Header.Get("Authorization")
		hasBearer := strings.HasPrefix(hdr, "Bearer ") && strings.TrimSpace(strings.TrimPrefix(hdr, "Bearer ")) != ""
		raw := s.extractAuthToken(r)
		if raw == "" {
			writeErr(w, http.StatusUnauthorized, "missing credentials")
			return
		}
		srcIP := clientIP(r)
		if hasBearer && s.guard != nil {
			if blocked, retry := s.guard.Check(shield.SurfaceAPIKey, srcIP, ""); blocked {
				writeThrottled(w, retry)
				return
			}
		}
		// CSRF defense: cookie-authenticated mutating requests must carry a matching Origin header.
		if !hasBearer && r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if s.d.Config != nil && strings.TrimSpace(s.d.Config.UIOrigin) != "" {
				allowed := strings.TrimRight(strings.TrimSpace(s.d.Config.UIOrigin), "/")
				origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
				if origin == "" || origin != allowed {
					writeErr(w, http.StatusForbidden, "csrf origin check failed")
					return
				}
			}
		}
		hash := crypto.HashToken(raw)

		// 1. Try session token first.
		if sess, err := s.d.DB.GetSessionByHash(r.Context(), hash); err == nil {
			exp, pErr := time.Parse(time.RFC3339, sess.ExpiresAt)
			if pErr == nil && time.Now().UTC().Before(exp) {
				if u, uErr := s.d.DB.GetUser(r.Context(), sess.UserID); uErr == nil && !u.Disabled {
					setAuditUser(r.Context(), u.ID)
					if sess.OrgID != "" {
						setAuditOrg(r.Context(), sess.OrgID)
					}
					p := principal{userID: u.ID, sessionID: sess.ID, orgID: sess.OrgID, role: u.Role}
					next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
					return
				}
			}
			writeErr(w, http.StatusUnauthorized, "session expired")
			return
		}

		// 2. Fall back to scoped API key bearer token.
		keys, err := s.d.DB.ListKeys(r.Context())
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "auth lookup failed")
			return
		}
		var match *core.Key
		for i := range keys {
			if subtle.ConstantTimeCompare([]byte(keys[i].Hash), []byte(hash)) == 1 {
				match = &keys[i]
			}
		}
		if match == nil {
			if hasBearer && s.guard != nil {
				if dec := s.guard.RecordFailure(shield.SurfaceAPIKey, srcIP, ""); dec.Blocked {
					writeThrottled(w, dec.RetryAfterSec)
					return
				}
			}
			writeErr(w, http.StatusUnauthorized, "invalid bearer token")
			return
		}
		if match.ExpiresAt != "" {
			if exp, pErr := time.Parse(time.RFC3339, match.ExpiresAt); pErr == nil && time.Now().UTC().After(exp) {
				writeErr(w, http.StatusUnauthorized, "api key expired")
				return
			}
		}
		_ = s.d.DB.TouchKey(r.Context(), match.ID)
		setAuditKey(r.Context(), match.ID)
		if match.OrgID != "" {
			setAuditOrg(r.Context(), match.OrgID)
		}
		role := match.Scope
		if role == "" {
			role = "admin"
		}
		if role == "admin" && match.UserID == "" && match.OrgID == "" {
			role = "owner" // Root bootstrap keys hold full cluster administration scope.
		}
		p := principal{keyID: match.ID, userID: match.UserID, orgID: match.OrgID, role: role}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
	}
}

func (s *Server) requireRole(minRole string, next http.HandlerFunc) http.HandlerFunc {
	return s.auth(func(w http.ResponseWriter, r *http.Request) {
		p, ok := currentPrincipal(r.Context())
		if !ok || roleRank(p.role) < roleRank(minRole) {
			writeErr(w, http.StatusForbidden, "insufficient role")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := strings.TrimSpace(r.URL.Query().Get("org_id"))
	if p.orgID != "" && p.keyID != "" {
		orgID = p.orgID
	}
	if orgID == "" {
		if roleRank(p.role) < roleRank("owner") || (p.keyID != "" && p.orgID != "") {
			writeErr(w, http.StatusForbidden, "owner role required to list platform-wide keys")
			return
		}
	} else if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	list, err := s.d.DB.ListOrgKeys(r.Context(), orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": list})
}

func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string `json:"name"`
		Scope         string `json:"scope"`
		OrgID         string `json:"org_id"`
		ExpiresAt     string `json:"expires_at"`
		ExpiresInDays int    `json:"expires_in_days"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	scope := strings.ToLower(strings.TrimSpace(req.Scope))
	if scope == "" {
		scope = "viewer"
	}
	if roleRank(scope) == 0 {
		writeErr(w, http.StatusBadRequest, "invalid scope")
		return
	}
	p, _ := currentPrincipal(r.Context())
	orgID := strings.TrimSpace(req.OrgID)
	if orgID == "" && p.keyID != "" && p.orgID != "" {
		orgID = p.orgID
	}
	if orgID == "" {
		// Unscoped platform-wide keys are strictly restricted to platform owners.
		if roleRank(p.role) < roleRank("owner") || (p.keyID != "" && p.orgID != "") {
			writeErr(w, http.StatusForbidden, "owner role required to create platform-wide keys")
			return
		}
		if roleRank(scope) > roleRank(p.role) {
			writeErr(w, http.StatusForbidden, "cannot create key with scope exceeding caller role")
			return
		}
	} else {
		if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
			writeErr(w, http.StatusForbidden, "admin role required for organization")
			return
		}
		callerRank := s.effectiveOrgRoleRank(r.Context(), p, orgID)
		if roleRank(scope) > callerRank {
			writeErr(w, http.StatusForbidden, "cannot create key with scope exceeding caller role")
			return
		}
	}
	id, _ := crypto.NewID()
	tok, _ := crypto.NewToken()
	prefix := tok
	if len(prefix) > 10 {
		prefix = prefix[:10]
	}
	expiresAt := strings.TrimSpace(req.ExpiresAt)
	if expiresAt == "" && req.ExpiresInDays > 0 {
		expiresAt = time.Now().UTC().Add(time.Duration(req.ExpiresInDays) * 24 * time.Hour).Format(time.RFC3339)
	} else if expiresAt != "" {
		if _, pErr := time.Parse(time.RFC3339, expiresAt); pErr != nil {
			writeErr(w, http.StatusBadRequest, "expires_at must be RFC3339")
			return
		}
	}
	k := &core.Key{
		ID: id, UserID: p.userID, OrgID: orgID, Name: strings.TrimSpace(req.Name),
		Prefix: prefix, Hash: crypto.HashToken(tok), Scope: scope, ExpiresAt: expiresAt,
	}
	if err := s.d.DB.CreateKey(r.Context(), k); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"key": k, "token": tok})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	k, err := s.d.DB.GetKey(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	if k.OrgID == "" {
		if roleRank(p.role) < roleRank("owner") || (p.keyID != "" && p.orgID != "") {
			writeErr(w, http.StatusForbidden, "owner role required to delete platform-wide keys")
			return
		}
	} else if !s.hasOrgAccess(r.Context(), p, k.OrgID, "admin") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	delResp(w, s.d.DB.DeleteKey(r.Context(), k.ID))
}
