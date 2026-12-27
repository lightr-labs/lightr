package notify

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
)

const (
	DeploySuccess    = "deploy.success"
	DeployFailed     = "deploy.failed"
	BackupSuccess    = "backup.success"
	BackupFailed     = "backup.failed"
	ContainerCrashed = "container.crashed"
	ContainerOOM     = "container.oom"
	DiskHigh         = "disk.high"
	SystemBoot       = "system.boot"
	CronFailed       = "cron.failed"
	AccountLocked    = "security.account_locked"
	BruteForce       = "security.bruteforce"
	LicenseUpdated   = "license.updated"
	LicenseAlert     = "license.alert"
)

type Event struct {
	Type    string         `json:"event"`
	Title   string         `json:"title"`
	Message string         `json:"message"`
	Meta    map[string]any `json:"meta,omitempty"`
	TS      string         `json:"ts"`
}

type Dispatcher struct {
	db              *core.DB
	cipher          *crypto.Cipher
	http            *http.Client
	customTransport bool
	queue           chan Event
	onEmit          func(Event)
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup
}

func (d *Dispatcher) SetEventHook(fn func(Event)) {
	d.onEmit = fn
}

func NewDispatcher(db *core.DB, cipher *crypto.Cipher) *Dispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	d := &Dispatcher{
		db:     db,
		cipher: cipher,
		http: &http.Client{
			Timeout:       10 * time.Second,
			Transport:     crypto.SafeTransport(false),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		queue:  make(chan Event, 256),
		ctx:    ctx,
		cancel: cancel,
	}
	for range 2 {
		d.wg.Add(1)
		go d.worker()
	}
	return d
}

func (d *Dispatcher) Close() {
	d.cancel()
	d.wg.Wait()
}

// SetTransport overrides the outbound HTTP transport (used by tests with loopback mocks).
func (d *Dispatcher) SetTransport(rt http.RoundTripper) {
	if rt != nil {
		d.http.Transport = rt
		d.customTransport = true
	}
}

func (d *Dispatcher) Emit(evtType, title, msg string, meta map[string]any) {
	evt := Event{Type: evtType, Title: title, Message: msg, Meta: meta, TS: core.NowUTC()}
	if d.onEmit != nil {
		d.onEmit(evt)
	}
	select {
	case d.queue <- evt:
	default:
		slog.Warn("notify queue full; dropping", "event", evtType)
	}
}

func (d *Dispatcher) worker() {
	defer d.wg.Done()
	for {
		select {
		case <-d.ctx.Done():
			return
		case evt := <-d.queue:
			list, err := d.db.ListProviders(d.ctx, "notify")
			if err != nil {
				continue
			}
			for _, p := range list {
				if !p.Enabled || !matchesEvent(p.EventsJSON, evt.Type) {
					continue
				}
				if err := d.sendRetry(d.ctx, p, evt); err != nil {
					slog.Warn("notify delivery failed", "provider", p.Name, "err", err)
				}
			}
		}
	}
}

func matchesEvent(raw, evt string) bool {
	var evts []string
	if json.Unmarshal([]byte(raw), &evts) != nil || len(evts) == 0 {
		return true
	}
	for _, e := range evts {
		if e == "*" || e == evt {
			return true
		}
	}
	return false
}

func (d *Dispatcher) sendRetry(ctx context.Context, p core.Provider, evt Event) error {
	var last error
	for i := range 3 {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(i*i) * 200 * time.Millisecond):
			}
		}
		if err := d.Send(ctx, p, evt); err != nil {
			last = err
			continue
		}
		return nil
	}
	return last
}
