package docker

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"

	"engine/jobs"
)

// DBMinimalCaps grants official database entrypoints (postgres, pgvector, mysql, mariadb,
// redis, valkey, mongo, clickhouse) the minimal POSIX capabilities required to initialize
// data directories (chown/chmod), drop privileges via setpriv/gosu/su-exec (SETPCAP), and
// tune memory/scheduling (IPC_LOCK/SYS_NICE), while keeping NET_RAW, SYS_ADMIN, SYS_PTRACE,
// and all other dangerous capabilities dropped.
var DBMinimalCaps = []string{"CHOWN", "DAC_OVERRIDE", "DAC_READ_SEARCH", "FOWNER", "SETGID", "SETUID", "SETPCAP", "KILL", "SYS_NICE", "IPC_LOCK"}

// AppMinimalCaps grants application and static containers the minimal POSIX capabilities
// required by official images (setpriv, gosu, su-exec, nginx, caddy, apache, chown, and
// binding privileged ports) while keeping NET_RAW, SYS_ADMIN, SYS_PTRACE, and others dropped.
var AppMinimalCaps = []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID", "SETPCAP", "NET_BIND_SERVICE", "KILL"}

var managedVolRe = regexp.MustCompile(`^lightr_vol_[a-zA-Z0-9][a-zA-Z0-9_.-]{0,120}$`)

// DBNamedVolume returns the deterministic writable Docker named volume for a database service.
func DBNamedVolume(serviceID string) string {
	clean := strings.TrimSpace(serviceID)
	if clean == "" {
		return ""
	}
	return "lightr_vol_" + clean
}

// IsManagedNamedVolume reports whether src is a valid lightr-managed Docker named volume.
func IsManagedNamedVolume(src string) bool {
	return managedVolRe.MatchString(src)
}

// ExternalDBPortMin/Max define the managed host TCP port pool for optional DB external access.
const (
	ExternalDBPortMin = 20000
	ExternalDBPortMax = 29999
)

// SystemReservedPorts cannot be assigned to database external TCP bindings.
var SystemReservedPorts = map[int]string{
	22:   "SSH",
	80:   "HTTP / Caddy",
	443:  "HTTPS / Caddy",
	2019: "Caddy Admin API",
	9090: "lightr Engine API",
}

// IsHostPortFree verifies a TCP port is currently unbound on the host.
func IsHostPortFree(port int) bool {
	if port < 1 || port > 65535 {
		return false
	}
	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}

// ValidateExternalDBPort checks range, reserved system ports, allocated DB ports, and live OS listeners.
func ValidateExternalDBPort(port int, usedPorts map[int]string, selfID string) error {
	if port < 1024 || port > 65535 {
		return fmt.Errorf("external_port must be between 1024 and 65535")
	}
	if reason, reserved := SystemReservedPorts[port]; reserved {
		return fmt.Errorf("port %d is reserved by %s", port, reason)
	}
	if ownerID, taken := usedPorts[port]; taken && ownerID != selfID {
		return fmt.Errorf("port %d is already allocated to another database service", port)
	}
	if !IsHostPortFree(port) {
		if ownerID, ok := usedPorts[port]; ok && ownerID == selfID {
			return nil
		}
		return fmt.Errorf("port %d is already in use on this host", port)
	}
	return nil
}

// AllocateExternalDBPort selects the first free port inside 20000-29999 not in usedPorts and free on the host.
func AllocateExternalDBPort(usedPorts map[int]string, checkHost func(int) bool) (int, error) {
	if checkHost == nil {
		checkHost = IsHostPortFree
	}
	for p := ExternalDBPortMin; p <= ExternalDBPortMax; p++ {
		if _, reserved := SystemReservedPorts[p]; reserved {
			continue
		}
		if _, taken := usedPorts[p]; taken {
			continue
		}
		if checkHost(p) {
			return p, nil
		}
	}
	return 0, fmt.Errorf("no free ports available in managed range %d-%d", ExternalDBPortMin, ExternalDBPortMax)
}

// MapContainerState translates Docker inspect state fields into honest lightr service states.
func MapContainerState(running, restarting, oomKilled bool, dockerStatus string, restartCount, exitCode int) (state, detail string) {
	st := strings.ToLower(strings.TrimSpace(dockerStatus))
	if restarting || st == "restarting" {
		if exitCode != 0 {
			return "restarting", fmt.Sprintf("restarting (exit=%d, restarts=%d)", exitCode, restartCount)
		}
		return "restarting", fmt.Sprintf("restarting (restarts=%d)", restartCount)
	}
	if oomKilled {
		return "crashloop", "killed by OOM"
	}
	if running || st == "running" {
		return "running", ""
	}
	if exitCode != 0 {
		if restartCount >= 3 {
			return "crashloop", fmt.Sprintf("crash loop (exit=%d, restarts=%d)", exitCode, restartCount)
		}
		return "failed", fmt.Sprintf("exited with code %d", exitCode)
	}
	return "stopped", ""
}

// Spec describes a hardened container launched by lightr.
type Spec struct {
	Name          string
	Image         string
	Network       string
	ExtraNetworks []string
	Alias         string
	Env           []string
	Cmd           []string
	Binds         []string
	CapAdd        []string
	Labels        map[string]string
	InternalPort  int
	HostPort      int
	BindPublic    bool
	AutoRemove    bool
	MemoryMB      int
	CPULimit      float64
	PIDsLimit     int
	ShmSizeMB     int
	RestartPolicy string
	Healthcheck   []string
}

// ValidateInternalSpec enforces the zero public host port policy for internal-only services.
func ValidateInternalSpec(spec Spec, allowPublic bool) error {
	if !allowPublic && (spec.BindPublic || spec.HostPort > 0) {
		return fmt.Errorf("security violation: internal-only service cannot publish host port %d (public=%v)", spec.HostPort, spec.BindPublic)
	}
	return nil
}

// BindRoots holds the canonical host directories permitted for container bind mounts.
var BindRoots = []string{"/var/lib/lightr/mounts", "/var/lib/lightr/volumes"}

// ValidateBinds enforces a strict canonical allowlist permitting only managed mount/volume roots
// after absolute and symlink resolution. Rejects relative paths, colons, and sensitive host paths.
func ValidateBinds(binds []string) error {
	return ValidateBindsWithRoots(binds, BindRoots)
}

func ValidateBindsWithRoots(binds, roots []string) error {
	resolvedRoots := make([]string, 0, len(roots))
	for _, r := range roots {
		abs, err := filepath.Abs(strings.TrimSpace(r))
		if err != nil {
			continue
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			resolvedRoots = append(resolvedRoots, real)
		} else {
			resolvedRoots = append(resolvedRoots, filepath.Clean(abs))
		}
	}
	for _, b := range binds {
		src := strings.SplitN(b, ":", 2)[0]
		if src == "" || strings.ContainsRune(src, '\x00') {
			return fmt.Errorf("security violation: bind source %q is invalid", src)
		}
		if IsManagedNamedVolume(src) {
			continue
		}
		if !filepath.IsAbs(src) {
			return fmt.Errorf("security violation: bind source %q must be an absolute path under managed roots", src)
		}
		clean := filepath.Clean(src)
		probe := clean
		var tail []string
		var resolved string
		for {
			if r, err := filepath.EvalSymlinks(probe); err == nil {
				resolved = r
				for i := len(tail) - 1; i >= 0; i-- {
					resolved = filepath.Join(resolved, tail[i])
				}
				break
			}
			parent := filepath.Dir(probe)
			if parent == probe {
				return fmt.Errorf("security violation: bind source %q cannot be resolved safely", src)
			}
			tail = append(tail, filepath.Base(probe))
			probe = parent
		}
		if strings.HasSuffix(resolved, "/docker.sock") || strings.HasSuffix(resolved, "/containerd.sock") || strings.HasSuffix(resolved, "/podman.sock") {
			return fmt.Errorf("security violation: mounting %q is forbidden", src)
		}
		allowed := false
		for _, rr := range resolvedRoots {
			if resolved == rr || strings.HasPrefix(resolved, rr+string(os.PathSeparator)) {
				allowed = true
				break
			}
		}
		if !allowed {
			return fmt.Errorf("security violation: bind mount %q escapes allowed managed roots", src)
		}
	}
	return nil
}

// BuildHostConfig constructs Docker HostConfig for managed containers without imposing
// default CPU, memory, swap, or PID limits. Resources stay unconstrained (0 / nil) unless
// explicitly configured with positive values on spec.
func BuildHostConfig(spec Spec, bindings network.PortMap) *container.HostConfig {
	rp := container.RestartPolicyUnlessStopped
	switch spec.RestartPolicy {
	case "always":
		rp = container.RestartPolicyAlways
	case "on-failure":
		rp = container.RestartPolicyOnFailure
	case "no":
		rp = container.RestartPolicyDisabled
	}
	if spec.AutoRemove {
		rp = container.RestartPolicyDisabled
	}
	var res container.Resources
	if spec.MemoryMB > 0 {
		res.Memory = int64(spec.MemoryMB) * 1024 * 1024
	}
	if spec.CPULimit > 0 {
		res.NanoCPUs = int64(spec.CPULimit * 1e9)
	}
	if spec.PIDsLimit > 0 {
		pids := int64(spec.PIDsLimit)
		res.PidsLimit = &pids
	}
	return &container.HostConfig{
		Binds: spec.Binds, PortBindings: bindings, AutoRemove: spec.AutoRemove,
		ReadonlyRootfs: false,
		ShmSize:        int64(spec.ShmSizeMB) * 1024 * 1024,
		CapDrop:        []string{"ALL"},
		CapAdd:         spec.CapAdd,
		SecurityOpt:    []string{"no-new-privileges:true"},
		LogConfig:      container.LogConfig{Type: "json-file", Config: map[string]string{"max-size": "10m", "max-file": "3"}},
		RestartPolicy:  container.RestartPolicy{Name: rp},
		Resources:      res,
	}
}

// BuildPortBindings constructs Docker ExposedPorts and PortBindings for a container.
// When bindPublic is true and hostPort > 0, it binds strictly to 0.0.0.0:<hostPort> -> <internalPort>/tcp.
// When hostPort <= 0, PortBindings stays empty so no host port is exposed.
func BuildPortBindings(internalPort, hostPort int, bindPublic bool) (network.PortSet, network.PortMap, error) {
	exposed := network.PortSet{}
	bindings := network.PortMap{}
	if internalPort > 0 {
		p, err := network.ParsePort(fmt.Sprintf("%d/tcp", internalPort))
		if err != nil {
			return nil, nil, err
		}
		exposed[p] = struct{}{}
		if hostPort > 0 {
			addr := netip.MustParseAddr("127.0.0.1")
			if bindPublic {
				addr = netip.MustParseAddr("0.0.0.0")
			}
			bindings[p] = []network.PortBinding{{HostIP: addr, HostPort: strconv.Itoa(hostPort)}}
		}
	}
	return exposed, bindings, nil
}

// VerifyHostPortBound confirms via Docker inspect that <internalPort>/tcp is mapped
// to host port <hostPort> on 0.0.0.0 (or ::).
func (c *Client) VerifyHostPortBound(ctx context.Context, containerID string, internalPort, hostPort int) error {
	p, err := network.ParsePort(fmt.Sprintf("%d/tcp", internalPort))
	if err != nil {
		return err
	}
	insp, err := c.Inspect(ctx, containerID)
	if err != nil {
		return fmt.Errorf("inspect container for port binding: %w", err)
	}
	if insp.Container.NetworkSettings == nil {
		return fmt.Errorf("container has no network settings after start")
	}
	list := insp.Container.NetworkSettings.Ports[p]
	wantPort := strconv.Itoa(hostPort)
	for _, b := range list {
		ip := b.HostIP.String()
		if b.HostPort == wantPort && (ip == "0.0.0.0" || ip == "::" || ip == "") {
			return nil
		}
	}
	return fmt.Errorf("docker did not bind 0.0.0.0:%d -> %d/tcp (observed: %v)", hostPort, internalPort, list)
}

// VerifyTCPListen polls host:port over TCP until a connection succeeds or timeout expires.
func VerifyTCPListen(ctx context.Context, host string, port int, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		d := net.Dialer{Timeout: 500 * time.Millisecond}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return fmt.Errorf("port %d is not accepting TCP connections on %s: %v", port, host, lastErr)
}

func (c *Client) CreateAndStart(ctx context.Context, spec Spec) (string, error) {
	if err := ValidateInternalSpec(spec, spec.BindPublic); err != nil {
		return "", err
	}
	roots := BindRoots
	c.mu.Lock()
	if len(c.bindRoots) > 0 {
		roots = append([]string(nil), c.bindRoots...)
	}
	c.mu.Unlock()
	if err := ValidateBindsWithRoots(spec.Binds, roots); err != nil {
		return "", err
	}
	if spec.Network != "" {
		if err := c.EnsureNetwork(ctx, spec.Network); err != nil {
			return "", err
		}
	}
	exposed, bindings, err := BuildPortBindings(spec.InternalPort, spec.HostPort, spec.BindPublic)
	if err != nil {
		return "", err
	}
	labels := map[string]string{"lightr.managed": "true"}
	for k, v := range spec.Labels {
		labels[k] = v
	}
	cfg := &container.Config{Image: spec.Image, Env: spec.Env, Cmd: spec.Cmd, Labels: labels, ExposedPorts: exposed}
	if len(spec.Healthcheck) > 0 {
		cfg.Healthcheck = &container.HealthConfig{Test: spec.Healthcheck, Interval: 10 * time.Second, Timeout: 5 * time.Second, Retries: 5}
	}
	hostCfg := BuildHostConfig(spec, bindings)
	var netCfg *network.NetworkingConfig
	if spec.Network != "" {
		ep := &network.EndpointSettings{}
		if spec.Alias != "" {
			ep.Aliases = []string{spec.Alias}
		}
		netCfg = &network.NetworkingConfig{EndpointsConfig: map[string]*network.EndpointSettings{spec.Network: ep}}
	}
	created, err := c.cli.ContainerCreate(ctx, client.ContainerCreateOptions{Name: spec.Name, Config: cfg, HostConfig: hostCfg, NetworkingConfig: netCfg})
	if err != nil {
		return "", fmt.Errorf("create container %q: %w", spec.Name, err)
	}
	if _, err := c.cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		_, _ = c.cli.ContainerRemove(ctx, created.ID, client.ContainerRemoveOptions{Force: true})
		return "", fmt.Errorf("start container %q: %w", spec.Name, err)
	}
	for _, extra := range spec.ExtraNetworks {
		if extra != "" && extra != spec.Network {
			if err := c.EnsureNetwork(ctx, extra); err == nil {
				_, _ = c.cli.NetworkConnect(ctx, extra, client.NetworkConnectOptions{Container: created.ID})
			}
		}
	}
	return created.ID, nil
}

func (c *Client) Start(ctx context.Context, id string) error {
	_, err := c.cli.ContainerStart(ctx, id, client.ContainerStartOptions{})
	return err
}

func (c *Client) Stop(ctx context.Context, id string, timeoutSec int) error {
	c.MarkIntentional(id)
	t := timeoutSec
	_, err := c.cli.ContainerStop(ctx, id, client.ContainerStopOptions{Timeout: &t})
	return err
}

func (c *Client) Restart(ctx context.Context, id string, timeoutSec int) error {
	c.MarkIntentional(id)
	t := timeoutSec
	_, err := c.cli.ContainerRestart(ctx, id, client.ContainerRestartOptions{Timeout: &t})
	return err
}

func (c *Client) Remove(ctx context.Context, id string) error {
	c.MarkIntentional(id)
	_, err := c.cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
	return err
}

func (c *Client) Inspect(ctx context.Context, id string) (client.ContainerInspectResult, error) {
	return c.cli.ContainerInspect(ctx, id, client.ContainerInspectOptions{})
}

func (c *Client) List(ctx context.Context, all bool) (client.ContainerListResult, error) {
	return c.cli.ContainerList(ctx, client.ContainerListOptions{All: all})
}

func (c *Client) Stats(ctx context.Context, id string) (json.RawMessage, error) {
	res, err := c.cli.ContainerStats(ctx, id, client.ContainerStatsOptions{Stream: false})
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return json.RawMessage(data), err
}

// StatsStream opens a continuous native Docker cgroup stats stream for real-time telemetry.
func (c *Client) StatsStream(ctx context.Context, id string) (io.ReadCloser, error) {
	res, err := c.cli.ContainerStats(ctx, id, client.ContainerStatsOptions{Stream: true})
	if err != nil {
		return nil, err
	}
	return res.Body, nil
}

func (c *Client) BridgeIP(ctx context.Context, containerID, networkName string) (string, []int, error) {
	insp, err := c.Inspect(ctx, containerID)
	if err != nil {
		return "", nil, err
	}
	var ip string
	if insp.Container.NetworkSettings != nil {
		if es, ok := insp.Container.NetworkSettings.Networks[networkName]; ok && es.IPAddress.IsValid() {
			ip = es.IPAddress.String()
		}
		if ip == "" {
			for _, es := range insp.Container.NetworkSettings.Networks {
				if es.IPAddress.IsValid() {
					ip = es.IPAddress.String()
					break
				}
			}
		}
	}
	var exposed []int
	if insp.Container.Config != nil {
		for p := range insp.Container.Config.ExposedPorts {
			if p.Num() > 0 {
				exposed = append(exposed, int(p.Num()))
			}
		}
	}
	return ip, exposed, nil
}

func (c *Client) Pull(ctx context.Context, ref, regURL, user, pass string, emit jobs.Emit) error {
	opts := client.ImagePullOptions{}
	if user != "" || pass != "" {
		b, _ := json.Marshal(map[string]string{"username": user, "password": pass, "serveraddress": regURL})
		opts.RegistryAuth = base64.StdEncoding.EncodeToString(b)
	}
	resp, err := c.cli.ImagePull(ctx, ref, opts)
	if err != nil {
		return err
	}
	defer resp.Close()
	sc := bufio.NewScanner(resp)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if emit != nil {
			emit("stdout", sc.Text())
		}
	}
	return sc.Err()
}

func (c *Client) Prune(ctx context.Context, emit jobs.Emit) (uint64, error) {
	img, err := c.cli.ImagePrune(ctx, client.ImagePruneOptions{})
	if err != nil {
		return 0, err
	}
	cache, err := c.cli.BuildCachePrune(ctx, client.BuildCachePruneOptions{})
	if err != nil {
		return img.Report.SpaceReclaimed, err
	}
	total := img.Report.SpaceReclaimed + cache.Report.SpaceReclaimed
	if emit != nil {
		emit("stdout", fmt.Sprintf("Reclaimed %d bytes (images=%d, build_cache=%d)", total, img.Report.SpaceReclaimed, cache.Report.SpaceReclaimed))
	}
	return total, nil
}

func (c *Client) RunOneOff(ctx context.Context, spec Spec, emit jobs.Emit) (int64, error) {
	spec.AutoRemove = true
	cid, err := c.CreateAndStart(ctx, spec)
	if err != nil {
		return -1, err
	}
	defer c.MarkIntentional(cid)
	if rc, err := c.cli.ContainerLogs(ctx, cid, client.ContainerLogsOptions{ShowStdout: true, ShowStderr: true, Follow: true}); err == nil {
		prOut, pwOut := io.Pipe()
		prErr, pwErr := io.Pipe()
		done := make(chan struct{}, 2)
		scan := func(stream string, r io.Reader) {
			defer func() { done <- struct{}{} }()
			sc := bufio.NewScanner(r)
			sc.Buffer(make([]byte, 32*1024), 512*1024)
			for sc.Scan() {
				if emit != nil {
					emit(stream, sc.Text())
				}
			}
		}
		go scan("stdout", prOut)
		go scan("stderr", prErr)
		_, _ = stdcopy.StdCopy(pwOut, pwErr, rc)
		_ = pwOut.Close()
		_ = pwErr.Close()
		<-done
		<-done
		_ = rc.Close()
	}
	wr := c.cli.ContainerWait(ctx, cid, client.ContainerWaitOptions{Condition: container.WaitConditionNextExit})
	select {
	case err := <-wr.Error:
		return -1, err
	case st := <-wr.Result:
		return st.StatusCode, nil
	case <-ctx.Done():
		_ = c.Remove(context.Background(), cid)
		return -1, ctx.Err()
	}
}
