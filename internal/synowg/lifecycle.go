package synowg

import (
	"errors"
	"fmt"
	"time"
)

func (m *manager) later(name string, err error) {
	r := m.wanted[name]
	r.delay = min(5*time.Minute, max(5*time.Second, 2*r.delay))
	r.next = time.Now().Add(r.delay)
	m.wanted[name] = r
	m.failures[name] = err.Error()
	m.store.event(name, "retry", false)
}

func (m *manager) stopAll() error {
	clear(m.wanted)
	clear(m.reach)
	clear(m.previews)
	list, err := names(m.store.run, ".json")
	if err != nil {
		return err
	}
	var failures []error
	for _, name := range list {
		if err := m.stop(name); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", name, err))
		}
	}
	return errors.Join(failures...)
}

func (m *manager) boot() error {
	list, err := names(m.store.dir, ".sealed")
	if err != nil {
		return err
	}
	journals, err := names(m.store.run, ".json")
	if err != nil {
		return err
	}
	for _, name := range journals {
		j, err := m.readJournal(name)
		if err != nil {
			m.failures[name] = err.Error()
			continue
		}
		if j == nil {
			continue
		}
		if !j.Complete || j.TrialUntil != 0 {
			if err = m.drop(name, j); err != nil {
				m.failures[name] = err.Error()
				continue
			}
		} else if j.Recover {
			m.wanted[name] = retry{}
		}
	}
	for _, name := range list {
		p, err := m.store.load(name)
		if err != nil {
			m.failures[name] = err.Error()
			continue
		}
		if p.Enabled && p.Verified {
			m.wanted[name] = retry{}
		}
	}
	m.booted = true
	return nil
}

func (m *manager) recoverLink(name string) error {
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	l, err := m.verifyLink(name, j)
	if err != nil {
		return err
	}
	if j != nil && j.Complete && l.up {
		// WireGuard owns reconnects and idle peers. Packet inactivity is not a link failure.
		return nil
	}
	if j != nil && j.TrialUntil != 0 {
		return m.cancel(name, j)
	}
	p, err := m.store.load(name)
	if err != nil {
		return err
	}
	if err = m.drop(name, j); err != nil {
		return err
	}
	if !p.Verified {
		delete(m.wanted, name)
		return nil
	}
	if err = m.restoreLink(name, p); err != nil {
		return err
	}
	delete(m.failures, name)
	m.store.event(name, "recover", true)
	return nil
}

func (m *manager) expire(now time.Time) {
	list, err := names(m.store.run, ".json")
	if err != nil {
		m.lastError = err.Error()
		return
	}
	for _, name := range list {
		j, err := m.readJournal(name)
		if err != nil {
			m.failures[name] = err.Error()
			continue
		}
		if j != nil && j.TrialUntil != 0 && now.Unix() >= j.TrialUntil {
			err = m.cancel(name, j)
			m.store.event(name, "timeout", err == nil)
			m.failures[name] = "confirmation timed out, changes cancelled"
			if err != nil {
				m.failures[name] = err.Error()
			}
		}
	}
}

// The trusted DSM unit gates all automatic work. The package account can request a stop only.
func (m *manager) tick(active bool, now time.Time) {
	if !active {
		if m.active || !m.booted {
			if err := m.stopAll(); err != nil {
				m.lastError = err.Error()
				m.booted = false
				return
			}
		}
		m.active = false
		m.booted = true
		return
	}
	if !m.active {
		m.booted = false
	}
	m.active = true
	id, err := m.platform()
	if err != nil || (m.system != "" && id != m.system) {
		m.ready = false
		if stopErr := m.stopAll(); stopErr != nil {
			m.lastError = stopErr.Error()
			return
		}
		m.booted = false
		m.system = ""
		if err != nil {
			m.lastError = err.Error()
			return
		}
	}
	if !m.booted {
		if err = m.boot(); err != nil {
			m.lastError = err.Error()
			return
		}
	}
	m.expire(now)
	for name, r := range m.wanted {
		if now.Before(r.next) {
			continue
		}
		if !m.ready || !modulePresent("wireguard") {
			if err = m.checked(); err != nil {
				m.later(name, err)
				continue
			}
		}
		if err = m.recoverLink(name); err != nil {
			m.later(name, err)
		} else if _, ok := m.wanted[name]; ok {
			m.wanted[name] = retry{}
		}
	}
}
