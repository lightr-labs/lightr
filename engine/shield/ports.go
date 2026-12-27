package shield

import (
	"os"
	"sort"

	"engine/docker"
)

// ListeningPort describes one active host listening socket and its firewall posture.
type ListeningPort struct {
	Proto     string `json:"proto"`
	Port      int    `json:"port"`
	Interface string `json:"interface"`
	Exposure  string `json:"exposure"` // loopback | allowed | blocked
}

// InspectPorts reads active host listening sockets and evaluates firewall exposure against policy.
func InspectPorts(p Policy) []ListeningPort {
	seen := map[int]ListeningPort{}
	addFile := func(src string, ipv6 bool) {
		raw, err := os.ReadFile(src)
		if err != nil {
			return
		}
		for _, s := range docker.ParseProcNet(string(raw), ipv6) {
			exp := "blocked"
			if s.Loopback {
				exp = "loopback"
			} else if !p.Enabled || p.DefaultPolicy == "accept" || s.Port == p.SSHPort || portAllowed(p, "tcp", s.Port) {
				exp = "allowed"
			} else {
				for _, wp := range p.WebPorts {
					if wp == s.Port {
						exp = "allowed"
						break
					}
				}
			}
			iface := s.IP.String()
			if s.Wildcard {
				if ipv6 {
					iface = "::"
				} else {
					iface = "0.0.0.0"
				}
			}
			seen[s.Port] = ListeningPort{
				Proto:     "tcp",
				Port:      s.Port,
				Interface: iface,
				Exposure:  exp,
			}
		}
	}
	addFile("/proc/net/tcp", false)
	addFile("/proc/net/tcp6", true)
	out := make([]ListeningPort, 0, len(seen))
	for _, lp := range seen {
		out = append(out, lp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Port < out[j].Port })
	return out
}
