package shield

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"engine/core"
)

const (
	SettingProtection = "shield_protection"
	SettingState      = "shield_state"

	SurfacePassword  = "password"
	SurfaceTOTP      = "totp"
	SurfaceRecovery  = "recovery"
	SurfaceInvite    = "invite"
	SurfaceAPIKey    = "apikey"
	SurfaceMigration = "migration"
	SurfaceSSH       = "ssh"
)

var AllSurfaces = []string{
	SurfacePassword,
	SurfaceTOTP,
	SurfaceRecovery,
	SurfaceInvite,
	SurfaceAPIKey,
	SurfaceMigration,
	SurfaceSSH,
}

// SurfacePolicy configures enablement and optional threshold overrides for one protected surface.
type SurfacePolicy struct {
	Enabled        bool `json:"enabled"`
	MaxAttempts    int  `json:"max_attempts,omitempty"`
	WindowSec      int  `json:"window_sec,omitempty"`
	BanDurationSec int  `json:"ban_duration_sec,omitempty"`
}

// ProtectionPolicy controls dual-layer repeated-attempt tracking, progressive cooldowns, and escalation.
type ProtectionPolicy struct {
	Enabled            bool                     `json:"enabled"`
	MaxAccountAttempts int                      `json:"max_account_attempts"`
	MaxIPAttempts      int                      `json:"max_ip_attempts"`
	WindowSec          int                      `json:"window_sec"`
	CooldownStepsSec   []int                    `json:"cooldown_steps_sec"`
	BanDurationSec     int                      `json:"ban_duration_sec"`
	BanEscalation      int                      `json:"ban_escalation"`
	IPv6Prefix         int                      `json:"ipv6_prefix"`
	MaxTracked         int                      `json:"max_tracked"`
	TrustedProxies     []string                 `json:"trusted_proxies"`
	Surfaces           map[string]SurfacePolicy `json:"surfaces"`
}

func DefaultProtectionPolicy() ProtectionPolicy {
	surfs := make(map[string]SurfacePolicy, len(AllSurfaces))
	for _, s := range AllSurfaces {
		surfs[s] = SurfacePolicy{Enabled: true}
	}
	return ProtectionPolicy{
		Enabled:            true,
		MaxAccountAttempts: 5,
		MaxIPAttempts:      10,
		WindowSec:          300,
		CooldownStepsSec:   []int{30, 120, 300, 900, 3600},
		BanDurationSec:     900,
		BanEscalation:      2,
		IPv6Prefix:         64,
		MaxTracked:         8192,
		TrustedProxies:     []string{},
		Surfaces:           surfs,
	}
}

func ValidateProtectionPolicy(p *ProtectionPolicy) error {
	def := DefaultProtectionPolicy()
	if p.MaxAccountAttempts < 0 || p.MaxIPAttempts < 0 || p.WindowSec < 0 || p.BanDurationSec < 0 || p.BanEscalation < 0 {
		return errors.New("protection thresholds must be non-negative")
	}
	if p.MaxAccountAttempts == 0 {
		p.MaxAccountAttempts = def.MaxAccountAttempts
	}
	if p.MaxIPAttempts == 0 {
		p.MaxIPAttempts = def.MaxIPAttempts
	}
	if p.WindowSec == 0 {
		p.WindowSec = def.WindowSec
	}
	if len(p.CooldownStepsSec) == 0 {
		p.CooldownStepsSec = append([]int(nil), def.CooldownStepsSec...)
	}
	for _, s := range p.CooldownStepsSec {
		if s <= 0 {
			return errors.New("cooldown steps must be positive seconds")
		}
	}
	if p.BanDurationSec == 0 {
		p.BanDurationSec = def.BanDurationSec
	}
	if p.BanEscalation == 0 {
		p.BanEscalation = def.BanEscalation
	}
	if p.IPv6Prefix == 0 {
		p.IPv6Prefix = def.IPv6Prefix
	}
	if p.IPv6Prefix < 32 || p.IPv6Prefix > 128 {
		return errors.New("ipv6_prefix must be between 32 and 128")
	}
	if p.MaxTracked <= 0 {
		p.MaxTracked = def.MaxTracked
	}
	if p.MaxTracked > 65536 {
		p.MaxTracked = 65536
	}
	cleanProxies := make([]string, 0, len(p.TrustedProxies))
	for _, raw := range p.TrustedProxies {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if err := ValidateIPOrCIDR(s); err != nil {
			return err
		}
		cleanProxies = append(cleanProxies, s)
	}
	p.TrustedProxies = cleanProxies
	if p.Surfaces == nil {
		p.Surfaces = make(map[string]SurfacePolicy, len(AllSurfaces))
	}
	for _, s := range AllSurfaces {
		sp, ok := p.Surfaces[s]
		if !ok {
			p.Surfaces[s] = SurfacePolicy{Enabled: true}
			continue
		}
		if sp.MaxAttempts < 0 || sp.WindowSec < 0 || sp.BanDurationSec < 0 {
			return errors.New("surface thresholds must be non-negative")
		}
		p.Surfaces[s] = sp
	}
	return nil
}

func LoadProtectionPolicy(ctx context.Context, db *core.DB) ProtectionPolicy {
	p := DefaultProtectionPolicy()
	if db == nil {
		return p
	}
	if st, err := db.GetSetting(ctx, SettingProtection); err == nil && st.Value != "" {
		var saved ProtectionPolicy
		if json.Unmarshal([]byte(st.Value), &saved) == nil {
			if ValidateProtectionPolicy(&saved) == nil {
				return saved
			}
		}
	}
	return p
}

func SaveProtectionPolicy(ctx context.Context, db *core.DB, p ProtectionPolicy) (ProtectionPolicy, error) {
	if err := ValidateProtectionPolicy(&p); err != nil {
		return p, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	if _, err := db.SetSetting(ctx, SettingProtection, string(b)); err != nil {
		return p, err
	}
	return p, nil
}

// LockoutEntry exposes one active account cooldown or source ban for inspection.
type LockoutEntry struct {
	Target       string `json:"target"`
	Kind         string `json:"kind"` // account | ip
	Surface      string `json:"surface"`
	Attempts     int    `json:"attempts"`
	OffenseCount int    `json:"offense_count"`
	FirstAttempt string `json:"first_attempt"`
	LastAttempt  string `json:"last_attempt"`
	LockedUntil  string `json:"locked_until"`
	RemainingSec int64  `json:"remaining_sec"`
}

// Decision summarizes the result of recording one failed attempt.
type Decision struct {
	Blocked         bool   `json:"blocked"`
	AccountLocked   bool   `json:"account_locked"`
	SourceBanned    bool   `json:"source_banned"`
	RetryAfterSec   int    `json:"retry_after_sec"`
	SourceKey       string `json:"source_key,omitempty"`
	AccountKey      string `json:"account_key,omitempty"`
	AccountJustLock bool   `json:"-"`
	SourceJustBan   bool   `json:"-"`
}

type attemptRecord struct {
	Surface      string    `json:"surface"`
	Attempts     int       `json:"attempts"`
	OffenseCount int       `json:"offense_count"`
	FirstAttempt time.Time `json:"first_attempt"`
	LastAttempt  time.Time `json:"last_attempt"`
	LockedUntil  time.Time `json:"locked_until,omitempty"`
}

type persistedState struct {
	Accounts map[string]*attemptRecord `json:"accounts"`
	Sources  map[string]*attemptRecord `json:"sources"`
}

// EventCallback receives security transitions when accounts enter cooldown or sources escalate to bans.
type EventCallback func(eventType, kind, target, surface string, attempts int, until time.Time)

// Guard performs bounded, persistent dual-layer repeated-attempt tracking across source networks and accounts.
type Guard struct {
	mu             sync.Mutex
	db             *core.DB
	jail           *Jail
	policy         ProtectionPolicy
	trustedProxies []netip.Prefix
	accounts       map[string]*attemptRecord
	sources        map[string]*attemptRecord
	onEvent        EventCallback
	blockedHits    atomic.Int64
	nowFn          func() time.Time
}

func NewGuard(db *core.DB, jail *Jail, policy ProtectionPolicy, baseProxies []string) *Guard {
	_ = ValidateProtectionPolicy(&policy)
	g := &Guard{
		db:       db,
		jail:     jail,
		policy:   policy,
		accounts: make(map[string]*attemptRecord),
		sources:  make(map[string]*attemptRecord),
		nowFn:    func() time.Time { return time.Now().UTC() },
	}
	g.rebuildProxiesLocked(baseProxies)
	if db != nil {
		g.Load(context.Background())
	}
	return g
}

func (g *Guard) SetEventHook(fn EventCallback) {
	g.mu.Lock()
	g.onEvent = fn
	g.mu.Unlock()
}

func (g *Guard) SetClock(fn func() time.Time) {
	if fn == nil {
		return
	}
	g.mu.Lock()
	g.nowFn = fn
	g.mu.Unlock()
}

func (g *Guard) SetPolicy(p ProtectionPolicy) error {
	if err := ValidateProtectionPolicy(&p); err != nil {
		return err
	}
	g.mu.Lock()
	g.policy = p
	g.rebuildProxiesLocked(nil)
	g.mu.Unlock()
	return nil
}

func (g *Guard) Policy() ProtectionPolicy {
	g.mu.Lock()
	defer g.mu.Unlock()
	cp := g.policy
	cp.CooldownStepsSec = append([]int(nil), g.policy.CooldownStepsSec...)
	cp.TrustedProxies = append([]string(nil), g.policy.TrustedProxies...)
	cp.Surfaces = make(map[string]SurfacePolicy, len(g.policy.Surfaces))
	for k, v := range g.policy.Surfaces {
		cp.Surfaces[k] = v
	}
	return cp
}

func (g *Guard) SetBaseProxies(cidrs []string) {
	g.mu.Lock()
	g.rebuildProxiesLocked(cidrs)
	g.mu.Unlock()
}

func (g *Guard) rebuildProxiesLocked(base []string) {
	seen := make(map[netip.Prefix]bool)
	var out []netip.Prefix
	add := func(raw string) {
		s := strings.TrimSpace(raw)
		if s == "" {
			return
		}
		if p, err := netip.ParsePrefix(s); err == nil {
			p = p.Masked()
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
			return
		}
		if a, err := netip.ParseAddr(s); err == nil {
			a = a.Unmap()
			p := netip.PrefixFrom(a, a.BitLen())
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	for _, c := range base {
		add(c)
	}
	for _, c := range g.policy.TrustedProxies {
		add(c)
	}
	g.trustedProxies = out
}

// NormalizeAccount converts user identifiers into a consistent case-insensitive lookup key.
func NormalizeAccount(ident string) string {
	return strings.ToLower(strings.TrimSpace(ident))
}

// NormalizeSource preserves IPv4 addresses verbatim and groups IPv6 clients by subnet prefix.
func NormalizeSource(rawIP string, ipv6Prefix int) string {
	s := strings.TrimSpace(rawIP)
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return ""
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is4() {
		return addr.String()
	}
	if ipv6Prefix < 32 || ipv6Prefix > 128 {
		ipv6Prefix = 64
	}
	if addr.IsLoopback() {
		return addr.String()
	}
	return netip.PrefixFrom(addr, ipv6Prefix).Masked().String()
}

func (g *Guard) isExemptSourceLocked(rawIP string) bool {
	s := strings.TrimSpace(rawIP)
	if host, _, err := net.SplitHostPort(s); err == nil {
		s = host
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return false
	}
	addr = addr.Unmap().WithZone("")
	if g.jail != nil && g.jail.IsAllowlisted(addr.String()) {
		return true
	}
	for _, p := range g.trustedProxies {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

func (g *Guard) surfaceConfigLocked(surface string) (enabled bool, maxAcc, maxIP int, win, banDur time.Duration) {
	p := g.policy
	if !p.Enabled {
		return false, 0, 0, 0, 0
	}
	sp, ok := p.Surfaces[surface]
	if ok && !sp.Enabled {
		return false, 0, 0, 0, 0
	}
	maxAcc = p.MaxAccountAttempts
	maxIP = p.MaxIPAttempts
	if sp.MaxAttempts > 0 {
		maxAcc = sp.MaxAttempts
		maxIP = sp.MaxAttempts
	}
	winSec := p.WindowSec
	if sp.WindowSec > 0 {
		winSec = sp.WindowSec
	}
	banSec := p.BanDurationSec
	if sp.BanDurationSec > 0 {
		banSec = sp.BanDurationSec
	}
	return true, maxAcc, maxIP, time.Duration(winSec) * time.Second, time.Duration(banSec) * time.Second
}

func (g *Guard) cooldownDurationLocked(offense int) time.Duration {
	steps := g.policy.CooldownStepsSec
	if len(steps) == 0 {
		steps = []int{30, 120, 300, 900, 3600}
	}
	if offense <= 0 {
		offense = 1
	}
	if offense <= len(steps) {
		return time.Duration(steps[offense-1]) * time.Second
	}
	dur := time.Duration(steps[len(steps)-1]) * time.Second
	esc := max(g.policy.BanEscalation, 1)
	extra := min(offense-len(steps), 4)
	for range extra {
		dur *= time.Duration(esc)
	}
	const maxCooldown = 24 * time.Hour
	if dur > maxCooldown {
		dur = maxCooldown
	}
	return dur
}

func (g *Guard) pruneAndBoundLocked(now time.Time) {
	win := time.Duration(g.policy.WindowSec) * time.Second
	if win <= 0 {
		win = 5 * time.Minute
	}
	keepMap := func(m map[string]*attemptRecord) {
		for k, r := range m {
			if !r.LockedUntil.IsZero() && now.Before(r.LockedUntil) {
				continue
			}
			if now.Sub(r.LastAttempt) > win {
				delete(m, k)
			}
		}
		capLimit := g.policy.MaxTracked
		if capLimit <= 0 {
			capLimit = 8192
		}
		for len(m) > capLimit {
			var oldestKey string
			var oldestTime time.Time
			for k, r := range m {
				if oldestKey == "" || r.LastAttempt.Before(oldestTime) {
					oldestKey = k
					oldestTime = r.LastAttempt
				}
			}
			if oldestKey == "" {
				break
			}
			delete(m, oldestKey)
		}
	}
	keepMap(g.accounts)
	keepMap(g.sources)
}

func (g *Guard) snapshotLocked(now time.Time) string {
	g.pruneAndBoundLocked(now)
	st := persistedState{Accounts: g.accounts, Sources: g.sources}
	b, err := json.Marshal(st)
	if err != nil {
		return ""
	}
	return string(b)
}

func (g *Guard) persist(payload string) {
	if g.db == nil || payload == "" {
		return
	}
	_, _ = g.db.SetSetting(context.Background(), SettingState, payload)
}

// Load restores active lockouts and attempt counters from persistent storage.
func (g *Guard) Load(ctx context.Context) {
	if g.db == nil {
		return
	}
	st, err := g.db.GetSetting(ctx, SettingState)
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return
	}
	var saved persistedState
	if err := json.Unmarshal([]byte(st.Value), &saved); err != nil {
		return
	}
	g.mu.Lock()
	now := g.nowFn()
	if saved.Accounts != nil {
		g.accounts = saved.Accounts
	}
	if saved.Sources != nil {
		g.sources = saved.Sources
	}
	g.pruneAndBoundLocked(now)
	var syncBans []struct {
		key    string
		reason string
		dur    time.Duration
	}
	for k, r := range g.sources {
		if !r.LockedUntil.IsZero() && now.Before(r.LockedUntil) {
			syncBans = append(syncBans, struct {
				key    string
				reason string
				dur    time.Duration
			}{key: k, reason: r.Surface, dur: r.LockedUntil.Sub(now)})
		}
	}
	g.mu.Unlock()
	if g.jail != nil {
		for _, sb := range syncBans {
			_ = g.jail.BanTarget(sb.key, sb.reason, sb.dur)
		}
	}
}

// Check returns whether either source network or target account is currently throttled or locked.
func (g *Guard) Check(surface, rawIP, account string) (blocked bool, retryAfter int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	enabled, _, _, _, _ := g.surfaceConfigLocked(surface)
	if !enabled {
		return false, 0
	}
	now := g.nowFn()
	srcKey := NormalizeSource(rawIP, g.policy.IPv6Prefix)
	accKey := NormalizeAccount(account)

	var maxWait time.Duration
	if srcKey != "" && !g.isExemptSourceLocked(rawIP) {
		if rec, ok := g.sources[srcKey]; ok && now.Before(rec.LockedUntil) {
			if w := rec.LockedUntil.Sub(now); w > maxWait {
				maxWait = w
			}
		} else if g.jail != nil && g.jail.IsSourceBanned(rawIP, srcKey) {
			maxWait = time.Duration(max(g.policy.BanDurationSec, 60)) * time.Second
		}
	}
	if accKey != "" {
		if rec, ok := g.accounts[accKey]; ok && now.Before(rec.LockedUntil) {
			if w := rec.LockedUntil.Sub(now); w > maxWait {
				maxWait = w
			}
		}
	}
	if maxWait > 0 {
		g.blockedHits.Add(1)
		sec := int(maxWait.Seconds())
		if maxWait%time.Second != 0 {
			sec++
		}
		return true, max(sec, 1)
	}
	return false, 0
}

// RecordFailure tracks a failed attempt across source subnet and normalized account simultaneously.
func (g *Guard) RecordFailure(surface, rawIP, account string) Decision {
	var dec Decision
	g.mu.Lock()
	enabled, maxAcc, maxIP, win, banDur := g.surfaceConfigLocked(surface)
	if !enabled {
		g.mu.Unlock()
		return dec
	}
	now := g.nowFn()
	srcKey := NormalizeSource(rawIP, g.policy.IPv6Prefix)
	accKey := NormalizeAccount(account)
	dec.SourceKey = srcKey
	dec.AccountKey = accKey

	var srcUntil, accUntil time.Time
	var srcAtt, accAtt int

	if srcKey != "" && !g.isExemptSourceLocked(rawIP) {
		r := g.sources[srcKey]
		if r == nil || (!r.LockedUntil.IsZero() && now.After(r.LockedUntil)) || now.Sub(r.LastAttempt) > win {
			off := 0
			if r != nil {
				off = r.OffenseCount
			}
			r = &attemptRecord{Surface: surface, FirstAttempt: now, OffenseCount: off}
			g.sources[srcKey] = r
		}
		r.Surface = surface
		r.LastAttempt = now
		r.Attempts++
		srcAtt = r.Attempts
		if !r.LockedUntil.IsZero() && now.Before(r.LockedUntil) {
			dec.SourceBanned = true
			srcUntil = r.LockedUntil
		} else if r.Attempts >= maxIP {
			r.OffenseCount++
			dur := banDur
			esc := max(g.policy.BanEscalation, 1)
			for i := 1; i < r.OffenseCount && i < 6; i++ {
				dur *= time.Duration(esc)
			}
			r.LockedUntil = now.Add(dur)
			dec.SourceBanned = true
			dec.SourceJustBan = true
			srcUntil = r.LockedUntil
		}
	}

	if accKey != "" {
		r := g.accounts[accKey]
		if r == nil || (!r.LockedUntil.IsZero() && now.After(r.LockedUntil)) || now.Sub(r.LastAttempt) > win {
			off := 0
			if r != nil {
				off = r.OffenseCount
			}
			r = &attemptRecord{Surface: surface, FirstAttempt: now, OffenseCount: off}
			g.accounts[accKey] = r
		}
		r.Surface = surface
		r.LastAttempt = now
		r.Attempts++
		accAtt = r.Attempts
		if !r.LockedUntil.IsZero() && now.Before(r.LockedUntil) {
			dec.AccountLocked = true
			accUntil = r.LockedUntil
		} else if r.Attempts >= maxAcc {
			r.OffenseCount++
			dur := g.cooldownDurationLocked(r.OffenseCount)
			r.LockedUntil = now.Add(dur)
			dec.AccountLocked = true
			dec.AccountJustLock = true
			accUntil = r.LockedUntil
		}
	}

	var maxWait time.Duration
	if dec.SourceBanned && srcUntil.After(now) {
		if w := srcUntil.Sub(now); w > maxWait {
			maxWait = w
		}
	}
	if dec.AccountLocked && accUntil.After(now) {
		if w := accUntil.Sub(now); w > maxWait {
			maxWait = w
		}
	}
	if maxWait > 0 {
		dec.Blocked = true
		g.blockedHits.Add(1)
		sec := int(maxWait.Seconds())
		if maxWait%time.Second != 0 {
			sec++
		}
		dec.RetryAfterSec = max(sec, 1)
	}
	payload := g.snapshotLocked(now)
	cb := g.onEvent
	g.mu.Unlock()

	g.persist(payload)
	if dec.SourceJustBan && g.jail != nil && srcKey != "" {
		_ = g.jail.BanTarget(srcKey, surface, srcUntil.Sub(now))
	}
	if cb != nil {
		if dec.AccountJustLock {
			cb("security.account_locked", "account", accKey, surface, accAtt, accUntil)
		}
		if dec.SourceJustBan {
			cb("security.bruteforce", "ip", srcKey, surface, srcAtt, srcUntil)
		}
	}
	return dec
}

// RecordSuccess clears an account's consecutive failure counter and active cooldown after verified authentication.
func (g *Guard) RecordSuccess(_, _, account string) {
	accKey := NormalizeAccount(account)
	if accKey == "" {
		return
	}
	g.mu.Lock()
	_, existed := g.accounts[accKey]
	if existed {
		delete(g.accounts, accKey)
	}
	var payload string
	if existed {
		payload = g.snapshotLocked(g.nowFn())
	}
	g.mu.Unlock()
	if existed {
		g.persist(payload)
	}
}

// RecordSSHFailure tracks host SSH authentication failures through the same dual-layer engine.
func (g *Guard) RecordSSHFailure(rawIP, account string) Decision {
	return g.RecordFailure(SurfaceSSH, rawIP, account)
}

// UnlockAccount manually removes an account cooldown and resets its failure history.
func (g *Guard) UnlockAccount(account string) bool {
	accKey := NormalizeAccount(account)
	if accKey == "" {
		return false
	}
	g.mu.Lock()
	_, ok := g.accounts[accKey]
	delete(g.accounts, accKey)
	var payload string
	if ok {
		payload = g.snapshotLocked(g.nowFn())
	}
	cb := g.onEvent
	g.mu.Unlock()
	if ok {
		g.persist(payload)
		if cb != nil {
			cb("security.account_unlocked", "account", accKey, "manual", 0, time.Time{})
		}
	}
	return ok
}

// UnbanSource removes a source IP or subnet ban from both guard state and kernel jail state.
func (g *Guard) UnbanSource(target string) bool {
	raw := strings.TrimSpace(target)
	if raw == "" {
		return false
	}
	g.mu.Lock()
	norm := NormalizeSource(raw, g.policy.IPv6Prefix)
	_, ok1 := g.sources[raw]
	delete(g.sources, raw)
	var ok2 bool
	if norm != "" && norm != raw {
		_, ok2 = g.sources[norm]
		delete(g.sources, norm)
	}
	ok := ok1 || ok2
	var payload string
	if ok {
		payload = g.snapshotLocked(g.nowFn())
	}
	g.mu.Unlock()
	var okJail bool
	if g.jail != nil {
		if g.jail.Unban(raw) {
			okJail = true
		}
		if norm != "" && norm != raw && g.jail.Unban(norm) {
			okJail = true
		}
	}
	if ok {
		g.persist(payload)
	}
	return ok || okJail
}

// ListLockouts returns active account cooldowns and source bans with remaining durations.
func (g *Guard) ListLockouts() (accounts []LockoutEntry, sources []LockoutEntry) {
	g.mu.Lock()
	now := g.nowFn()
	g.pruneAndBoundLocked(now)
	accounts = make([]LockoutEntry, 0)
	for k, r := range g.accounts {
		if r.LockedUntil.IsZero() || !now.Before(r.LockedUntil) {
			continue
		}
		accounts = append(accounts, LockoutEntry{
			Target:       k,
			Kind:         "account",
			Surface:      r.Surface,
			Attempts:     r.Attempts,
			OffenseCount: r.OffenseCount,
			FirstAttempt: r.FirstAttempt.Format(time.RFC3339),
			LastAttempt:  r.LastAttempt.Format(time.RFC3339),
			LockedUntil:  r.LockedUntil.Format(time.RFC3339),
			RemainingSec: max(int64(r.LockedUntil.Sub(now).Seconds()), 0),
		})
	}
	sources = make([]LockoutEntry, 0)
	seen := map[string]bool{}
	for k, r := range g.sources {
		if r.LockedUntil.IsZero() || !now.Before(r.LockedUntil) {
			continue
		}
		seen[k] = true
		sources = append(sources, LockoutEntry{
			Target:       k,
			Kind:         "ip",
			Surface:      r.Surface,
			Attempts:     r.Attempts,
			OffenseCount: r.OffenseCount,
			FirstAttempt: r.FirstAttempt.Format(time.RFC3339),
			LastAttempt:  r.LastAttempt.Format(time.RFC3339),
			LockedUntil:  r.LockedUntil.Format(time.RFC3339),
			RemainingSec: max(int64(r.LockedUntil.Sub(now).Seconds()), 0),
		})
	}
	g.mu.Unlock()
	if g.jail != nil {
		for _, b := range g.jail.ListBans() {
			if seen[b.IP] {
				continue
			}
			sources = append(sources, LockoutEntry{
				Target:       b.IP,
				Kind:         "ip",
				Surface:      b.Reason,
				Attempts:     b.Attempts,
				OffenseCount: b.OffenseCount,
				FirstAttempt: b.BannedAt,
				LastAttempt:  b.BannedAt,
				LockedUntil:  b.ExpiresAt,
				RemainingSec: b.RemainingSec,
			})
		}
	}
	sort.Slice(accounts, func(i, j int) bool { return accounts[i].RemainingSec > accounts[j].RemainingSec })
	sort.Slice(sources, func(i, j int) bool { return sources[i].RemainingSec > sources[j].RemainingSec })
	return accounts, sources
}

// ClearAccountLockoutDirect removes an account lockout directly from persistent settings for local emergency recovery.
func ClearAccountLockoutDirect(ctx context.Context, db *core.DB, account string) (bool, error) {
	if db == nil {
		return false, nil
	}
	accKey := NormalizeAccount(account)
	if accKey == "" {
		return false, nil
	}
	st, err := db.GetSetting(ctx, SettingState)
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return false, nil
	}
	var saved persistedState
	if err := json.Unmarshal([]byte(st.Value), &saved); err != nil {
		return false, err
	}
	if _, ok := saved.Accounts[accKey]; !ok {
		return false, nil
	}
	delete(saved.Accounts, accKey)
	b, err := json.Marshal(saved)
	if err != nil {
		return false, err
	}
	if _, err := db.SetSetting(ctx, SettingState, string(b)); err != nil {
		return false, err
	}
	return true, nil
}
