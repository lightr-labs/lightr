package cluster

import (
	"context"
	"encoding/json"
	"io"
	"sync"
	"time"

	"engine/core"
)

const (
	EventNodeOffline = "node.offline"
	EventNodeOnline  = "node.online"
)

// Emitter dispatches cluster node status notifications.
type Emitter interface {
	Emit(evtType, title, msg string, meta map[string]any)
}

// Heartbeat pings remote worker nodes every 15s and emits node.offline / node.online transitions.
type Heartbeat struct {
	db     *core.DB
	proxy  *Proxy
	emit   Emitter
	mu     sync.Mutex
	fails  map[string]int
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewHeartbeat(db *core.DB, proxy *Proxy, emit Emitter) *Heartbeat {
	return &Heartbeat{db: db, proxy: proxy, emit: emit, fails: make(map[string]int)}
}

func (h *Heartbeat) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	h.cancel = cancel
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		h.Tick(ctx)
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				h.Tick(ctx)
			}
		}
	}()
}

func (h *Heartbeat) Stop() {
	if h.cancel != nil {
		h.cancel()
	}
	h.wg.Wait()
}

func (h *Heartbeat) Tick(ctx context.Context) {
	nodes, err := h.db.ListNodes(ctx)
	if err != nil {
		return
	}
	active := make(map[string]bool, len(nodes))
	for i := range nodes {
		n := &nodes[i]
		active[n.ID] = true
		if n.Local {
			continue
		}
		h.CheckNode(ctx, n)
	}
	h.mu.Lock()
	for id := range h.fails {
		if !active[id] {
			delete(h.fails, id)
		}
	}
	h.mu.Unlock()
}

func (h *Heartbeat) CheckNode(ctx context.Context, n *core.Node) bool {
	resp, err := h.proxy.GetJSON(ctx, n, "/v1/system/info")
	if err != nil || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		h.mu.Lock()
		h.fails[n.ID]++
		cnt := h.fails[n.ID]
		h.mu.Unlock()
		if cnt >= 3 && n.Status != "offline" {
			n.Status = "offline"
			if err := h.db.UpdateNode(ctx, n); err == nil && h.emit != nil {
				h.emit.Emit(EventNodeOffline, "Node offline: "+n.Name, n.Hostname+" failed 3 consecutive heartbeats", map[string]any{"node_id": n.ID})
			}
		}
		return false
	}
	var info struct {
		Version string `json:"version"`
		OSInfo  string `json:"os_info"`
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	_ = resp.Body.Close()
	_ = json.Unmarshal(b, &info)
	if info.Version != "" {
		n.Version = info.Version
	}
	if info.OSInfo != "" {
		n.OSInfo = info.OSInfo
	}

	if mResp, err := h.proxy.GetJSON(ctx, n, "/v1/system/metrics"); err == nil && mResp.StatusCode < 300 {
		var m struct {
			Memory struct{ Total int64 `json:"total"` } `json:"memory"`
			Disk   struct{ Total int64 `json:"total"` } `json:"disk"`
		}
		mb, _ := io.ReadAll(io.LimitReader(mResp.Body, 1<<16))
		_ = mResp.Body.Close()
		_ = json.Unmarshal(mb, &m)
		if m.Memory.Total > 0 {
			n.MemTotal = m.Memory.Total
		}
		if m.Disk.Total > 0 {
			n.DiskTotal = m.Disk.Total
		}
	} else if mResp != nil {
		_ = mResp.Body.Close()
	}

	wasOffline := n.Status == "offline"
	h.mu.Lock()
	h.fails[n.ID] = 0
	h.mu.Unlock()
	n.Status = "online"
	n.LastSeenAt = core.NowUTC()
	if err := h.db.UpdateNode(ctx, n); err == nil && wasOffline && h.emit != nil {
		h.emit.Emit(EventNodeOnline, "Node online: "+n.Name, n.Hostname+" recovered", map[string]any{"node_id": n.ID})
	}
	return true
}
