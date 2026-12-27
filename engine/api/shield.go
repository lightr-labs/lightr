package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"engine/crypto"
	"engine/shield"
)

func writeThrottled(w http.ResponseWriter, retryAfter int) {
	if retryAfter <= 0 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"error":       "too many attempts; please try again later",
		"retry_after": retryAfter,
	})
}

func (s *Server) publishShieldEvent(ctx context.Context, kind, status, message string, meta map[string]any) {
	orgs, err := s.d.DB.ListOrgs(ctx)
	if err != nil {
		return
	}
	for _, o := range orgs {
		s.bus.Publish(BusEvent{
			OrgID:      o.ID,
			Type:       kind,
			Resource:   "shield",
			ResourceID: "host",
			Status:     status,
			Message:    message,
			Meta:       meta,
		})
	}
}

func (s *Server) shieldStatus(w http.ResponseWriter, r *http.Request) {
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	pending, deadline := s.deadman.Pending()
	bans := s.jail.ListBans()
	accs, srcs := s.guard.ListLockouts()
	banIPs := make([]string, 0, len(bans))
	seen := map[string]bool{}
	for _, b := range bans {
		if !seen[b.IP] {
			seen[b.IP] = true
			banIPs = append(banIPs, b.IP)
		}
	}
	for _, src := range srcs {
		if !seen[src.Target] {
			seen[src.Target] = true
			banIPs = append(banIPs, src.Target)
		}
	}
	prot := s.guard.Policy()
	resp := map[string]any{
		"enabled":            pol.Enabled,
		"protection_enabled": prot.Enabled,
		"default_policy":     pol.DefaultPolicy,
		"ssh_port":           pol.SSHPort,
		"web_ports":          pol.WebPorts,
		"rules_count":        len(pol.Rules),
		"active_bans":        len(banIPs),
		"locked_accounts":    len(accs),
		"deadman_pending":    pending,
		"nft_preview":        shield.RenderNFT(pol, banIPs),
	}
	if pending {
		resp["deadman_deadline"] = deadline.Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) getShieldPolicy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, shield.LoadPolicy(r.Context(), s.d.DB))
}

func (s *Server) putShieldPolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Policy         shield.Policy `json:"policy"`
		ConfirmLockout bool          `json:"confirm_lockout"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	prev := shield.LoadPolicy(r.Context(), s.d.DB)
	pol := req.Policy
	if err := shield.ValidatePolicy(&pol); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	warnings := shield.CheckCriticalPorts(pol, prev.SSHPort, prev.WebPorts)
	if len(warnings) > 0 && !req.ConfirmLockout {
		writeJSON(w, http.StatusConflict, map[string]any{
			"error":    "policy change could block critical ports",
			"warnings": warnings,
		})
		return
	}
	saved, err := shield.SavePolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save policy", err)
		return
	}
	s.jail.SetPolicy(saved)
	dl := s.deadman.Arm(prev, time.Duration(saved.DeadmanSec)*time.Second)
	s.publishShieldEvent(r.Context(), "shield.policy", "pending_confirm", "firewall policy updated", map[string]any{
		"deadman_deadline": dl.Format(time.RFC3339),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":           saved,
		"deadman_pending":  true,
		"deadman_deadline": dl.Format(time.RFC3339),
		"warnings":         warnings,
		"nft_preview":      shield.RenderNFT(saved, s.jail.ActiveBanIPs()),
	})
}

func (s *Server) confirmShieldPolicy(w http.ResponseWriter, r *http.Request) {
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	confirmed := s.deadman.Confirm(pol)
	if confirmed {
		s.publishShieldEvent(r.Context(), "shield.confirm", "confirmed", "firewall policy confirmed", nil)
	}
	writeJSON(w, http.StatusOK, map[string]any{"confirmed": confirmed})
}

func (s *Server) listShieldRules(w http.ResponseWriter, r *http.Request) {
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	rules := pol.Rules
	if rules == nil {
		rules = []shield.Rule{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (s *Server) createShieldRule(w http.ResponseWriter, r *http.Request) {
	var rule shield.Rule
	if err := readJSON(w, r, &rule); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if rule.PortEnd == 0 {
		rule.PortEnd = rule.PortStart
	}
	if err := shield.ValidateRule(rule); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := crypto.NewID()
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to allocate id", err)
		return
	}
	rule.ID = id
	rule.Proto = strings.ToLower(strings.TrimSpace(rule.Proto))
	rule.Action = strings.ToLower(strings.TrimSpace(rule.Action))
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	pol.Rules = append(pol.Rules, rule)
	saved, err := shield.SavePolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save rule", err)
		return
	}
	s.jail.SetPolicy(saved)
	writeJSON(w, http.StatusCreated, rule)
}

func (s *Server) updateShieldRule(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.PathValue("id"))
	var patch shield.Rule
	if err := readJSON(w, r, &patch); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if patch.PortEnd == 0 {
		patch.PortEnd = patch.PortStart
	}
	if err := shield.ValidateRule(patch); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	idx := -1
	for i := range pol.Rules {
		if pol.Rules[i].ID == target {
			idx = i
			break
		}
	}
	if idx < 0 {
		writeErr(w, http.StatusNotFound, "rule not found")
		return
	}
	patch.ID = target
	patch.Proto = strings.ToLower(strings.TrimSpace(patch.Proto))
	patch.Action = strings.ToLower(strings.TrimSpace(patch.Action))
	pol.Rules[idx] = patch
	saved, err := shield.SavePolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to update rule", err)
		return
	}
	s.jail.SetPolicy(saved)
	writeJSON(w, http.StatusOK, patch)
}

func (s *Server) deleteShieldRule(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.PathValue("id"))
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	out := make([]shield.Rule, 0, len(pol.Rules))
	found := false
	for _, rl := range pol.Rules {
		if rl.ID == target {
			found = true
			continue
		}
		out = append(out, rl)
	}
	if !found {
		writeErr(w, http.StatusNotFound, "rule not found")
		return
	}
	pol.Rules = out
	saved, err := shield.SavePolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to delete rule", err)
		return
	}
	s.jail.SetPolicy(saved)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listShieldBans(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"bans": s.jail.ListBans()})
}

func (s *Server) createShieldBan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IP          string `json:"ip"`
		Reason      string `json:"reason"`
		DurationSec int    `json:"duration_sec"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.IP) == "" {
		writeErr(w, http.StatusBadRequest, "ip is required")
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "manual"
	}
	if err := s.jail.Ban(req.IP, reason, time.Duration(req.DurationSec)*time.Second); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"ip": strings.TrimSpace(req.IP), "banned": s.jail.IsBanned(req.IP)})
}

func (s *Server) deleteShieldBan(w http.ResponseWriter, r *http.Request) {
	ip := strings.TrimSpace(r.PathValue("ip"))
	if !s.guard.UnbanSource(ip) {
		writeErr(w, http.StatusNotFound, "ban not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) getShieldLists(w http.ResponseWriter, r *http.Request) {
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	writeJSON(w, http.StatusOK, map[string]any{
		"allowlist": pol.Allowlist,
		"denylist":  pol.Denylist,
	})
}

func (s *Server) putShieldLists(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Allowlist []shield.ListEntry `json:"allowlist"`
		Denylist  []shield.ListEntry `json:"denylist"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	if req.Allowlist != nil {
		pol.Allowlist = req.Allowlist
	}
	if req.Denylist != nil {
		pol.Denylist = req.Denylist
	}
	saved, err := shield.SavePolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.jail.SetPolicy(saved)
	writeJSON(w, http.StatusOK, map[string]any{
		"allowlist": saved.Allowlist,
		"denylist":  saved.Denylist,
	})
}

func (s *Server) shieldPorts(w http.ResponseWriter, r *http.Request) {
	pol := shield.LoadPolicy(r.Context(), s.d.DB)
	writeJSON(w, http.StatusOK, map[string]any{"ports": shield.InspectPorts(pol)})
}

func (s *Server) shieldTelemetry(w http.ResponseWriter, _ *http.Request) {
	tel := s.jail.Telemetry()
	accs, srcs := s.guard.ListLockouts()
	tel["locked_accounts"] = accs
	tel["banned_sources"] = srcs
	writeJSON(w, http.StatusOK, tel)
}

func (s *Server) getShieldProtection(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, shield.LoadProtectionPolicy(r.Context(), s.d.DB))
}

func (s *Server) putShieldProtection(w http.ResponseWriter, r *http.Request) {
	var pol shield.ProtectionPolicy
	if err := readJSON(w, r, &pol); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	saved, err := shield.SaveProtectionPolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.guard.SetPolicy(saved); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	s.publishShieldEvent(r.Context(), "security.protection_updated", "policy", "protection policy updated", nil)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) listShieldLockouts(w http.ResponseWriter, _ *http.Request) {
	accs, srcs := s.guard.ListLockouts()
	writeJSON(w, http.StatusOK, map[string]any{
		"accounts": accs,
		"sources":  srcs,
	})
}

func (s *Server) unlockShieldTarget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Account string `json:"account"`
		IP      string `json:"ip"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Account) == "" && strings.TrimSpace(req.IP) == "" {
		writeErr(w, http.StatusBadRequest, "account or ip is required")
		return
	}
	var unlocked, unbanned bool
	if strings.TrimSpace(req.Account) != "" {
		unlocked = s.guard.UnlockAccount(req.Account)
	}
	if strings.TrimSpace(req.IP) != "" {
		unbanned = s.guard.UnbanSource(req.IP)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"unlocked": unlocked, "unbanned": unbanned})
}

func (s *Server) deleteShieldLockout(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.PathValue("target"))
	if target == "" {
		writeErr(w, http.StatusBadRequest, "target is required")
		return
	}
	if !s.guard.UnlockAccount(target) && !s.guard.UnbanSource(target) {
		writeErr(w, http.StatusNotFound, "lockout not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) recordSSHFailure(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IP      string `json:"ip"`
		Account string `json:"account"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.IP) == "" {
		writeErr(w, http.StatusBadRequest, "ip is required")
		return
	}
	dec := s.guard.RecordSSHFailure(req.IP, req.Account)
	writeJSON(w, http.StatusAccepted, dec)
}
