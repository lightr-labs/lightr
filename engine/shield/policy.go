package shield

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"

	"engine/core"
)

const SettingPolicy = "shield_policy"

// Rule defines one host firewall port or traffic rule.
type Rule struct {
	ID          string `json:"id"`
	Proto       string `json:"proto"` // tcp | udp
	PortStart   int    `json:"port_start"`
	PortEnd     int    `json:"port_end"`
	Action      string `json:"action"` // allow | deny
	SourceCIDR  string `json:"source_cidr,omitempty"`
	Enabled     bool   `json:"enabled"`
	Description string `json:"description,omitempty"`
}

// ListEntry defines one permanent IP or CIDR allowlist or denylist entry.
type ListEntry struct {
	Value       string `json:"value"`
	Description string `json:"description,omitempty"`
}

// Policy holds host kernel firewall, DDoS, rate-limit, and brute-force settings.
type Policy struct {
	Enabled        bool        `json:"enabled"`
	DefaultPolicy  string      `json:"default_policy"` // drop | accept
	SSHPort        int         `json:"ssh_port"`
	WebPorts       []int       `json:"web_ports"`
	SYNFlood       bool        `json:"syn_flood"`
	ConnRateLimit  int         `json:"conn_rate_limit"` // new connections per second per source
	ICMPLimit      int         `json:"icmp_limit"`      // packets per second
	DropInvalid    bool        `json:"drop_invalid"`
	MaxAttempts    int         `json:"max_attempts"`
	WindowSec      int         `json:"window_sec"`
	BanDurationSec int         `json:"ban_duration_sec"`
	BanEscalation  int         `json:"ban_escalation"` // multiplier for repeat offenders
	HTTPRateLimit  int         `json:"http_rate_limit"`
	HTTPBurst      int         `json:"http_burst"`
	SlowTimeoutSec int         `json:"slow_timeout_sec"`
	DeadmanSec     int         `json:"deadman_sec"`
	Allowlist      []ListEntry `json:"allowlist"`
	Denylist       []ListEntry `json:"denylist"`
	Rules          []Rule      `json:"rules"`
}

func DefaultPolicy() Policy {
	return Policy{
		Enabled:        true,
		DefaultPolicy:  "drop",
		SSHPort:        22,
		WebPorts:       []int{80, 443},
		SYNFlood:       true,
		ConnRateLimit:  100,
		ICMPLimit:      10,
		DropInvalid:    true,
		MaxAttempts:    5,
		WindowSec:      300,
		BanDurationSec: 900,
		BanEscalation:  2,
		HTTPRateLimit:  120,
		HTTPBurst:      60,
		SlowTimeoutSec: 15,
		DeadmanSec:     60,
		Allowlist:      []ListEntry{},
		Denylist:       []ListEntry{},
		Rules:          []Rule{},
	}
}

func ValidateRule(r Rule) error {
	p := strings.ToLower(strings.TrimSpace(r.Proto))
	if p != "tcp" && p != "udp" {
		return fmt.Errorf("protocol must be tcp or udp")
	}
	if r.PortStart < 1 || r.PortStart > 65535 || r.PortEnd < r.PortStart || r.PortEnd > 65535 {
		return fmt.Errorf("port range must be between 1 and 65535")
	}
	a := strings.ToLower(strings.TrimSpace(r.Action))
	if a != "allow" && a != "deny" {
		return fmt.Errorf("action must be allow or deny")
	}
	if strings.TrimSpace(r.SourceCIDR) != "" {
		if err := ValidateIPOrCIDR(r.SourceCIDR); err != nil {
			return err
		}
	}
	return nil
}

func ValidateIPOrCIDR(raw string) error {
	s := strings.TrimSpace(raw)
	if net.ParseIP(s) != nil {
		return nil
	}
	if _, _, err := net.ParseCIDR(s); err == nil {
		return nil
	}
	return fmt.Errorf("invalid IP or CIDR %q", raw)
}

func ValidatePolicy(p *Policy) error {
	def := DefaultPolicy()
	if p.DefaultPolicy == "" {
		p.DefaultPolicy = "drop"
	}
	if p.DefaultPolicy != "drop" && p.DefaultPolicy != "accept" {
		return errors.New("default_policy must be drop or accept")
	}
	if p.SSHPort < 0 || p.SSHPort > 65535 {
		return errors.New("invalid ssh_port")
	}
	if p.SSHPort == 0 {
		p.SSHPort = def.SSHPort
	}
	if p.MaxAttempts <= 0 {
		p.MaxAttempts = def.MaxAttempts
	}
	if p.WindowSec <= 0 {
		p.WindowSec = def.WindowSec
	}
	if p.BanDurationSec <= 0 {
		p.BanDurationSec = def.BanDurationSec
	}
	if p.BanEscalation <= 0 {
		p.BanEscalation = def.BanEscalation
	}
	if p.DeadmanSec <= 0 {
		p.DeadmanSec = def.DeadmanSec
	}
	if p.ConnRateLimit < 0 || p.ICMPLimit < 0 || p.HTTPRateLimit < 0 || p.HTTPBurst < 0 || p.SlowTimeoutSec < 0 {
		return errors.New("rate limits and timeouts must be non-negative")
	}
	for _, wp := range p.WebPorts {
		if wp < 1 || wp > 65535 {
			return errors.New("invalid web port")
		}
	}
	for _, e := range p.Allowlist {
		if err := ValidateIPOrCIDR(e.Value); err != nil {
			return err
		}
	}
	for _, e := range p.Denylist {
		if err := ValidateIPOrCIDR(e.Value); err != nil {
			return err
		}
	}
	for _, r := range p.Rules {
		if err := ValidateRule(r); err != nil {
			return err
		}
	}
	return nil
}

// CheckCriticalPorts guards against accidental closure of active SSH or web ingress ports.
func CheckCriticalPorts(p Policy, activeSSH int, activeWeb []int) []string {
	if !p.Enabled || p.DefaultPolicy != "drop" {
		return nil
	}
	var warnings []string
	if activeSSH > 0 && !portAllowed(p, "tcp", activeSSH) && p.SSHPort != activeSSH {
		warnings = append(warnings, fmt.Sprintf("active SSH port %d would be blocked", activeSSH))
	}
	for _, wp := range activeWeb {
		found := false
		for _, cfgW := range p.WebPorts {
			if cfgW == wp {
				found = true
				break
			}
		}
		if !found && !portAllowed(p, "tcp", wp) {
			warnings = append(warnings, fmt.Sprintf("active web ingress port %d would be blocked", wp))
		}
	}
	return warnings
}

func portAllowed(p Policy, proto string, port int) bool {
	for _, r := range p.Rules {
		if !r.Enabled || strings.ToLower(r.Proto) != proto || strings.ToLower(r.Action) != "allow" {
			continue
		}
		if port >= r.PortStart && port <= r.PortEnd && r.SourceCIDR == "" {
			return true
		}
	}
	return false
}

func LoadPolicy(ctx context.Context, db *core.DB) Policy {
	p := DefaultPolicy()
	if db == nil {
		return p
	}
	if st, err := db.GetSetting(ctx, SettingPolicy); err == nil && st.Value != "" {
		var saved Policy
		if json.Unmarshal([]byte(st.Value), &saved) == nil {
			if ValidatePolicy(&saved) == nil {
				return saved
			}
		}
	}
	return p
}

func SavePolicy(ctx context.Context, db *core.DB, p Policy) (Policy, error) {
	if err := ValidatePolicy(&p); err != nil {
		return p, err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	if _, err := db.SetSetting(ctx, SettingPolicy, string(b)); err != nil {
		return p, err
	}
	return p, nil
}

// RenderNFT compiles a deterministic kernel firewall ruleset preserving container bridge routing.
func RenderNFT(p Policy, activeBans []string) string {
	var b strings.Builder
	b.WriteString("table inet host_shield {\n")
	b.WriteString("  set allow4 { type ipv4_addr; flags interval; }\n")
	b.WriteString("  set deny4 { type ipv4_addr; flags interval; timeout; }\n")
	b.WriteString("  chain input {\n")
	b.WriteString("    type filter hook input priority 0; policy " + p.DefaultPolicy + ";\n")
	b.WriteString("    iif lo accept\n")
	b.WriteString("    ct state established,related accept\n")
	if p.DropInvalid {
		b.WriteString("    ct state invalid drop\n")
	}
	for _, e := range p.Allowlist {
		if ip := net.ParseIP(strings.TrimSpace(e.Value)); ip != nil && ip.To4() != nil {
			fmt.Fprintf(&b, "    ip saddr %s accept\n", ip.String())
		} else if _, n, err := net.ParseCIDR(strings.TrimSpace(e.Value)); err == nil && n.IP.To4() != nil {
			fmt.Fprintf(&b, "    ip saddr %s accept\n", n.String())
		}
	}
	for _, e := range p.Denylist {
		if err := ValidateIPOrCIDR(e.Value); err == nil {
			if strings.Contains(e.Value, ":") {
				fmt.Fprintf(&b, "    ip6 saddr %s drop\n", strings.TrimSpace(e.Value))
			} else {
				fmt.Fprintf(&b, "    ip saddr %s drop\n", strings.TrimSpace(e.Value))
			}
		}
	}
	for _, banIP := range activeBans {
		s := strings.TrimSpace(banIP)
		if ip := net.ParseIP(s); ip != nil {
			if ip.To4() != nil {
				fmt.Fprintf(&b, "    ip saddr %s drop\n", ip.String())
			} else {
				fmt.Fprintf(&b, "    ip6 saddr %s drop\n", ip.String())
			}
		} else if _, n, err := net.ParseCIDR(s); err == nil {
			if n.IP.To4() != nil {
				fmt.Fprintf(&b, "    ip saddr %s drop\n", n.String())
			} else {
				fmt.Fprintf(&b, "    ip6 saddr %s drop\n", n.String())
			}
		}
	}
	if p.SYNFlood && p.ConnRateLimit > 0 {
		fmt.Fprintf(&b, "    tcp flags syn ct state new limit rate over %d/second drop\n", p.ConnRateLimit)
	}
	if p.ICMPLimit > 0 {
		fmt.Fprintf(&b, "    ip protocol icmp limit rate %d/second accept\n", p.ICMPLimit)
		fmt.Fprintf(&b, "    ip6 nexthdr icmpv6 limit rate %d/second accept\n", p.ICMPLimit)
	}
	if p.SSHPort > 0 {
		fmt.Fprintf(&b, "    tcp dport %d ct state new accept\n", p.SSHPort)
	}
	for _, wp := range p.WebPorts {
		fmt.Fprintf(&b, "    tcp dport %d accept\n", wp)
	}
	for _, r := range p.Rules {
		if !r.Enabled {
			continue
		}
		verdict := "accept"
		if strings.ToLower(r.Action) == "deny" {
			verdict = "drop"
		}
		portExpr := fmt.Sprintf("%d", r.PortStart)
		if r.PortEnd > r.PortStart {
			portExpr = fmt.Sprintf("%d-%d", r.PortStart, r.PortEnd)
		}
		srcExpr := ""
		if strings.TrimSpace(r.SourceCIDR) != "" {
			if strings.Contains(r.SourceCIDR, ":") {
				srcExpr = "ip6 saddr " + strings.TrimSpace(r.SourceCIDR) + " "
			} else {
				srcExpr = "ip saddr " + strings.TrimSpace(r.SourceCIDR) + " "
			}
		}
		fmt.Fprintf(&b, "    %s%s dport %s %s\n", srcExpr, strings.ToLower(r.Proto), portExpr, verdict)
	}
	b.WriteString("  }\n")
	// Preserve container bridge routing and outbound container connectivity explicitly.
	b.WriteString("  chain forward {\n")
	b.WriteString("    type filter hook forward priority 0; policy accept;\n")
	b.WriteString("    ct state established,related accept\n")
	b.WriteString("  }\n")
	b.WriteString("}\n")
	return b.String()
}
