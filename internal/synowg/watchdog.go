package synowg

import (
	"errors"
	"time"
)

// The server serializes ticks, CLI and GUI requests. The link's root-owned
// journal keeps the initial grace period and cooldown across worker restarts.
type portWatch struct {
	minutes uint16
	next    time.Time
	failure string
}

func (m *manager) setWatch(name string, minutes uint16) {
	if minutes == 0 {
		delete(m.watches, name)
		return
	}
	m.watches[name] = &portWatch{minutes: minutes}
}

func (m *manager) configureWatch(name string, p *profile, minutes *uint16) error {
	if minutes == nil {
		return errors.New("specify watchdog minutes or 0 to disable")
	}
	if p.WatchdogMinutes == *minutes {
		return nil
	}
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	if j != nil && p.WatchdogMinutes == 0 && j.WatchSince != 0 {
		if _, err = m.verifyLink(name, j); err != nil {
			return err
		}
		j.WatchSince = 0
		if err = m.writeJournal(name, j); err != nil {
			return err
		}
	}
	p.WatchdogMinutes = *minutes
	if err = m.store.save(name, p); err != nil {
		return err
	}
	m.setWatch(name, *minutes)
	return nil
}

func portDue(stamps map[string]int64, since, now, limit int64) bool {
	for _, stamp := range stamps {
		if stamp == 0 {
			stamp = since
		}
		if now-stamp >= limit {
			return true
		}
	}
	return false
}

func (m *manager) checkPort(name string, w *portWatch, now time.Time) error {
	j, err := m.readJournal(name)
	if err != nil || j == nil || !j.Complete {
		return err
	}
	at, limit := now.Unix(), int64(w.minutes)*60
	if j.PortChangedAt > 0 && at >= j.PortChangedAt && at-j.PortChangedAt < limit {
		return nil
	}
	l, err := m.verifyLink(name, j)
	if err != nil || !l.up {
		return err
	}
	stamps, err := m.latestHandshakes(name)
	if err != nil || len(stamps) == 0 {
		return err
	}
	if j.WatchSince == 0 || j.WatchSince > at || j.PortChangedAt > at {
		j.WatchSince = at
		if j.PortChangedAt > at {
			j.PortChangedAt = 0
		}
		if err = m.writeJournal(name, j); err != nil {
			return err
		}
	}
	if !portDue(stamps, j.WatchSince, at, limit) {
		return nil
	}
	// Recheck ownership after reading the peer list. One stale peer is
	// sufficient, but the port and cooldown belong to the entire interface.
	l, err = m.verifyLink(name, j)
	if err != nil || !l.up {
		return err
	}
	if _, err = m.cmd("wg", "set", name, "listen-port", "0"); err != nil {
		return err
	}
	w.next = now.Add(time.Duration(w.minutes) * time.Minute)
	j.PortChangedAt = at
	delete(m.reach, name)
	m.store.event(name, "watchdog-port", true)
	return m.writeJournal(name, j)
}

func (m *manager) checkWatches(now time.Time) {
	started := time.Now()
	for name, w := range m.watches {
		if time.Since(started) > 2*time.Second {
			break
		}
		if now.Before(w.next) {
			continue
		}
		if err := m.checkPort(name, w, now); err != nil {
			if w.failure == "" {
				m.store.event(name, "watchdog-port", false)
			}
			w.failure = "watchdog: " + err.Error()
			if !w.next.After(now) {
				w.next = now.Add(30 * time.Second)
			}
		} else {
			w.failure = ""
		}
	}
}
