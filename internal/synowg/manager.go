package synowg

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

type Request struct {
	Action   string   `json:"action"`
	Name     string   `json:"name,omitempty"`
	Revision string   `json:"revision,omitempty"`
	Config   string   `json:"config,omitempty"`
	Target   string   `json:"target,omitempty"`
	Minutes  *uint16  `json:"minutes,omitempty"`
	Gateway  *Gateway `json:"gateway,omitempty"`
	Peer     string   `json:"peer,omitempty"`
	ID       string   `json:"id,omitempty"`
	Token    string   `json:"token,omitempty"`
	Confirm  string   `json:"confirm,omitempty"`
	Update   []byte   `json:"update,omitempty"`
}

type Reply struct {
	OK            bool     `json:"ok"`
	Error         string   `json:"error,omitempty"`
	Code          string   `json:"code,omitempty"`
	Version       string   `json:"version,omitempty"`
	Installed     bool     `json:"installed"`
	Active        bool     `json:"active"`
	Module        bool     `json:"moduleReady"`
	Now           int64    `json:"now,omitempty"`
	System        string   `json:"system,omitempty"`
	LastError     string   `json:"lastError,omitempty"`
	Interfaces    []Status `json:"interfaces,omitempty"`
	Routes        []string `json:"routes,omitempty"`
	Token         string   `json:"token,omitempty"`
	Text          string   `json:"text,omitempty"`
	ID            string   `json:"id,omitempty"`
	FailedRelease string   `json:"failedRelease,omitempty"`
}

type preview struct {
	token string
	until time.Time
}

type retry struct {
	delay time.Duration
	next  time.Time
	audit time.Time
}

type manager struct {
	store             *store
	run               command
	bin               string
	expectedModule    []byte
	sourceVersion     string
	platform          func() (string, error)
	module            func() (bool, error)
	firewall          func(ipv6 bool, gateway *Gateway) error
	ready, active     bool
	system, lastError string
	previews          map[string]preview
	reach             map[string]reachability
	failures          map[string]string
	wanted            map[string]retry
	watches           map[string]*portWatch
	booted            bool
}

func newManager(s *store, bin string, ko []byte) *manager {
	m := &manager{
		store: s, bin: bin, expectedModule: ko, run: commands(bin),
		previews: make(map[string]preview), reach: make(map[string]reachability),
		failures: make(map[string]string), wanted: make(map[string]retry),
		watches: make(map[string]*portWatch),
	}
	m.platform = PlatformIdentity
	m.module = m.loadModule
	m.firewall = m.dsmFirewall
	return m
}

func (m *manager) checked() error {
	err := m.preflight()
	if err != nil {
		m.lastError = err.Error()
	} else {
		m.lastError = ""
	}
	return err
}

func (m *manager) saveConfig(name string, p *profile, c *Config, running bool) error {
	if err := c.Validate(name); err != nil {
		return err
	}
	pub, err := m.public(c.PrivateKey)
	if err != nil {
		return err
	}
	for _, peer := range c.Peers {
		if peer.PublicKey == pub {
			return errors.New("the NAS public key cannot be its own peer")
		}
	}
	next := settings(c)
	if p == nil {
		list, err := names(m.store.dir, ".sealed")
		if err != nil {
			return err
		}
		if len(list) >= maxInterfaces {
			return errors.New("interface limit reached")
		}
		l, err := m.link(name)
		if err != nil || l.index != 0 {
			return errors.New("existing interface name is in use")
		}
		p = &profile{Current: next}
	} else if !running && !p.Enabled {
		p.Current = next
		p.Draft = nil
	} else if reflect.DeepEqual(next, p.Current) {
		p.Draft = nil
	} else {
		p.Draft = &next
	}
	delete(m.previews, name)
	return m.store.save(name, p)
}

func (m *manager) edit(req Request, p *profile) error {
	name := req.Name
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	var c *Config
	if p != nil {
		c, err = p.candidate().config(name)
		if err != nil {
			return err
		}
	}
	switch req.Action {
	case "new", "import", "edit":
		if req.Action == "new" && p != nil {
			return errors.New("profile already exists")
		}
		if req.Action == "edit" && p == nil {
			return errors.New("profile does not exist")
		}
		next, err := Parse(req.Config)
		if err != nil {
			return err
		}
		switch req.Action {
		case "new":
			if next.PrivateKey != "" {
				return errors.New("use import to supply an existing private key")
			}
			next.PrivateKey, err = m.cmd("wg", "genkey")
			if err != nil {
				return err
			}
		case "edit":
			if next.PrivateKey == "" {
				next.PrivateKey = c.PrivateKey
			}
			for i, peer := range next.Peers {
				if peer.PresharedKey != "" {
					continue
				}
				for _, old := range c.Peers {
					if peer.PublicKey == old.PublicKey {
						next.Peers[i].PresharedKey = old.PresharedKey
					}
				}
			}
		case "import":
			if next.PrivateKey == "" {
				return errors.New("import requires a private key")
			}
		}
		next.Gateway = req.Gateway
		next.Target = req.Target
		if req.Action == "edit" && next.Target == "" {
			next.Target = c.Target
		}
		c = next
	case "peer-set":
		if len(req.Config) > maxConfig || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(req.Config)), "[peer]") {
			return errors.New("expected a single Peer section")
		}
		input, err := Parse("[Interface]\n" + req.Config)
		if err != nil || len(input.Peers) != 1 {
			return errors.New("invalid peer settings")
		}
		peer := input.Peers[0]
		updated := false
		for i, old := range c.Peers {
			if old.PublicKey == peer.PublicKey {
				if peer.PresharedKey == "" {
					peer.PresharedKey = old.PresharedKey
				}
				c.Peers[i] = peer
				updated = true
			}
		}
		if !updated {
			c.Peers = append(c.Peers, peer)
		}
	case "peer-remove", "peer-clear-psk":
		if !validKey(req.Peer) {
			return errors.New("invalid peer key")
		}
		for i, old := range c.Peers {
			if old.PublicKey != req.Peer {
				continue
			}
			if req.Action == "peer-clear-psk" {
				c.Peers[i].PresharedKey = ""
			} else {
				c.Peers = append(c.Peers[:i], c.Peers[i+1:]...)
			}
			break
		}
	case "gateway":
		if req.Gateway == nil {
			return errors.New("gateway options required")
		}
		c.Gateway = req.Gateway
	case "endpoint":
		c.Gateway = nil
	case "restore":
		var selected *Settings
		for _, b := range p.Backups {
			if b.ID == req.ID {
				selected = &b.Settings
				break
			}
		}
		if selected == nil {
			return errors.New("no matching saved configuration")
		}
		c, err = selected.config(name)
		if err != nil {
			return err
		}
	}
	// A saved diagnostic address must never block replacing or removing its peer.
	if req.Target == "" && c.Target != "" {
		if _, _, _, err := c.probeTarget(); err != nil {
			c.Target = ""
		}
	}
	return m.saveConfig(name, p, c, j != nil)
}

func (m *manager) preview(name string, p *profile) (Reply, error) {
	c, err := p.candidate().config(name)
	if err != nil {
		return Reply{}, err
	}
	j, err := m.readJournal(name)
	if err != nil {
		return Reply{}, err
	}
	if _, err = m.verifyLink(name, j); err != nil {
		return Reply{}, err
	}
	owned := ""
	if j != nil {
		owned = name
	}
	list, err := m.routes(c, owned)
	rep := Reply{Routes: list}
	if err == nil {
		rep.Token = nonce()
		m.previews[name] = preview{token: rep.Token, until: time.Now().Add(2 * time.Minute)}
	}
	return rep, err
}

func (m *manager) up(req Request, p *profile) error {
	name := req.Name
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	l, err := m.verifyLink(name, j)
	if err != nil {
		return err
	}
	if j != nil && j.Complete && l.up && req.Action == "up" && p.Draft == nil {
		return nil
	}
	ticket, ok := m.previews[name]
	if !ok || ticket.token != req.Token || time.Now().After(ticket.until) {
		return errors.New("preview routes before applying this profile")
	}
	delete(m.previews, name)
	c, err := p.candidate().config(name)
	if err != nil {
		return err
	}
	if len(c.Peers) == 0 {
		return errors.New("add a peer before connecting")
	}
	if err = m.checked(); err != nil {
		return err
	}
	if j != nil {
		if _, err = m.routes(c, name); err != nil {
			return err
		}
		if c.Gateway != nil {
			if err = m.prepareLAN(name, &journal{Gateway: c.Gateway}); err != nil {
				return err
			}
		}
		if err = m.drop(name, j); err != nil {
			return err
		}
	}
	delete(m.reach, name)
	delete(m.wanted, name)
	if err = m.applyDraft(name, p); err != nil {
		return err
	}
	if err = m.startLink(name, c, p.WatchdogMinutes); err != nil {
		if p.Enabled {
			m.later(name, err)
		}
		return err
	}
	m.wanted[name] = retry{}
	return nil
}

// The selected profile survives DNS errors, idle peers and service restarts.
func (m *manager) applyDraft(name string, p *profile) error {
	if p.Draft == nil {
		return nil
	}
	p.Current = *p.Draft
	p.Draft = nil
	return m.store.save(name, p)
}

func (m *manager) stop(name string) error {
	delete(m.wanted, name)
	delete(m.previews, name)
	delete(m.watches, name)
	delete(m.reach, name)
	j, err := m.readJournal(name)
	if err != nil {
		return err
	}
	return m.drop(name, j)
}

var errChanged = errors.New("profile changed since it was opened, reload before saving")

func (m *manager) routeRequest(req Request) (Reply, error) {
	name := req.Name
	if !validName(name) {
		return Reply{}, errors.New("invalid interface name")
	}
	if req.Action == "down" && req.Revision == "" {
		return Reply{}, m.stop(name)
	}
	p, err := m.store.load(name)
	if err != nil {
		if !os.IsNotExist(err) {
			return Reply{}, err
		}
		if req.Action == "remove" && req.Confirm == "PURGE" {
			return Reply{}, nil
		}
		if req.Action != "new" && req.Action != "import" {
			return Reply{}, errors.New("profile not found")
		}
	}
	// Editors keep the revision from when they were opened. An import which
	// targeted an unused name must not overwrite a concurrently created tunnel.
	if req.Revision != "" && (p == nil && req.Revision != "absent" || p != nil && p.Revision != req.Revision) {
		return Reply{}, errChanged
	}
	switch req.Action {
	case "down":
		return Reply{}, m.stop(name)
	case "new", "import", "edit", "peer-set", "peer-remove", "peer-clear-psk", "gateway", "endpoint", "restore":
		return Reply{}, m.edit(req, p)
	case "preview":
		return m.preview(name, p)
	case "up", "restart":
		return Reply{}, m.up(req, p)
	case "test":
		return Reply{}, m.testService(name, p, req.Target)
	case "target":
		p.Current.Target = req.Target
		if err = m.store.save(name, p); err != nil {
			return Reply{}, err
		}
		delete(m.reach, name)
		return Reply{}, nil
	case "watchdog":
		return Reply{}, m.configureWatch(name, p, req.Minutes)
	case "enable", "disable":
		j, err := m.readJournal(name)
		if err != nil {
			return Reply{}, err
		}
		enable := req.Action == "enable"
		if enable && !p.Enabled {
			if p.Draft != nil {
				return Reply{}, errors.New("apply the saved changes before enabling boot")
			}
			l, err := m.verifyLink(name, j)
			if err != nil {
				return Reply{}, err
			}
			if !p.Verified {
				if j == nil || !l.up || !j.Complete {
					return Reply{}, errNoHandshake
				}
				peers, err := m.peerStats(name)
				if err != nil {
					return Reply{}, err
				}
				if !hasHandshake(peers) {
					return Reply{}, errNoHandshake
				}
				p.Verified = true
			}
		}
		changeJournal := j != nil && j.Recover != enable
		if changeJournal {
			j.Recover = enable
			if err = m.writeJournal(name, j); err != nil {
				return Reply{}, err
			}
		}
		p.Enabled = enable
		if err = m.store.save(name, p); err != nil {
			if changeJournal {
				j.Recover = !enable
				err = errors.Join(err, m.writeJournal(name, j))
			}
			return Reply{}, err
		}
		if !enable {
			delete(m.wanted, name)
		} else if j != nil {
			m.wanted[name] = retry{}
		}
		return Reply{}, nil
	case "backup":
		id := time.Now().UTC().Format("20060102T150405.000000000Z")
		p.Backups = append(p.Backups, snapshot{ID: id, Settings: p.candidate()})
		if len(p.Backups) > 8 {
			p.Backups = p.Backups[1:]
		}
		return Reply{ID: id}, m.store.save(name, p)
	case "remove":
		if req.Confirm != "PURGE" {
			return Reply{}, errors.New("explicit PURGE confirmation required")
		}
		if p.Enabled {
			return Reply{}, errors.New("disable boot before removing this profile")
		}
		if err = m.stop(name); err != nil {
			return Reply{}, err
		}
		return Reply{}, removeFile(filepath.Join(m.store.dir, name+".sealed"))
	case "export":
		c, err := p.candidate().config(name)
		if err != nil {
			return Reply{}, err
		}
		return Reply{Text: c.Text(false, false)}, nil
	default:
		return Reply{}, errors.New("unsupported operation")
	}
}

func (m *manager) handle(req Request) (result Reply) {
	var err error
	switch req.Action {
	case "status":
		result, err = m.status(true)
	case "logs":
		result.Text = m.store.logs()
	case "preflight", "doctor":
		if !m.active {
			err = errors.New("package is stopped")
			break
		}
		if req.Action == "doctor" {
			result, err = m.doctor()
		} else {
			err = m.checked()
		}
	default:
		if !m.active && req.Action != "down" && req.Action != "disable" {
			err = errors.New("SynoWG package is stopped")
		} else {
			result, err = m.routeRequest(req)
		}
	}
	result.Installed = true
	result.Active = m.active
	result.Module = m.ready && m.moduleMatches()
	result.Now = time.Now().Unix()
	result.System = m.system
	result.LastError = m.lastError
	result.OK = err == nil
	if err != nil {
		result.Error = err.Error()
		if errors.Is(err, errChanged) {
			result.Code = "PROFILE_CHANGED"
		} else if validName(req.Name) && req.Action != "test" {
			m.failures[req.Name] = err.Error()
		}
	} else if req.Action != "status" && req.Action != "preview" {
		delete(m.failures, req.Name)
	}
	if req.Action != "status" && req.Action != "logs" && req.Action != "export" && req.valid() {
		m.store.event(req.Name, req.Action, err == nil)
	}
	return result
}
