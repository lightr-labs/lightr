package shield

import (
	"sync"
	"time"
)

// Deadman reverts unconfirmed risky firewall policy changes automatically once the deadline expires.
type Deadman struct {
	mu            sync.Mutex
	pending       bool
	deadline      time.Time
	lastKnownGood Policy
	timer         *time.Timer
	onRevert      func(Policy)
}

func NewDeadman(initial Policy, onRevert func(Policy)) *Deadman {
	return &Deadman{lastKnownGood: initial, onRevert: onRevert}
}

// Arm records the previous known-good policy and starts the rollback timer.
func (d *Deadman) Arm(prev Policy, window time.Duration) time.Time {
	if window <= 0 {
		window = 60 * time.Second
	}
	d.mu.Lock()
	if d.timer != nil {
		d.timer.Stop()
	}
	d.lastKnownGood = prev
	d.pending = true
	d.deadline = time.Now().UTC().Add(window)
	dl := d.deadline
	d.timer = time.AfterFunc(window, func() {
		d.mu.Lock()
		if !d.pending {
			d.mu.Unlock()
			return
		}
		d.pending = false
		revert := d.lastKnownGood
		cb := d.onRevert
		d.mu.Unlock()
		if cb != nil {
			cb(revert)
		}
	})
	d.mu.Unlock()
	return dl
}

// Confirm locks in the active policy and disarms the rollback timer.
func (d *Deadman) Confirm(current Policy) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.pending {
		return false
	}
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.pending = false
	d.lastKnownGood = current
	return true
}

func (d *Deadman) Pending() (bool, time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pending, d.deadline
}

func (d *Deadman) Stop() {
	d.mu.Lock()
	if d.timer != nil {
		d.timer.Stop()
		d.timer = nil
	}
	d.pending = false
	d.mu.Unlock()
}
