package docker

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// ErrLoopbackOnly is returned when a container listens exclusively on loopback.
var ErrLoopbackOnly = errors.New("container is listening on loopback only")

type Socket struct {
	IP       net.IP
	Port     int
	Loopback bool
	Wildcard bool
	IPv6     bool
}

// ParseProcNet parses Linux /proc/<pid>/net/tcp or tcp6 content for LISTEN (0A) sockets.
func ParseProcNet(content string, ipv6 bool) []Socket {
	var out []Socket
	sc := bufio.NewScanner(strings.NewReader(content))
	first := true
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if first {
			first = false
			if strings.HasPrefix(line, "sl") {
				continue
			}
		}
		fields := strings.Fields(line)
		if len(fields) < 4 || strings.ToUpper(fields[3]) != "0A" {
			continue
		}
		parts := strings.SplitN(fields[1], ":", 2)
		if len(parts) != 2 {
			continue
		}
		port, err := strconv.ParseUint(parts[1], 16, 16)
		if err != nil || port == 0 {
			continue
		}
		ip := parseHexIP(parts[0], ipv6)
		if ip == nil {
			continue
		}
		out = append(out, Socket{IP: ip, Port: int(port), Loopback: ip.IsLoopback(), Wildcard: ip.IsUnspecified(), IPv6: ipv6})
	}
	return out
}

func parseHexIP(h string, ipv6 bool) net.IP {
	raw, err := hex.DecodeString(h)
	if err != nil {
		return nil
	}
	if !ipv6 && len(raw) == 4 {
		return net.IPv4(raw[3], raw[2], raw[1], raw[0])
	}
	if ipv6 && len(raw) == 16 {
		out := make(net.IP, 16)
		for w := range 4 {
			off := w * 4
			out[off], out[off+1], out[off+2], out[off+3] = raw[off+3], raw[off+2], raw[off+1], raw[off]
		}
		if v4 := out.To4(); v4 != nil {
			return v4
		}
		return out
	}
	return nil
}

// PickPort selects the best reachable port (ExposedPorts -> envPort -> lowest non-ephemeral).
func PickPort(sockets []Socket, exposed []int, envPort int) (int, error) {
	var reach, loop []int
	seenR, seenL := map[int]bool{}, map[int]bool{}
	for _, s := range sockets {
		if s.Loopback {
			if !seenL[s.Port] {
				seenL[s.Port] = true
				loop = append(loop, s.Port)
			}
			continue
		}
		if !seenR[s.Port] {
			seenR[s.Port] = true
			reach = append(reach, s.Port)
		}
	}
	if len(reach) == 0 {
		if len(loop) > 0 {
			return 0, fmt.Errorf("%w: App is listening on 127.0.0.1:%d only; bind to 0.0.0.0 to receive traffic", ErrLoopbackOnly, loop[0])
		}
		return 0, nil
	}
	for _, ep := range exposed {
		if seenR[ep] {
			return ep, nil
		}
	}
	if envPort > 0 && seenR[envPort] {
		return envPort, nil
	}
	best := reach[0]
	for _, p := range reach[1:] {
		if (best >= 32768 && p < 32768) || ((best >= 32768) == (p >= 32768) && p < best) {
			best = p
		}
	}
	return best, nil
}

func (c *Client) DiscoverPort(ctx context.Context, containerID, containerIP string, exposed []int, envPort int, hcPath string, timeout time.Duration, logFn func(string)) (int, error) {
	if timeout <= 0 {
		timeout = 45 * time.Second
	}
	deadline := time.Now().Add(timeout)
	var loopSince time.Time
	httpCli := &http.Client{Timeout: 2 * time.Second}
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()

	for {
		insp, err := c.Inspect(ctx, containerID)
		if err != nil {
			return 0, err
		}
		if insp.Container.State == nil || !insp.Container.State.Running {
			return 0, errors.New("container exited before opening a listening port")
		}
		if pid := insp.Container.State.Pid; pid > 0 {
			var socks []Socket
			if raw4, err := os.ReadFile(fmt.Sprintf("/proc/%d/net/tcp", pid)); err == nil {
				socks = append(socks, ParseProcNet(string(raw4), false)...)
			}
			if raw6, err := os.ReadFile(fmt.Sprintf("/proc/%d/net/tcp6", pid)); err == nil {
				socks = append(socks, ParseProcNet(string(raw6), true)...)
			}
			port, pErr := PickPort(socks, exposed, envPort)
			if errors.Is(pErr, ErrLoopbackOnly) {
				if loopSince.IsZero() {
					loopSince = time.Now()
				}
				if time.Since(loopSince) >= 10*time.Second {
					return 0, pErr
				}
			} else if port > 0 {
				if logFn != nil {
					logFn(fmt.Sprintf("Detected listening socket %s:%d", containerIP, port))
				}
				if ProbeHTTP(ctx, httpCli, containerIP, port, hcPath) {
					return port, nil
				}
			}
		}
		if time.Now().After(deadline) {
			return 0, fmt.Errorf("timed out after %s discovering listening HTTP port", timeout)
		}
		select {
		case <-ctx.Done():
			return 0, ctx.Err()
		case <-tick.C:
		}
	}
}

func ProbeHTTP(ctx context.Context, cli *http.Client, ip string, port int, hcPath string) bool {
	if net.ParseIP(ip) == nil || port <= 0 || port > 65535 {
		return false
	}
	addr := net.JoinHostPort(ip, strconv.Itoa(port))
	p := strings.TrimSpace(hcPath)
	if p == "" {
		p = "/"
	}
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, " \t\r\n@\\") {
		return false
	}
	parsedPath, err := url.ParseRequestURI(p)
	if err != nil || parsedPath.Scheme != "" || parsedPath.Host != "" || parsedPath.User != nil {
		return false
	}
	u := url.URL{Scheme: "http", Host: addr, Path: parsedPath.Path, RawQuery: parsedPath.RawQuery}
	conn, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return false
	}
	_ = conn.Close()
	cCopy := *cli
	cCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return false
	}
	resp, err := cCopy.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	if hcPath != "" {
		return resp.StatusCode >= 200 && resp.StatusCode < 400
	}
	return resp.StatusCode >= 100 && resp.StatusCode <= 599
}
