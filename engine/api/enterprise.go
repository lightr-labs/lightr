package api

import (
	"net/http"
	"strings"

	"engine/core"
	"engine/enterprise"
)

func writeEntitlementErr(w http.ResponseWriter, err *enterprise.EntitlementError) {
	writeJSON(w, http.StatusPaymentRequired, err)
}

func (s *Server) licenseCounts(r *http.Request) (remoteNodes, seats int) {
	if s.d.DB == nil {
		return 0, 0
	}
	if nodes, err := s.d.DB.ListNodes(r.Context()); err == nil {
		for _, n := range nodes {
			if !n.Local {
				remoteNodes++
			}
		}
	}
	if users, err := s.d.DB.ListUsers(r.Context()); err == nil {
		seats = len(users)
	}
	return remoteNodes, seats
}

func (s *Server) getLicense(w http.ResponseWriter, r *http.Request) {
	nodes, seats := s.licenseCounts(r)
	writeJSON(w, http.StatusOK, s.license.Status(r.Context(), nodes, seats))
}

func (s *Server) activateLicense(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Key) == "" {
		writeErr(w, http.StatusBadRequest, "license key is required")
		return
	}
	if _, err := s.license.Activate(r.Context(), req.Key); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	nodes, seats := s.licenseCounts(r)
	writeJSON(w, http.StatusOK, s.license.Status(r.Context(), nodes, seats))
}

func (s *Server) removeLicense(w http.ResponseWriter, r *http.Request) {
	if err := s.license.Remove(r.Context()); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed removing license", err)
		return
	}
	nodes, seats := s.licenseCounts(r)
	writeJSON(w, http.StatusOK, s.license.Status(r.Context(), nodes, seats))
}

func (s *Server) checkClusterGate(w http.ResponseWriter, r *http.Request) bool {
	if s.license == nil {
		return true
	}
	remoteNodes, _ := s.licenseCounts(r)
	if entErr := s.license.CheckNodeLimit(r.Context(), remoteNodes); entErr != nil {
		writeEntitlementErr(w, entErr)
		return false
	}
	return true
}

func (s *Server) getEnterpriseSSO(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureSSO); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	writeJSON(w, http.StatusOK, enterprise.LoadSSO(r.Context(), s.d.DB))
}

func (s *Server) putEnterpriseSSO(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureSSO); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	var pol enterprise.SSOPolicy
	if err := readJSON(w, r, &pol); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := enterprise.SaveSSO(r.Context(), s.d.DB, pol); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed saving policy", err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) getEnterpriseRBAC(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureRBAC); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	writeJSON(w, http.StatusOK, enterprise.LoadRBAC(r.Context(), s.d.DB))
}

func (s *Server) putEnterpriseRBAC(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureRBAC); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	var pol enterprise.RBACPolicy
	if err := readJSON(w, r, &pol); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := enterprise.SaveRBAC(r.Context(), s.d.DB, pol); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed saving policy", err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) exportComplianceAudits(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureCompliance); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	auds, err := s.d.DB.ListAudits(r.Context(), core.AuditFilter{Limit: 1000})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed exporting audits", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"exported_at": core.NowUTC(),
		"count":       len(auds),
		"audits":      auds,
	})
}

func (s *Server) getEnterpriseSIEM(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureCompliance); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	writeJSON(w, http.StatusOK, enterprise.LoadSIEMMasked(r.Context(), s.d.DB, s.d.Cipher))
}

func (s *Server) putEnterpriseSIEM(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureCompliance); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	var cfg enterprise.SIEMConfig
	if err := readJSON(w, r, &cfg); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := enterprise.SaveSIEM(r.Context(), s.d.DB, s.d.Cipher, cfg); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, enterprise.LoadSIEMMasked(r.Context(), s.d.DB, s.d.Cipher))
}

func (s *Server) getEnterpriseBranding(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, enterprise.LoadBranding(r.Context(), s.d.DB))
}

func (s *Server) putEnterpriseBranding(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureBranding); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	var b enterprise.Branding
	if err := readJSON(w, r, &b); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := enterprise.SaveBranding(r.Context(), s.d.DB, b); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed saving branding", err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) getEnterpriseQuota(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureQuotas); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	orgID := strings.TrimSpace(r.PathValue("org"))
	writeJSON(w, http.StatusOK, enterprise.LoadQuota(r.Context(), s.d.DB, orgID))
}

func (s *Server) putEnterpriseQuota(w http.ResponseWriter, r *http.Request) {
	if entErr := s.license.CheckFeature(r.Context(), enterprise.FeatureQuotas); entErr != nil {
		writeEntitlementErr(w, entErr)
		return
	}
	orgID := strings.TrimSpace(r.PathValue("org"))
	var q enterprise.Quota
	if err := readJSON(w, r, &q); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := enterprise.SaveQuota(r.Context(), s.d.DB, orgID, q); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, q)
}
