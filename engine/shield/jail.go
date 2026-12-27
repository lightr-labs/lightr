package shield

import (
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Ban records an active jailed IP with trigger metadata and expiration.
type Ban struct {
	IP           string `json:"ip"`
	Reason       string `json:"reason"`
	Attempts     int    `json:"attempts"`
	OffenseCount int    `json:"offense_count"`
	BannedAt     string `json:"banned_at"`
	ExpiresAt    string `json:"expires_at"`
	RemainingSec int64  `json:"remaining_sec"`
}

// FlaggedEvent captures a recent blocked or flagged request summary.
type FlaggedEvent struct {
	IP     string `json:"ip"`
	Reason string `json:"reason"`
	Action string `json:"action"` // banned | blocked | rate_limited
	TS     string `json:"ts"`
}

type attemptWindow struct {
	timestamps []time.Time
}

type banEntry struct {
	ban     Ban
	expires time.Time
}

// Jail tracks repeated abusive attempts, applies escalating bans, and enforces permanent allowlist immunity.
type Jail struct {
	mu       sync.Mutex
	policy   Policy
	attempts map[string]*attemptWindow
	offenses map[string]int
	bans     map[string]*banEntry
	recent   []FlaggedEvent
	blocked  atomic.Int64
	rateHits atomic.Int64
	onEvent  func(kind, ip, reason string)
}

func NewJail(p Policy) *Jail {
	return &Jail{
		policy:   p,
		attempts: make(map[string]*attemptWindow),
		offenses: make(map[string]int),
		bans:     make(map[string]*banEntry),
	}
}

func (j *Jail) SetEventHook(fn func(kind, ip, reason string)) {
	j.mu.Lock()
	j.onEvent = fn
	j.mu.Unlock()
}

func (j *Jail) SetPolicy(p Policy) {
	j.mu.Lock()
	j.policy = p
	j.mu.Unlock()
}

func (j *Jail) Policy() Policy {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.policy
}

func ipMatchesList(ipStr string, list []ListEntry) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	for _, e := range list {
		val := strings.TrimSpace(e.Value)
		if cand := net.ParseIP(val); cand != nil && cand.Equal(ip) {
			return true
		}
		if _, n, err := net.ParseCIDR(val); err == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

// IsAllowlisted reports whether ip is immune from automated bans.
func (j *Jail) IsAllowlisted(ip string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return ipMatchesList(ip, j.policy.Allowlist)
}

// IsBanned reports whether ip is currently denied by denylist or an active temporary ban.
func (j *Jail) IsBanned(ip string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ipMatchesList(ip, j.policy.Allowlist) {
		return false
	}
	if ipMatchesList(ip, j.policy.Denylist) {
		j.blocked.Add(1)
		return true
	}
	b, ok := j.bans[ip]
	if !ok {
		return false
	}
	if time.Now().UTC().After(b.expires) {
		delete(j.bans, ip)
		return false
	}
	j.blocked.Add(1)
	return true
}

func (j *Jail) pushRecentLocked(ip, reason, action string) {
	j.recent = append(j.recent, FlaggedEvent{
		IP:     ip,
		Reason: reason,
		Action: action,
		TS:     time.Now().UTC().Format(time.RFC3339),
	})
	if len(j.recent) > 100 {
		j.recent = j.recent[len(j.recent)-100:]
	}
}

// RecordFailure increments failure tracking for ip and jails automatically once thresholds are reached.
func (j *Jail) RecordFailure(ipStr, reason string) (banned bool) {
	ip := strings.TrimSpace(ipStr)
	if net.ParseIP(ip) == nil {
		return false
	}
	j.mu.Lock()
	if ipMatchesList(ip, j.policy.Allowlist) {
		j.mu.Unlock()
		return false
	}
	now := time.Now().UTC()
	win := time.Duration(j.policy.WindowSec) * time.Second
	if win <= 0 {
		win = 5 * time.Minute
	}
	aw := j.attempts[ip]
	if aw == nil {
		aw = &attemptWindow{}
		j.attempts[ip] = aw
	}
	kept := aw.timestamps[:0]
	for _, ts := range aw.timestamps {
		if now.Sub(ts) <= win {
			kept = append(kept, ts)
		}
	}
	kept = append(kept, now)
	aw.timestamps = kept
	attempts := len(aw.timestamps)
	j.rateHits.Add(1)

	maxAtt := j.policy.MaxAttempts
	if maxAtt <= 0 {
		maxAtt = 5
	}
	if attempts < maxAtt {
		j.pushRecentLocked(ip, reason, "rate_limited")
		j.mu.Unlock()
		return false
	}
	j.offenses[ip]++
	off := j.offenses[ip]
	dur := time.Duration(j.policy.BanDurationSec) * time.Second
	if dur <= 0 {
		dur = 15 * time.Minute
	}
	esc := j.policy.BanEscalation
	if esc < 1 {
		esc = 1
	}
	for i := 1; i < off && i < 6; i++ {
		dur *= time.Duration(esc)
	}
	exp := now.Add(dur)
	j.bans[ip] = &banEntry{
		ban: Ban{
			IP:           ip,
			Reason:       reason,
			Attempts:     attempts,
			OffenseCount: off,
			BannedAt:     now.Format(time.RFC3339),
			ExpiresAt:    exp.Format(time.RFC3339),
		},
		expires: exp,
	}
	delete(j.attempts, ip)
	j.pushRecentLocked(ip, reason, "banned")
	fn := j.onEvent
	j.mu.Unlock()
	if fn != nil {
		fn("ban", ip, reason)
	}
	return true
}

// IsSourceBanned reports whether either raw IP or normalized subnet key is currently denied or banned.
func (j *Jail) IsSourceBanned(rawIP, normalizedKey string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if ipMatchesList(rawIP, j.policy.Allowlist) {
		return false
	}
	if ipMatchesList(rawIP, j.policy.Denylist) {
		j.blocked.Add(1)
		return true
	}
	now := time.Now().UTC()
	for _, k := range []string{strings.TrimSpace(rawIP), strings.TrimSpace(normalizedKey)} {
		if k == "" {
			continue
		}
		b, ok := j.bans[k]
		if !ok {
			continue
		}
		if now.After(b.expires) {
			delete(j.bans, k)
			continue
		}
		j.blocked.Add(1)
		return true
	}
	return false
}

// BanTarget inserts an explicit IP or CIDR subnet ban unless protected by the allowlist.
func (j *Jail) BanTarget(target, reason string, duration time.Duration) error {
	t := strings.TrimSpace(target)
	if err := ValidateIPOrCIDR(t); err != nil {
		return err
	}
	j.mu.Lock()
	if ipMatchesList(t, j.policy.Allowlist) {
		j.mu.Unlock()
		return nil
	}
	if _, n, err := net.ParseCIDR(t); err == nil {
		for _, a := range j.policy.Allowlist {
			val := strings.TrimSpace(a.Value)
			if aip := net.ParseIP(val); aip != nil && n.Contains(aip) {
				j.mu.Unlock()
				return nil
			}
			if _, an, err := net.ParseCIDR(val); err == nil && (an.Contains(n.IP) || n.Contains(an.IP)) {
				j.mu.Unlock()
				return nil
			}
		}
	}
	now := time.Now().UTC()
	if duration <= 0 {
		duration = time.Duration(j.policy.BanDurationSec) * time.Second
	}
	exp := now.Add(duration)
	j.bans[t] = &banEntry{
		ban: Ban{
			IP:           t,
			Reason:       reason,
			Attempts:     0,
			OffenseCount: j.offenses[t] + 1,
			BannedAt:     now.Format(time.RFC3339),
			ExpiresAt:    exp.Format(time.RFC3339),
		},
		expires: exp,
	}
	j.pushRecentLocked(t, reason, "banned")
	fn := j.onEvent
	j.mu.Unlock()
	if fn != nil {
		fn("ban", t, reason)
	}
	return nil
}

// Ban inserts an explicit manual ban unless the IP is protected by the allowlist.
func (j *Jail) Ban(ipStr, reason string, duration time.Duration) error {
	return j.BanTarget(ipStr, reason, duration)
}

func (j *Jail) Unban(ip string) bool {
	j.mu.Lock()
	_, ok := j.bans[strings.TrimSpace(ip)]
	delete(j.bans, strings.TrimSpace(ip))
	fn := j.onEvent
	j.mu.Unlock()
	if ok && fn != nil {
		fn("unban", ip, "manual")
	}
	return ok
}

func (j *Jail) ListBans() []Ban {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now().UTC()
	out := make([]Ban, 0, len(j.bans))
	for ip, be := range j.bans {
		if now.After(be.expires) {
			delete(j.bans, ip)
			continue
		}
		b := be.ban
		b.RemainingSec = max(int64(be.expires.Sub(now).Seconds()), 0)
		out = append(out, b)
	}
	return out
}

func (j *Jail) ActiveBanIPs() []string {
	list := j.ListBans()
	out := make([]string, 0, len(list))
	for _, b := range list {
		out = append(out, b.IP)
	}
	return out
}

func (j *Jail) Telemetry() map[string]any {
	j.mu.Lock()
	recent := append([]FlaggedEvent(nil), j.recent...)
	j.mu.Unlock()
	return map[string]any{
		"blocked_packets": j.blocked.Load(),
		"rate_limit_hits": j.rateHits.Load(),
		"active_bans":     j.ListBans(),
		"recent_events":   recent,
	}
}
