package synowg

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

const handshakeWindow = 180

var (
	errNoHandshake    = errors.New("peer has never completed a handshake")
	errStaleHandshake = errors.New("latest handshake is stale")
)

type PeerState struct {
	PublicKey string `json:"publicKey"`
	Handshake int64  `json:"handshake"`
	State     string `json:"state"`
	RX        uint64 `json:"rx"`
	TX        uint64 `json:"tx"`
}

type reachability struct {
	Target string `json:"target,omitempty"`
	At     int64  `json:"at"`
	Result string `json:"result"`
	alias  string
}

func (r reachability) fresh() bool {
	age := time.Now().Unix() - r.At
	return r.Result == "reachable" && age >= 0 && age <= 120
}

type Status struct {
	Name            string       `json:"name"`
	Revision        string       `json:"revision,omitempty"`
	Type            string       `json:"type"`
	Up              bool         `json:"up"`
	ListenPort      int          `json:"listenPort,omitempty"`
	Enabled         bool         `json:"enabled"`
	Verified        bool         `json:"verified"`
	Draft           bool         `json:"draft"`
	WatchdogMinutes uint16       `json:"watchdogMinutes"`
	PortChangedAt   int64        `json:"portChangedAt,omitempty"`
	Retry           int64        `json:"retry,omitempty"`
	PublicKey       string       `json:"publicKey,omitempty"`
	Config          *Config      `json:"config,omitempty"`
	Live            *Config      `json:"live,omitempty"`
	Server          string       `json:"server,omitempty"`
	Peers           []PeerState  `json:"peers,omitempty"`
	Service         reachability `json:"service"`
	Error           string       `json:"error,omitempty"`
	Backups         []string     `json:"backups,omitempty"`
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
func (m *manager) latestHandshakes(name string) (map[string]int64, error) {
	times, err := m.cmd("wg", "show", name, "latest-handshakes")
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
	return stamps, nil
}

func hasHandshake(peers []PeerState) bool {
	return slices.ContainsFunc(peers, func(p PeerState) bool { return p.State == "recent" })
}

func (m *manager) peerStats(name string) ([]PeerState, error) {
	stamps, err := m.latestHandshakes(name)
	if err != nil {
		return nil, err
	}
	transfers, err := m.cmd("wg", "show", name, "transfer")
	if err != nil {
		return nil, err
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
	s.Revision = p.Revision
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
	s.WatchdogMinutes = p.WatchdogMinutes
	for _, b := range p.Backups {
		s.Backups = append(s.Backups, b.ID)
	}
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	if j != nil {
		s.PortChangedAt = j.PortChangedAt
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
	if s.Up {
		// Read the actual kernel port, including the one chosen when ListenPort
		// is omitted. Never copy a transient port into the stored profile.
		port, err := m.cmd("wg", "show", name, "listen-port")
		if err != nil {
			return err
		}
		if s.ListenPort, err = number(port, 1, 65535); err != nil {
			return errors.New("invalid kernel listen port")
		}
	}
	if s.Up && p.Draft != nil {
		s.Live, err = p.Current.config(name)
		if err != nil {
			return err
		}
	}
	s.Peers, err = m.peerStats(name)
	if err != nil {
		return err
	}
	s.Verified = s.Verified || s.Up && hasHandshake(s.Peers)
	if r := m.reach[name]; s.Up && r.alias == j.Alias {
		s.Service = r
	}
	if s.Service.Result == "reachable" && !s.Service.fresh() {
		s.Service.Result = "expired"
	}
	return nil
}

func (m *manager) status(history bool) (Reply, error) {
	list, err := names(m.store.dir, ".sealed")
	if err != nil {
		return Reply{}, err
	}
	var rep Reply
	for _, name := range list {
		s := Status{Name: name}
		if history {
			s.Error = m.failures[name]
			if w := m.watches[name]; w != nil && s.Error == "" {
				s.Error = w.failure
			}
		}
		if err = m.inspect(name, &s); err != nil {
			s.Error = err.Error()
		}
		rep.Interfaces = append(rep.Interfaces, s)
	}
	return rep, nil
}

// Doctor reports the current checks independently of historical failures. Reading
// candidate routes here must not renew or replace a user's preview token.
func (m *manager) doctor() (Reply, error) {
	preflight := m.checked()
	result, err := m.status(false)
	failures := []error{preflight, err}
	var report strings.Builder
	fmt.Fprintf(&report, "wireguard.ko %s\nvermagic %s\nsrcversion %s\nnet.ipv4.ip_forward = %s",
		moduleVersion, vermagic, m.sourceVersion, readValue("/proc/sys/net/ipv4/ip_forward"))
	for _, s := range result.Interfaces {
		if s.Error != "" {
			failures = append(failures, fmt.Errorf("%s: %s", s.Name, s.Error))
			continue
		}
		j, err := m.readJournal(s.Name)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		owned := ""
		if j != nil {
			owned = s.Name
		}
		routes, err := m.routes(s.Config, owned)
		fmt.Fprintf(&report, "\n\n%s\n%s", s.Name, strings.Join(routes, "\n"))
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", s.Name, err))
		}
		if s.Up && j != nil {
			live := s.Config
			if s.Live != nil {
				live = s.Live
			}
			if err = m.verifyNetwork(s.Name, j, live); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", s.Name, err))
			}
		}
	}
	result.Text = report.String()
	return result, errors.Join(failures...)
}

func (m *manager) testService(name string, p *profile, target string) error {
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	l, err := m.verifyLink(name, j)
	if err != nil || !l.up || j == nil || !j.Complete {
		return errors.New("no active owned kernel link")
	}
	current := p.Current
	if target != "" {
		current.Target = target
	}
	if current.Target == "" {
		return errors.New("choose a tunnel address for this test")
	}
	c, err := current.config(name)
	if err != nil {
		return err
	}
	probeErr := m.serviceProbe(name, c)
	observation := reachability{Target: c.Target, At: time.Now().Unix(), Result: "unknown", alias: j.Alias}
	defer func() { m.reach[name] = observation }()
	if err := m.verifyHandshake(name, c); err != nil {
		switch err {
		case errNoHandshake:
			observation.Result = "never"
		case errStaleHandshake:
			observation.Result = "stale"
		}
		return err
	}
	if probeErr != nil {
		observation.Result = "unreachable"
		return errors.New("recent handshake but the selected service is unreachable")
	}
	observation.Result = "reachable"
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
			return errNoHandshake
		case "stale":
			return errStaleHandshake
		}
		return nil
	}
	return errors.New("configured peer missing from kernel")
}
