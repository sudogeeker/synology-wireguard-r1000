package synowg

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
)

const (
	maxConfig     = 64 << 10
	maxInterfaces = 32
	maxPeers      = 64
)

var (
	ifPattern       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,14}$`)
	hostLabel       = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	privateNetworks = []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
		netip.MustParsePrefix("192.168.0.0/16"),
		netip.MustParsePrefix("fc00::/7"),
	}
)

func validName(name string) bool {
	return ifPattern.MatchString(name) && name != "all" && name != "default" &&
		name != "lo" && !strings.Contains(name, "..")
}

type Peer struct {
	PublicKey    string         `json:"publicKey"`
	PresharedKey string         `json:"-"`
	Endpoint     string         `json:"endpoint,omitempty"`
	Allowed      []netip.Prefix `json:"allowedIPs"`
	Keepalive    int            `json:"keepalive"`
}

type Gateway struct {
	LAN     string       `json:"lan"`
	Source  netip.Prefix `json:"source"`
	Network netip.Prefix `json:"network"`
	NAT     bool         `json:"nat"`
	Forward bool         `json:"forward"`
}

type Config struct {
	PrivateKey string         `json:"-"`
	Addresses  []netip.Prefix `json:"addresses"`
	Port       int            `json:"listenPort"`
	MTU        int            `json:"mtu"`
	NoRoutes   bool           `json:"noRoutes"`
	DNS        []string       `json:"dns,omitempty"`
	Peers      []Peer         `json:"peers"`
	Target     string         `json:"target,omitempty"`
	Gateway    *Gateway       `json:"gateway,omitempty"`

	explicitMTU bool
}

func validKey(text string) bool {
	decoded, err := base64.StdEncoding.Strict().DecodeString(text)
	if err != nil || len(decoded) != 32 || len(text) != 44 {
		return false
	}
	for _, b := range decoded {
		if b != 0 {
			return true
		}
	}
	return false
}

func validHost(s string) bool {
	if ip, err := netip.ParseAddr(s); err == nil {
		return ip.Zone() == "" && ip.IsGlobalUnicast() && !ip.Is4In6()
	}
	if len(s) > 253 || strings.Trim(s, "0123456789.") == "" {
		return false
	}
	for _, label := range strings.Split(strings.TrimSuffix(s, "."), ".") {
		if !hostLabel.MatchString(label) {
			return false
		}
	}
	return true
}

func number(value string, min, max int) (int, error) {
	n, err := strconv.ParseUint(value, 10, 16)
	if err != nil || int(n) < min || int(n) > max {
		return 0, errors.New("number out of range")
	}
	return int(n), nil
}

func private(p netip.Prefix) bool {
	for _, r := range privateNetworks {
		if r.Contains(p.Addr()) && p.Bits() >= r.Bits() {
			return true
		}
	}
	return false
}

func prefixList(s string, address bool) ([]netip.Prefix, error) {
	var list []netip.Prefix
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		prefix, err := netip.ParsePrefix(part)
		if err != nil && address {
			if ip, e := netip.ParseAddr(part); e == nil && ip.Zone() == "" {
				prefix = netip.PrefixFrom(ip, ip.BitLen())
			}
		}
		if !prefix.IsValid() || !private(prefix) {
			return nil, errors.New("only private split-tunnel prefixes are permitted")
		}
		if !address && prefix.Masked() != prefix {
			return nil, errors.New("AllowedIPs must use network addresses")
		}
		list = append(list, prefix)
	}
	return list, nil
}

func setInterface(c *Config, k, v string) error {
	switch k {
	case "privatekey":
		if !validKey(v) {
			return errors.New("invalid private key")
		}
		c.PrivateKey = v
	case "address":
		addresses, err := prefixList(v, true)
		if err != nil {
			return err
		}
		c.Addresses = append(c.Addresses, addresses...)
	case "listenport":
		port, err := number(v, 0, 65535)
		if err != nil {
			return err
		}
		c.Port = port
	case "mtu":
		mtu, err := number(v, 576, 9000)
		if err != nil {
			return errors.New("MTU must be 576 to 9000")
		}
		c.MTU = mtu
		c.explicitMTU = true
	case "dns":
		for _, host := range strings.Split(v, ",") {
			host = strings.TrimSpace(host)
			if !validHost(host) {
				return errors.New("invalid DNS field")
			}
			c.DNS = append(c.DNS, host)
		}
	case "table":
		if v != "auto" && v != "off" {
			return errors.New("only Table=auto or off is supported")
		}
		c.NoRoutes = v == "off"
	case "saveconfig":
		if !strings.EqualFold(v, "false") {
			return errors.New("SaveConfig must be false")
		}
	default:
		return errors.New("unsupported interface field or hook")
	}
	return nil
}

func setPeer(p *Peer, k, v string) error {
	switch k {
	case "publickey":
		if !validKey(v) {
			return errors.New("invalid public key")
		}
		p.PublicKey = v
	case "presharedkey":
		if !validKey(v) {
			return errors.New("invalid preshared key")
		}
		p.PresharedKey = v
	case "allowedips":
		prefixes, err := prefixList(v, false)
		if err != nil {
			return err
		}
		p.Allowed = append(p.Allowed, prefixes...)
	case "endpoint":
		host, port, err := net.SplitHostPort(v)
		if err != nil || !validHost(host) {
			return errors.New("invalid endpoint")
		}
		if _, err = number(port, 1, 65535); err != nil {
			return errors.New("invalid endpoint port")
		}
		p.Endpoint = v
	case "persistentkeepalive":
		if strings.EqualFold(v, "off") {
			v = "0"
		}
		n, err := number(v, 0, 65535)
		if err != nil {
			return err
		}
		p.Keepalive = n
	default:
		return errors.New("unsupported peer field or hook")
	}
	return nil
}

// Parse only data fields. Errors deliberately never contain the input text.
func Parse(text string) (*Config, error) {
	if len(text) > maxConfig || strings.ContainsRune(text, 0) {
		return nil, errors.New("invalid config size or encoding")
	}
	c := &Config{MTU: 1420}
	section := ""
	var seen map[string]bool
	for i, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch strings.ToLower(line) {
		case "[interface]":
			if section != "" {
				return nil, errors.New("duplicate or misplaced Interface section")
			}
			section = "interface"
			seen = map[string]bool{}
			continue
		case "[peer]":
			if section == "" || len(c.Peers) >= maxPeers {
				return nil, errors.New("invalid Peer section or peer limit")
			}
			c.Peers = append(c.Peers, Peer{})
			section = "peer"
			seen = map[string]bool{}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.TrimSpace(value)
		if !ok || section == "" || strings.ContainsAny(value, "\r\n") {
			return nil, fmt.Errorf("invalid setting on line %d", i+1)
		}
		if seen[key] && key != "address" && key != "allowedips" && key != "dns" {
			return nil, fmt.Errorf("duplicate setting on line %d", i+1)
		}
		seen[key] = true
		if value == "" {
			// A blank optional endpoint or listen port is identical to an
			// omitted setting. Never pass empty directives to wg setconf.
			if section == "interface" && key == "listenport" || section == "peer" && key == "endpoint" {
				continue
			}
			return nil, fmt.Errorf("invalid setting on line %d", i+1)
		}
		var err error
		if section == "interface" {
			err = setInterface(c, key, value)
		} else {
			err = setPeer(&c.Peers[len(c.Peers)-1], key, value)
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
	}
	if section == "" {
		return nil, errors.New("missing Interface section")
	}
	return c, nil
}

func (c *Config) Validate(name string) error {
	if !validName(name) || !validKey(c.PrivateKey) {
		return errors.New("invalid interface name or missing key")
	}
	if len(c.Addresses) == 0 || len(c.Addresses) > 16 {
		return errors.New("one to sixteen addresses required")
	}
	if len(c.Peers) > maxPeers || len(c.Text(true, false)) > maxConfig {
		return errors.New("profile exceeds limits")
	}
	local := map[netip.Addr]bool{}
	families := map[int]bool{}
	for _, p := range c.Addresses {
		ip := p.Addr()
		if !private(p) || local[ip] || ip.Is6() && c.MTU < 1280 {
			return errors.New("invalid address, duplicate address or IPv6 MTU")
		}
		local[ip] = true
		families[ip.BitLen()] = true
	}
	keys := map[string]bool{}
	secrets := map[string]bool{c.PrivateKey: true}
	for _, p := range c.Peers {
		if p.PresharedKey != "" {
			secrets[p.PresharedKey] = true
		}
	}
	var ranges []netip.Prefix
	for _, peer := range c.Peers {
		if !validKey(peer.PublicKey) || keys[peer.PublicKey] || secrets[peer.PublicKey] || len(peer.Allowed) == 0 {
			return errors.New("missing or duplicate peer key, or missing AllowedIPs")
		}
		keys[peer.PublicKey] = true
		for _, p := range peer.Allowed {
			if !families[p.Addr().BitLen()] {
				return errors.New("AllowedIPs requires a tunnel address in the same IP family")
			}
			if !private(p) || p != p.Masked() || len(ranges) >= 256 {
				return errors.New("invalid prefix or route limit")
			}
			for _, other := range ranges {
				if p.Overlaps(other) {
					return errors.New("overlapping AllowedIPs")
				}
			}
			for ip := range local {
				if p.Contains(ip) {
					return errors.New("AllowedIPs includes a local tunnel address")
				}
			}
			ranges = append(ranges, p)
		}
	}
	for _, p := range c.Peers {
		if p.Endpoint == "" {
			continue
		}
		host, _, _ := net.SplitHostPort(p.Endpoint)
		ip, err := netip.ParseAddr(host)
		if err == nil {
			if err = c.checkEndpoint(ip); err != nil {
				return err
			}
		}
	}
	if c.Target != "" {
		if _, _, _, err := c.probeTarget(); err != nil {
			return err
		}
	}
	if g := c.Gateway; g != nil {
		if c.NoRoutes || !validName(g.LAN) || g.LAN == name || !g.Source.Addr().Is4() || !g.Network.Addr().Is4() ||
			!private(g.Source) || !private(g.Network) || g.Source.Masked() != g.Source || g.Network.Masked() != g.Network ||
			g.Source.Overlaps(g.Network) {
			return errors.New("invalid gateway interface or IPv4 ranges")
		}
		found := false
		for _, r := range ranges {
			if r.Contains(g.Source.Addr()) && r.Bits() <= g.Source.Bits() {
				found = true
			}
			if r.Overlaps(g.Network) {
				return errors.New("gateway destination overlaps tunnel routes")
			}
		}
		if !found {
			return errors.New("gateway source must be within one peer's AllowedIPs")
		}
	}
	return nil
}

func (c *Config) checkEndpoint(ip netip.Addr) error {
	if !ip.IsGlobalUnicast() || ip.Is4In6() || ip.Zone() != "" {
		return errors.New("invalid endpoint address")
	}
	for _, addr := range c.Addresses {
		if addr.Addr() == ip {
			return errors.New("endpoint matches a local tunnel address")
		}
	}
	for _, peer := range c.Peers {
		for _, p := range peer.Allowed {
			if p.Contains(ip) {
				return errors.New("endpoint would route through its own tunnel")
			}
		}
	}
	return nil
}

// Only an explicitly configured tunnel host may be used for a reachability test.
func (c *Config) probeTarget() (netip.Addr, uint16, string, error) {
	host := c.Target
	var port uint16
	if ap, err := netip.ParseAddrPort(host); err == nil {
		if ap.Port() == 0 {
			return netip.Addr{}, 0, "", errors.New("invalid service port")
		}
		host = ap.Addr().String()
		port = ap.Port()
	}
	ip, err := netip.ParseAddr(host)
	if err == nil && ip.Zone() == "" && ip.IsPrivate() {
		for _, peer := range c.Peers {
			for _, p := range peer.Allowed {
				if p.IsSingleIP() && p.Addr() == ip {
					return ip, port, peer.PublicKey, nil
				}
			}
		}
	}
	return netip.Addr{}, 0, "", errors.New("select one peer /32 or /128 for the service test")
}

func join(list []netip.Prefix) string {
	values := make([]string, 0, len(list))
	for _, v := range list {
		values = append(values, v.String())
	}
	return strings.Join(values, ", ")
}

// Text outputs a wg-quick profile or the data-only subset understood by wg setconf.
func (c *Config) Text(secrets, deviceOnly bool) string {
	var b strings.Builder
	b.WriteString("[Interface]\n")
	if secrets {
		fmt.Fprintf(&b, "PrivateKey = %s\n", c.PrivateKey)
	}
	if c.Port != 0 {
		fmt.Fprintf(&b, "ListenPort = %d\n", c.Port)
	}
	if !deviceOnly {
		fmt.Fprintf(&b, "Address = %s\nMTU = %d\n", join(c.Addresses), c.MTU)
		if c.NoRoutes {
			b.WriteString("Table = off\n")
		}
		if len(c.DNS) > 0 {
			fmt.Fprintf(&b, "DNS = %s\n", strings.Join(c.DNS, ", "))
		}
	}
	for _, p := range c.Peers {
		fmt.Fprintf(&b, "\n[Peer]\nPublicKey = %s\n", p.PublicKey)
		if secrets && p.PresharedKey != "" {
			fmt.Fprintf(&b, "PresharedKey = %s\n", p.PresharedKey)
		}
		if p.Endpoint != "" {
			fmt.Fprintf(&b, "Endpoint = %s\n", p.Endpoint)
		}
		fmt.Fprintf(&b, "AllowedIPs = %s\n", join(p.Allowed))
		if p.Keepalive != 0 {
			fmt.Fprintf(&b, "PersistentKeepalive = %d\n", p.Keepalive)
		}
	}
	return b.String()
}

func (c *Config) ServerPeer(public string) string {
	addresses := make([]netip.Prefix, 0, len(c.Addresses))
	for _, p := range c.Addresses {
		addresses = append(addresses, netip.PrefixFrom(p.Addr(), p.Addr().BitLen()))
	}
	return fmt.Sprintf("[Peer]\nPublicKey = %s\nAllowedIPs = %s\n", public, join(addresses))
}
