package synowg

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type route struct {
	prefix    netip.Prefix
	dev       string
	connected bool
}

func family(p netip.Prefix) string {
	if p.Addr().Is6() {
		return "-6"
	}
	return "-4"
}

func parseRoutes(text string) ([]route, error) {
	var routes []route
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "local", "broadcast", "multicast", "throw", "blackhole", "unreachable", "prohibit", "unicast", "anycast", "nat":
			fields = fields[1:]
		}
		if len(fields) == 0 {
			return nil, errors.New("invalid route data")
		}
		if fields[0] == "default" || fields[0] == "nexthop" {
			continue
		}
		p, err := netip.ParsePrefix(fields[0])
		if err != nil {
			ip, e := netip.ParseAddr(fields[0])
			if e != nil {
				return nil, errors.New("unrecognized route, cannot rule out a conflict")
			}
			p = netip.PrefixFrom(ip, ip.BitLen())
		}
		if p.Bits() == 0 {
			continue
		}
		r := route{prefix: p}
		for i := 1; i+1 < len(fields); i++ {
			if fields[i] == "dev" {
				r.dev = fields[i+1]
			}
			if fields[i] == "scope" && fields[i+1] == "link" {
				r.connected = true
			}
		}
		routes = append(routes, r)
	}
	return routes, nil
}

func (m *manager) routes(c *Config, owned string) ([]string, error) {
	var proposed []netip.Prefix
	var preview []string
	families := map[string]bool{}
	for _, p := range c.Addresses {
		host := netip.PrefixFrom(p.Addr(), p.Addr().BitLen())
		proposed = append(proposed, host)
		families[family(host)] = true
		preview = append(preview, "address "+p.String()+" noprefixroute")
	}
	if !c.NoRoutes {
		for _, peer := range c.Peers {
			for _, p := range peer.Allowed {
				families[family(p)] = true
				proposed = append(proposed, p)
				preview = append(preview, "route "+p.String())
			}
		}
	}
	lanOK := c.Gateway == nil
	for _, f := range []string{"-4", "-6"} {
		if !families[f] {
			continue
		}
		raw, err := m.cmd("ip", f, "route", "show", "table", "all")
		if err != nil {
			return preview, err
		}
		table, err := parseRoutes(raw)
		if err != nil {
			return preview, err
		}
		for _, r := range table {
			if owned != "" && r.dev == owned {
				continue
			}
			for _, p := range proposed {
				if p.Overlaps(r.prefix) {
					return preview, fmt.Errorf("route conflict: %s overlaps %s on %s", p, r.prefix, r.dev)
				}
			}
			if g := c.Gateway; g != nil && r.dev == g.LAN && r.connected &&
				r.prefix.Contains(g.Network.Addr()) && r.prefix.Bits() <= g.Network.Bits() {
				lanOK = true
			}
		}
	}
	if !lanOK {
		return preview, errors.New("gateway destination is not on the selected LAN")
	}
	if g := c.Gateway; g != nil {
		preview = append(preview, fmt.Sprintf("forward %s -> %s via %s, NAT=%t, per-link forwarding=%t",
			g.Source, g.Network, g.LAN, g.NAT, g.Forward))
	}
	return preview, nil
}

type journal struct {
	Alias           string
	Index           int
	Gateway         *Gateway
	LANIndex        int
	RestoreLAN      bool
	FilterOwned     bool
	NATOwned        bool
	Complete        bool
	TrialUntil      int64
	RestorePrevious bool
	Draft           bool
	Recover         bool
}

func (m *manager) journalPath(name string) string { return filepath.Join(m.store.run, name+".json") }
func (m *manager) writeJournal(name string, j *journal) error {
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return atomicFile(m.journalPath(name), data, 0600)
}
func (m *manager) readJournal(name string) (*journal, error) {
	data, err := secureRead(m.journalPath(name), 4096)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var j journal
	if err = json.Unmarshal(data, &j); err != nil || len(j.Alias) != 31 || !strings.HasPrefix(j.Alias, "synowg-") ||
		j.Index <= 0 || j.Gateway != nil && !validName(j.Gateway.LAN) {
		return nil, errors.New("invalid ownership journal")
	}
	return &j, nil
}

func (m *manager) drop(name string, j *journal) error {
	l, err := m.verifyLink(name, j)
	if err != nil {
		return err
	}
	if j == nil {
		return nil
	}
	if l.index != 0 {
		if _, err = m.cmd("ip", "link", "del", "dev", name); err != nil {
			return err
		}
	}
	if j.Gateway != nil {
		if err = m.removeGateway(name, j); err != nil {
			return err
		}
	}
	return removeFile(m.journalPath(name))
}

func (m *manager) configure(name string, c *Config, j *journal) error {
	if err := m.create(name, j); err != nil {
		return err
	}
	if _, err := m.verifyLink(name, j); err != nil {
		return err
	}
	if err := writeForward("ipv4", name, false); err != nil {
		return err
	}
	if _, err := os.Stat(forwardPath("ipv6", name)); err == nil {
		if err = writeForward("ipv6", name, false); err != nil {
			return err
		}
	}
	if _, err := m.run([]byte(c.Text(true, true)), "wg", "setconf", name, "/dev/stdin"); err != nil {
		return fmt.Errorf("kernel configuration failed, check endpoint DNS and peer settings: %w", err)
	}
	public, err := m.public(c.PrivateKey)
	if err != nil {
		return err
	}
	live, err := m.cmd("wg", "show", name, "public-key")
	if err != nil || live != public {
		return errors.New("kernel public key mismatch")
	}
	for _, p := range c.Addresses {
		if _, err = m.cmd("ip", family(p), "addr", "add", p.String(), "dev", name, "noprefixroute"); err != nil {
			return err
		}
	}
	if c.Gateway != nil {
		if err = m.installGateway(name, j); err != nil {
			return err
		}
	}
	if _, err = m.cmd("ip", "link", "set", "dev", name, "mtu", strconv.Itoa(c.MTU), "up"); err != nil {
		return err
	}
	if !c.NoRoutes {
		for _, peer := range c.Peers {
			for _, p := range peer.Allowed {
				if _, err = m.cmd("ip", family(p), "route", "add", p.String(), "dev", name); err != nil {
					return err
				}
			}
		}
	}
	l, err := m.verifyLink(name, j)
	if err != nil || !l.up {
		return errors.New("interface failed to come up")
	}
	actual, err := m.cmd("wg", "show", name, "peers")
	if err != nil || len(strings.Fields(actual)) != len(c.Peers) {
		return errors.New("peer count mismatch")
	}
	for _, peer := range c.Peers {
		if !slices.Contains(strings.Fields(actual), peer.PublicKey) {
			return errors.New("peer verification failed")
		}
	}
	j.Complete = true
	return m.writeJournal(name, j)
}

func (m *manager) startLink(name string, c *Config, trial, draft, restore bool) error {
	if _, err := m.routes(c, ""); err != nil {
		return err
	}
	if l, err := m.link(name); err != nil || l.index != 0 {
		return errors.New("existing interface name is in use")
	}
	j := &journal{Alias: "synowg-" + nonce(), Gateway: c.Gateway, Draft: draft, RestorePrevious: restore, Recover: true}
	if trial {
		j.TrialUntil = time.Now().Add(2 * time.Minute).Unix()
	}
	if err := m.configure(name, c, j); err != nil {
		if j.Index != 0 {
			err = errors.Join(err, m.drop(name, j))
		}
		return err
	}
	return nil
}
