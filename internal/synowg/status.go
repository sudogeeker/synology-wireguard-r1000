package synowg

import (
	"errors"
	"strconv"
	"strings"
	"time"
)

const handshakeWindow = 180

type PeerState struct {
	PublicKey string `json:"publicKey"`
	Handshake int64  `json:"handshake"`
	State     string `json:"state"`
	RX        uint64 `json:"rx"`
	TX        uint64 `json:"tx"`
}

type reachability struct {
	At     int64  `json:"at"`
	Result string `json:"result"`
	alias  string
}

func (r reachability) fresh() bool {
	age := time.Now().Unix() - r.At
	return r.Result == "reachable" && age >= 0 && age <= 120
}

type Status struct {
	Name        string       `json:"name"`
	Type        string       `json:"type"`
	Up          bool         `json:"up"`
	Enabled     bool         `json:"enabled"`
	Verified    bool         `json:"verified"`
	Draft       bool         `json:"draft"`
	Pending     int64        `json:"pending"`
	Retry       int64        `json:"retry,omitempty"`
	PublicKey   string       `json:"publicKey,omitempty"`
	Config      *Config      `json:"config,omitempty"`
	Live        *Config      `json:"live,omitempty"`
	Server      string       `json:"server,omitempty"`
	Peers       []PeerState  `json:"peers,omitempty"`
	Service     reachability `json:"service"`
	Error       string       `json:"error,omitempty"`
	Backups     []string     `json:"backups,omitempty"`
	CanRollback bool         `json:"canRollback"`
}

func handshakeState(stamp, now int64) string {
	if stamp == 0 {
		return "never"
	}
	if stamp > now || now-stamp > handshakeWindow {
		return "stale"
	}
	return "recent"
}

// Query only public selectors. Neither "showconf" nor "dump" may enter the status path.
func (m *manager) peerStats(name string) ([]PeerState, error) {
	times, err := m.cmd("wg", "show", name, "latest-handshakes")
	if err != nil {
		return nil, err
	}
	transfers, err := m.cmd("wg", "show", name, "transfer")
	if err != nil {
		return nil, err
	}
	stamps := map[string]int64{}
	for _, line := range strings.Split(times, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 2 || !validKey(f[0]) {
			return nil, errors.New("invalid handshake data")
		}
		stamp, err := strconv.ParseInt(f[1], 10, 64)
		if err != nil || stamp < 0 {
			return nil, errors.New("invalid handshake time")
		}
		stamps[f[0]] = stamp
	}
	var states []PeerState
	for _, line := range strings.Split(transfers, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		stamp, ok := stamps[f[0]]
		if len(f) != 3 || !ok {
			return nil, errors.New("peer state changed while reading counters")
		}
		rx, e1 := strconv.ParseUint(f[1], 10, 64)
		tx, e2 := strconv.ParseUint(f[2], 10, 64)
		if e1 != nil || e2 != nil {
			return nil, errors.New("invalid counters")
		}
		states = append(states, PeerState{PublicKey: f[0], Handshake: stamp, State: handshakeState(stamp, time.Now().Unix()), RX: rx, TX: tx})
	}
	return states, nil
}

func (m *manager) inspect(name string, s *Status) error {
	p, err := m.store.load(name)
	if err != nil {
		return err
	}
	c, err := p.candidate().config(name)
	if err != nil {
		return err
	}
	s.Config = c
	s.PublicKey, err = m.public(c.PrivateKey)
	if err != nil {
		return err
	}
	s.Server = c.ServerPeer(s.PublicKey)
	s.Enabled = p.Enabled
	s.Verified = p.Verified
	s.Draft = p.Draft != nil
	s.CanRollback = p.Previous != nil || s.Draft
	for _, b := range p.Backups {
		s.Backups = append(s.Backups, b.ID)
	}
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	if j != nil {
		s.Pending = j.TrialUntil
	}
	if state := m.wanted[name]; !state.next.IsZero() {
		s.Retry = state.next.Unix()
	}
	l, err := m.verifyLink(name, j)
	s.Type = l.kind
	if err != nil {
		return err
	}
	if l.index == 0 {
		return nil
	}
	s.Up = l.up && j.Complete
	if s.Up && p.Draft != nil && !j.Draft {
		s.Live, err = p.Current.config(name)
		if err != nil {
			return err
		}
	}
	s.Peers, err = m.peerStats(name)
	if err != nil {
		return err
	}
	if r := m.reach[name]; r.alias == j.Alias {
		s.Service = r
	}
	if s.Service.Result == "reachable" && !s.Service.fresh() {
		s.Service.Result = "expired"
	}
	return nil
}

func (m *manager) status() (Reply, error) {
	list, err := names(m.store.dir, ".sealed")
	if err != nil {
		return Reply{}, err
	}
	var rep Reply
	for _, name := range list {
		s := Status{Name: name, Error: m.failures[name]}
		if err = m.inspect(name, &s); err != nil {
			s.Error = err.Error()
		}
		rep.Interfaces = append(rep.Interfaces, s)
	}
	return rep, nil
}

func (m *manager) testService(name string, p *profile) error {
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	l, err := m.verifyLink(name, j)
	if err != nil || !l.up || j == nil || !j.Complete {
		return errors.New("no active owned kernel link")
	}
	current := p.Current
	if j.Draft {
		current = p.candidate()
	}
	c, err := current.config(name)
	if err != nil {
		return err
	}
	probeErr := m.serviceProbe(name, c)
	m.reach[name] = reachability{At: time.Now().Unix(), Result: "unreachable", alias: j.Alias}
	if err := m.verifyHandshake(name, c); err != nil {
		return err
	}
	if probeErr != nil {
		return errors.New("recent handshake but the selected service is unreachable")
	}
	m.reach[name] = reachability{At: time.Now().Unix(), Result: "reachable", alias: j.Alias}
	return nil
}

func (m *manager) verifyHandshake(name string, c *Config) error {
	_, _, key, err := c.probeTarget()
	if err != nil {
		return err
	}
	peers, err := m.peerStats(name)
	if err != nil {
		return err
	}
	for _, peer := range peers {
		if peer.PublicKey != key {
			continue
		}
		switch peer.State {
		case "never":
			return errors.New("peer has never completed a handshake")
		case "stale":
			return errors.New("latest handshake is stale")
		}
		return nil
	}
	return errors.New("configured peer missing from kernel")
}
