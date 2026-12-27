package monitor

import (
	"fmt"
	"sync"
	"time"

	"engine/core"
)

const (
	EventServiceDown      = "service.down"
	EventServiceRecovered = "service.recovered"
	EventSSLExpiring      = "ssl.expiring"
	EventThresholdBreach  = "threshold.breach"
	EventThresholdRecover = "threshold.recovered"
)

// Emitter receives alert notifications (implemented by *notify.Dispatcher).
type Emitter interface {
	Emit(evtType, title, msg string, meta map[string]any)
}

// Alert represents a currently active/firing condition.
type Alert struct {
	Key       string  `json:"key"`
	Event     string  `json:"event"`
	Scope     string  `json:"scope"`
	Value     float64 `json:"value"`
	Threshold float64 `json:"threshold"`
	Message   string  `json:"message"`
	Since     string  `json:"since"`
}

// Transition records a fire or recovery state change.
type Transition struct {
	Key     string `json:"key"`
	Event   string `json:"event"`
	Scope   string `json:"scope"`
	State   string `json:"state"` // firing | recovered
	Message string `json:"message"`
	TS      string `json:"ts"`
}

type ruleState struct {
	streak   int
	firing   bool
	since    string
	lastSent time.Time
}

// Tracker implements sustained breach windows, hysteresis recovery, cooldown deduplication,
// consecutive-failure service health transitions, and SSL expiry milestone deduplication.
type Tracker struct {
	mu          sync.Mutex
	emit        Emitter
	hysteresis  float64
	rules       map[string]*ruleState
	active      map[string]Alert
	transitions []Transition
	sslSent     map[string]bool // key: domainID:milestone
}

func NewTracker(emit Emitter) *Tracker {
	return &Tracker{
		emit:       emit,
		hysteresis: 5.0,
		rules:      make(map[string]*ruleState),
		active:     make(map[string]Alert),
		sslSent:    make(map[string]bool),
	}
}

func (t *Tracker) record(tr Transition) {
	t.transitions = append(t.transitions, tr)
	if len(t.transitions) > 200 {
		t.transitions = t.transitions[len(t.transitions)-200:]
	}
}

// Observe evaluates a threshold sample with sustained breach window and hysteresis margin.
func (t *Tracker) Observe(key, scope, label string, value, warn float64, breachWindow, cooldownSec int, now time.Time) {
	if breachWindow <= 0 {
		breachWindow = 3
	}
	if cooldownSec <= 0 {
		cooldownSec = 1800
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.rules[key]
	if st == nil {
		st = &ruleState{}
		t.rules[key] = st
	}
	if value >= warn {
		st.streak++
		if !st.firing && st.streak >= breachWindow {
			st.firing = true
			st.since = now.UTC().Format("2006-01-02T15:04:05.000Z")
			st.lastSent = now
			msg := fmt.Sprintf("%s %.1f >= %.1f (%d consecutive samples)", label, value, warn, st.streak)
			t.active[key] = Alert{Key: key, Event: EventThresholdBreach, Scope: scope, Value: value, Threshold: warn, Message: msg, Since: st.since}
			t.record(Transition{Key: key, Event: EventThresholdBreach, Scope: scope, State: "firing", Message: msg, TS: st.since})
			if t.emit != nil {
				t.emit.Emit(EventThresholdBreach, label+" alert: "+scope, msg, map[string]any{"key": key, "value": value, "threshold": warn})
			}
		} else if st.firing && now.Sub(st.lastSent) >= time.Duration(cooldownSec)*time.Second {
			st.lastSent = now
			if a, ok := t.active[key]; ok {
				a.Value = value
				t.active[key] = a
			}
			if t.emit != nil {
				msg := fmt.Sprintf("%s still elevated: %.1f >= %.1f", label, value, warn)
				t.emit.Emit(EventThresholdBreach, label+" alert: "+scope, msg, map[string]any{"key": key, "value": value, "threshold": warn})
			}
		}
		return
	}
	st.streak = 0
	if st.firing && value <= warn-t.hysteresis {
		st.firing = false
		delete(t.active, key)
		ts := now.UTC().Format("2006-01-02T15:04:05.000Z")
		msg := fmt.Sprintf("%s recovered: %.1f <= %.1f", label, value, warn-t.hysteresis)
		t.record(Transition{Key: key, Event: EventThresholdRecover, Scope: scope, State: "recovered", Message: msg, TS: ts})
		if t.emit != nil {
			t.emit.Emit(EventThresholdRecover, label+" recovered: "+scope, msg, map[string]any{"key": key, "value": value, "threshold": warn})
		}
	}
}

// ObserveProbe tracks consecutive probe failures for service.down / service.recovered.
func (t *Tracker) ObserveProbe(serviceID, name string, healthy bool, downThreshold int, detail string, now time.Time) {
	if downThreshold <= 0 {
		downThreshold = 3
	}
	key := "probe:" + serviceID
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.rules[key]
	if st == nil {
		st = &ruleState{}
		t.rules[key] = st
	}
	ts := now.UTC().Format("2006-01-02T15:04:05.000Z")
	if !healthy {
		st.streak++
		if !st.firing && st.streak >= downThreshold {
			st.firing = true
			st.since = ts
			msg := fmt.Sprintf("Service %s failed %d consecutive probes: %s", name, st.streak, detail)
			t.active[key] = Alert{Key: key, Event: EventServiceDown, Scope: name, Value: float64(st.streak), Threshold: float64(downThreshold), Message: msg, Since: ts}
			t.record(Transition{Key: key, Event: EventServiceDown, Scope: name, State: "firing", Message: msg, TS: ts})
			if t.emit != nil {
				t.emit.Emit(EventServiceDown, "Service down: "+name, msg, map[string]any{"service_id": serviceID})
			}
		}
		return
	}
	st.streak = 0
	if st.firing {
		st.firing = false
		delete(t.active, key)
		msg := fmt.Sprintf("Service %s is healthy again", name)
		t.record(Transition{Key: key, Event: EventServiceRecovered, Scope: name, State: "recovered", Message: msg, TS: ts})
		if t.emit != nil {
			t.emit.Emit(EventServiceRecovered, "Service recovered: "+name, msg, map[string]any{"service_id": serviceID})
		}
	}
}

// ObserveSSL emits deduplicated ssl.expiring alerts at 14, 7, and 3 days remaining.
func (t *Tracker) ObserveSSL(domainID, hostname string, daysLeft int, now time.Time) int {
	milestone := 0
	switch {
	case daysLeft <= 3:
		milestone = 3
	case daysLeft <= 7:
		milestone = 7
	case daysLeft <= 14:
		milestone = 14
	default:
		return 0
	}
	mk := fmt.Sprintf("%s:%d", domainID, milestone)
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.sslSent[mk] {
		return 0
	}
	t.sslSent[mk] = true
	ts := now.UTC().Format("2006-01-02T15:04:05.000Z")
	msg := fmt.Sprintf("TLS certificate for %s expires in %d days (milestone %dd)", hostname, daysLeft, milestone)
	ak := "ssl:" + domainID
	t.active[ak] = Alert{Key: ak, Event: EventSSLExpiring, Scope: hostname, Value: float64(daysLeft), Threshold: float64(milestone), Message: msg, Since: ts}
	t.record(Transition{Key: ak, Event: EventSSLExpiring, Scope: hostname, State: "firing", Message: msg, TS: ts})
	if t.emit != nil {
		t.emit.Emit(EventSSLExpiring, "SSL expiring: "+hostname, msg, map[string]any{"domain_id": domainID, "days_left": daysLeft, "milestone": milestone})
	}
	return milestone
}

func (t *Tracker) Active() []Alert {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Alert, 0, len(t.active))
	for _, a := range t.active {
		out = append(out, a)
	}
	return out
}

func (t *Tracker) Transitions() []Transition {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Transition, len(t.transitions))
	copy(out, t.transitions)
	return out
}

// ClearExpiredSSL resets SSL alert entries if a cert is renewed past 14 days.
func (t *Tracker) ClearExpiredSSL(domainID string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, m := range []int{3, 7, 14} {
		delete(t.sslSent, fmt.Sprintf("%s:%d", domainID, m))
	}
	delete(t.active, "ssl:"+domainID)
}

func FormatTime(ts time.Time) string {
	return ts.UTC().Format("2006-01-02T15:04:05.000Z")
}

// Ensure core import is used cleanly.
var _ = core.NowUTC
