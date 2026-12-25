package synowg

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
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

func protectResolvers(resolv string, proposed []netip.Prefix) error {
	for _, line := range strings.Split(resolv, "\n") {
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != "nameserver" {
			continue
		}
		ip, err := netip.ParseAddr(f[1])
		if err != nil {
			continue
		}
		for _, p := range proposed {
			if p.Contains(ip.Unmap()) {
				return fmt.Errorf("route conflict: %s would redirect a DSM DNS server", p)
			}
		}
	}
	return nil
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
	if c.NoRoutes {
		preview = append(preview, "Table = off (no routes added)")
	} else {
		for _, peer := range c.Peers {
			for _, p := range peer.Allowed {
				families[family(p)] = true
				proposed = append(proposed, p)
				preview = append(preview, "route "+p.String())
			}
		}
	}
	if err := protectResolvers(readValue("/etc/resolv.conf"), proposed); err != nil {
		return preview, err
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
		if _, err := connectedLAN(g); err != nil {
			return preview, err
		}
		preview = append(preview, fmt.Sprintf("forward %s -> %s via %s, NAT=%t, per-link forwarding=%t",
			g.Source, g.Network, g.LAN, g.NAT, g.Forward))
	} else {
		preview = append(preview, "endpoint: block transit via this interface, no NAT")
	}
	return preview, nil
}

type journal struct {
	Alias           string
	QuickDigest     string `json:",omitempty"`
	Index           int
	Gateway         *Gateway
	LANIndex        int
	RestoreLAN      bool
	LANFilter       string `json:",omitempty"`
	GlobalForward   string
	FilterOwned     bool
	IPv6Owned       bool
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
		j.Index <= 0 || j.Gateway != nil && !validName(j.Gateway.LAN) ||
		j.LANFilter != "" && (!j.RestoreLAN || j.Gateway == nil || !lanChain.MatchString(j.LANFilter)) {
		return nil, errors.New("invalid ownership journal")
	}
	if j.TrialUntil != 0 && j.Complete {
		p, err := m.store.load(name)
		if err == nil && p.Verified && p.ConfirmedAlias == j.Alias {
			j.commit()
		}
	}
	return &j, nil
}

func (j *journal) commit() {
	j.Draft = false
	j.TrialUntil = 0
	j.RestorePrevious = false
}

func (m *manager) drop(name string, j *journal) error {
	l, err := m.verifyLink(name, j)
	if j == nil || err != nil && (l.index == 0 || l.index == j.Index) {
		return err
	}
	// A managed link may have been renamed, and an unrelated device may now
	// have its name. Find our index and recheck the alias before touching it.
	conflict := err
	delete(m.reach, name)
	if l.index != j.Index {
		devices, lookup := net.Interfaces()
		if lookup != nil {
			return errors.Join(conflict, lookup)
		}
		l = link{}
		for _, device := range devices {
			if device.Index == j.Index {
				if !validName(device.Name) {
					return errors.New("cannot verify renamed device")
				}
				l, err = m.verifyLink(device.Name, j)
				if err != nil {
					return errors.Join(conflict, err)
				}
				break
			}
		}
	}
	if l.index != 0 {
		if err = deleteLink(l.index); err != nil {
			return errors.Join(conflict, err)
		}
	}
	if err = m.removeFirewall(name, j); err != nil {
		return errors.Join(conflict, err)
	}
	return errors.Join(conflict, removeFile(m.journalPath(name)))
}

// Inspect the IP actually selected by wg, including endpoints supplied as hostnames.
// Do this before bringing up the device or adding its routes.
func (m *manager) checkEndpoints(name string, c *Config) error {
	out, err := m.cmd("wg", "show", name, "endpoints")
	if err != nil {
		return err
	}
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return errors.New("invalid kernel endpoint information")
		}
		if fields[1] == "(none)" {
			continue
		}
		endpoint, err := netip.ParseAddrPort(fields[1])
		if err != nil {
			return errors.New("invalid resolved endpoint")
		}
		if err = c.checkEndpoint(endpoint.Addr()); err != nil {
			return err
		}
	}
	return nil
}

func (m *manager) configureDevice(name string, c *Config) error {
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
	if err := m.checkEndpoints(name, c); err != nil {
		return err
	}
	for _, p := range c.Addresses {
		if _, err = m.cmd("ip", family(p), "addr", "add", p.String(), "dev", name, "noprefixroute"); err != nil {
			return err
		}
	}
	return nil
}

func (m *manager) configure(name string, c *Config, j *journal) error {
	if err := m.create(name, j, c); err != nil {
		return err
	}
	l, err := m.verifyLink(name, j)
	if err != nil || l.index == 0 {
		return errors.New("configured device disappeared or changed ownership")
	}
	if err = m.installFirewall(name, c, j); err != nil {
		return err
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
	l, err = m.verifyLink(name, j)
	if err != nil || !l.up {
		return errors.New("interface failed to come up")
	}
	if err = m.verifyNetwork(name, j, c); err != nil {
		return err
	}
	if j.TrialUntil != 0 {
		j.TrialUntil = time.Now().Add(2 * time.Minute).Unix()
	}
	j.Complete = true
	return m.writeJournal(name, j)
}

var errMissingState = errors.New("managed network state missing")

func verifyAllowedIPs(actual string, peers []Peer) error {
	expected := make(map[netip.Prefix]string)
	for _, p := range peers {
		for _, prefix := range p.Allowed {
			expected[prefix] = p.PublicKey
		}
	}
	lines := strings.Split(actual, "\n")
	if len(lines) != len(peers) {
		return fmt.Errorf("%w: peer count mismatch", errMissingState)
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return errors.New("invalid kernel peer data")
		}
		for _, raw := range fields[1:] {
			prefix, err := netip.ParsePrefix(raw)
			if err != nil || expected[prefix] != fields[0] {
				return fmt.Errorf("%w: peer AllowedIPs mismatch", errMissingState)
			}
			delete(expected, prefix)
		}
	}
	if len(expected) != 0 {
		return fmt.Errorf("%w: missing AllowedIPs", errMissingState)
	}
	return nil
}

func (m *manager) verifyNetwork(name string, j *journal, c *Config) error {
	device, err := net.InterfaceByName(name)
	if err != nil || device.Index != j.Index {
		return errors.New("kernel link identity changed")
	}
	if device.MTU != c.MTU {
		return fmt.Errorf("%w: MTU mismatch", errMissingState)
	}
	addresses, err := device.Addrs()
	if err != nil {
		return err
	}
	for _, p := range c.Addresses {
		if !slices.ContainsFunc(addresses, func(a net.Addr) bool { return a.String() == p.String() }) {
			return fmt.Errorf("%w: tunnel address", errMissingState)
		}
	}
	actual, err := m.cmd("wg", "show", name, "allowed-ips")
	if err != nil {
		return err
	}
	if err = verifyAllowedIPs(actual, c.Peers); err != nil {
		return err
	}
	if g := j.Gateway; g != nil {
		lan, err := connectedLAN(g)
		if err != nil || lan.Index != j.LANIndex || readValue(forwardPath("ipv4", g.LAN)) != "1" ||
			readValue(forwardPath("ipv4", name)) != "1" {
			return fmt.Errorf("%w: gateway interface or forwarding", errMissingState)
		}
	}
	routes := map[netip.Prefix]bool{}
	for _, ipv6 := range []bool{false, true} {
		if ipv6 && !j.IPv6Owned || !ipv6 && !j.FilterOwned {
			continue
		}
		rules := firewallRules(name, j, ipv6)
		if !ipv6 && j.LANFilter != "" {
			rules = append(rules, lanRules(j)...)
		}
		for _, r := range rules {
			if err := m.rule(ipv6, r, "-C"); err != nil {
				if notFound(err) {
					return fmt.Errorf("%w: %s rule", errMissingState, r.table)
				}
				return err
			}
		}
		if c.NoRoutes {
			continue
		}
		f := "-4"
		if ipv6 {
			f = "-6"
		}
		raw, err := m.cmd("ip", f, "route", "show", "table", "main", "dev", name)
		if err != nil {
			return err
		}
		actual, err := parseRoutes(raw)
		if err != nil {
			return err
		}
		for _, r := range actual {
			routes[r.prefix] = true
		}
	}
	for _, peer := range c.Peers {
		for _, p := range peer.Allowed {
			if !c.NoRoutes && !routes[p] {
				return fmt.Errorf("%w: route %s", errMissingState, p)
			}
		}
	}
	return nil
}

func (m *manager) startLink(name string, c *Config, trial, draft, restore bool) error {
	if err := m.store.space(); err != nil {
		return err
	}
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
