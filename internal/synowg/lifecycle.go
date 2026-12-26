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
	clear(m.watches)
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
		if !j.Complete {
			if err = m.drop(name, j); err != nil {
				m.failures[name] = err.Error()
				continue
			}
		} else if j.LegacyDraft {
			// An in-place 0005 worker upgrade may find a running edited link.
			// Keep the configuration which is actually on that link.
			p, loadErr := m.store.load(name)
			if loadErr != nil {
				m.failures[name] = loadErr.Error()
				continue
			}
			if err = m.applyDraft(name, p); err != nil {
				m.failures[name] = err.Error()
				continue
			}
			j.LegacyDraft = false
			if err = m.writeJournal(name, j); err != nil {
				m.failures[name] = err.Error()
				continue
			}
		}
		if j.Recover {
			m.wanted[name] = retry{}
		}
	}
	for _, name := range list {
		p, err := m.store.load(name)
		if err != nil {
			m.failures[name] = err.Error()
			continue
		}
		m.setWatch(name, p.WatchdogMinutes)
		if p.Enabled {
			m.wanted[name] = retry{}
		}
	}
	m.booted = true
	return nil
}

func (m *manager) recoverLink(name string, audit bool) error {
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	l, err := m.verifyLink(name, j)
	if err != nil {
		if j != nil && l.index != 0 && l.index != j.Index {
			return errors.Join(err, m.drop(name, j))
		}
		return err
	}
	running := j != nil && j.Complete && l.up
	if running && !audit {
		return nil
	}
	p, err := m.store.load(name)
	if err != nil {
		return err
	}
	c, err := p.Current.config(name)
	if err != nil {
		return err
	}
	if running {
		// Handshake age never warrants rebuilding a link.
		if err = m.verifyNetwork(name, j, c); !errors.Is(err, errMissingState) {
			return err
		}
		m.store.event(name, "network-state", false)
	}
	if err = m.drop(name, j); err != nil {
		return err
	}
	if err = m.startLink(name, c, p.WatchdogMinutes); err != nil {
		return err
	}
	delete(m.failures, name)
	m.store.event(name, "recover", true)
	return nil
}

// The trusted DSM unit gates all automatic work.
func (m *manager) tick(active bool, now time.Time) {
	if !active {
		needStop := m.active || !m.booted
		m.active = false
		if needStop {
			if err := m.stopAll(); err != nil {
				m.lastError = err.Error()
				m.booted = false
				return
			}
		}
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
		// An administrator may just have authorized the helper. Report actual
		// readiness without loading an unused module on every subsequent boot.
		if !m.ready && modulePresent("wireguard") && len(m.wanted) == 0 {
			_ = m.checked()
		}
	}
	started := time.Now()
	for name, r := range m.wanted {
		// Yield to the administrator between slow DNS lookups.
		if time.Since(started) > 2*time.Second {
			break
		}
		if now.Before(r.next) {
			continue
		}
		if !m.ready || !m.moduleMatches() {
			if err = m.checked(); err != nil {
				for n, pending := range m.wanted {
					if !now.Before(pending.next) {
						m.later(n, err)
					}
				}
				return
			}
		}
		audit := !now.Before(r.audit)
		if err = m.recoverLink(name, audit); err != nil {
			m.later(name, err)
		} else if _, ok := m.wanted[name]; ok {
			if audit {
				r.audit = now.Add(30 * time.Second)
			}
			m.wanted[name] = retry{audit: r.audit}
		}
	}
	if m.ready {
		m.checkWatches(now)
	}
}
