package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
)

// BusHeartbeatInterval controls keepalive cadence on the workspace event bus stream.
var BusHeartbeatInterval = 15 * time.Second

// BusBufferSize caps buffered events per connected subscriber so slow consumers never block publishers.
var BusBufferSize = 64

// BusEvent is a typed real-time workspace state update isolated strictly by organization.
type BusEvent struct {
	ID         string         `json:"id"`
	OrgID      string         `json:"org_id"`
	Type       string         `json:"type"` // service.state | job.started | job.finished | container.event | domain.dns | domain.ssl | monitor.alert | backup.finished | schedule.finished | node.status
	Resource   string         `json:"resource,omitempty"`
	ResourceID string         `json:"resource_id,omitempty"`
	Status     string         `json:"status,omitempty"`
	Message    string         `json:"message,omitempty"`
	Meta       map[string]any `json:"meta,omitempty"`
	TS         string         `json:"ts"`
}

// EventBus is a lock-safe, bounded, organization-isolated in-memory publish-subscribe hub.
type EventBus struct {
	mu   sync.RWMutex
	subs map[string]map[chan BusEvent]struct{}
}

func NewEventBus() *EventBus {
	return &EventBus{subs: make(map[string]map[chan BusEvent]struct{})}
}

// Subscribe attaches a bounded channel to orgID and returns an idempotent unsubscribe function.
func (b *EventBus) Subscribe(orgID string) (<-chan BusEvent, func()) {
	ch := make(chan BusEvent, BusBufferSize)
	b.mu.Lock()
	set := b.subs[orgID]
	if set == nil {
		set = make(map[chan BusEvent]struct{})
		b.subs[orgID] = set
	}
	set[ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			if s := b.subs[orgID]; s != nil {
				delete(s, ch)
				if len(s) == 0 {
					delete(b.subs, orgID)
				}
			}
			b.mu.Unlock()
		})
	}
	return ch, unsub
}

// SubscriberCount returns the number of active subscribers for orgID (or total when orgID is empty).
func (b *EventBus) SubscriberCount(orgID string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	if orgID != "" {
		return len(b.subs[orgID])
	}
	total := 0
	for _, s := range b.subs {
		total += len(s)
	}
	return total
}

// Publish broadcasts evt strictly to subscribers of evt.OrgID without ever blocking on slow consumers.
func (b *EventBus) Publish(evt BusEvent) {
	if b == nil || evt.OrgID == "" {
		return
	}
	if evt.ID == "" {
		if id, err := crypto.NewID(); err == nil {
			evt.ID = id
		}
	}
	if evt.TS == "" {
		evt.TS = core.NowUTC()
	}
	if evt.Message != "" {
		evt.Message = crypto.NewRedactor().Scrub(evt.Message)
	}

	b.mu.RLock()
	set := b.subs[evt.OrgID]
	if len(set) == 0 {
		b.mu.RUnlock()
		return
	}
	targets := make([]chan BusEvent, 0, len(set))
	for ch := range set {
		targets = append(targets, ch)
	}
	b.mu.RUnlock()

	for _, ch := range targets {
		select {
		case ch <- evt:
		default:
			// Drop cleanly for slow consumers instead of blocking publishers.
		}
	}
}

// PublishAll broadcasts a platform-level event (e.g. node status change) to every org with active listeners.
func (b *EventBus) PublishAll(evt BusEvent) {
	if b == nil {
		return
	}
	b.mu.RLock()
	orgIDs := make([]string, 0, len(b.subs))
	for oid := range b.subs {
		orgIDs = append(orgIDs, oid)
	}
	b.mu.RUnlock()
	for _, oid := range orgIDs {
		cp := evt
		cp.OrgID = oid
		b.Publish(cp)
	}
}

func (s *Server) orgIDForService(ctx context.Context, serviceID string) string {
	if serviceID == "" || s.d.DB == nil {
		return ""
	}
	sv, err := s.d.DB.GetService(ctx, serviceID)
	if err != nil {
		return ""
	}
	proj, err := s.d.DB.GetProject(ctx, sv.ProjectID)
	if err != nil {
		return ""
	}
	return proj.OrgID
}

// streamEvents exposes GET /v1/events/stream — a persistent organization-scoped NDJSON push stream.
func (s *Server) streamEvents(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := strings.TrimSpace(r.URL.Query().Get("org_id"))
	if orgID == "" {
		orgID = p.orgID
	}
	if orgID == "" && p.userID != "" {
		if orgs, err := s.d.DB.ListUserOrgs(r.Context(), p.userID); err == nil && len(orgs) > 0 {
			orgID = orgs[0].ID
		}
	}
	if orgID == "" {
		writeErr(w, http.StatusBadRequest, "org_id is required")
		return
	}
	if !s.hasOrgAccess(r.Context(), p, orgID, "viewer") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	if s.bus == nil {
		writeErr(w, http.StatusServiceUnavailable, "event bus unavailable")
		return
	}

	ch, unsub := s.bus.Subscribe(orgID)
	defer unsub()

	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	ctrl := http.NewResponseController(w)
	writeObj := func(v any) error {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := w.Write(append(b, '\n')); err != nil {
			return err
		}
		_ = ctrl.Flush()
		return nil
	}

	if err := writeObj(map[string]any{"event": "connected", "org_id": orgID, "ts": core.NowUTC()}); err != nil {
		return
	}
	hb := time.NewTicker(BusHeartbeatInterval)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-hb.C:
			if err := writeObj(map[string]string{"event": "heartbeat", "ts": core.NowUTC()}); err != nil {
				return
			}
		case evt := <-ch:
			if err := writeObj(evt); err != nil {
				return
			}
		}
	}
}
