package synowg

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Use interface-specific flags only. Never write net.ipv4.ip_forward or conf/all.
func forwardPath(family, name string) string {
	return filepath.Join("/proc/sys/net", family, "conf", name, "forwarding")
}

func writeForward(family, name string, on bool) error {
	if !validName(name) {
		return errors.New("invalid forwarding interface")
	}
	path := forwardPath(family, name)
	value := "0"
	if on {
		value = "1"
	}
	if readValue(path) == value {
		return nil
	}
	if err := os.WriteFile(path, []byte(value+"\n"), 0); err != nil {
		return err
	}
	if readValue(path) != value {
		return errors.New("forwarding flag did not change")
	}
	return nil
}

type rule struct {
	table, chain string
	args         []string
}

func chains(j *journal) (string, string) {
	id := strings.TrimPrefix(j.Alias, "synowg-")
	return "SWF" + id[:14], "SWN" + id[:14]
}

// R1000 omits xt_comment. Unique, journaled chains give each rule an ownership boundary.
func firewallRules(name string, j *journal, ipv6 bool) []rule {
	filter, nat := chains(j)
	rules := []rule{
		{"filter", filter, []string{"-j", "DROP"}},
		{"filter", "FORWARD", []string{"-i", name, "-j", filter}},
		{"filter", "FORWARD", []string{"-o", name, "-j", filter}},
	}
	g := j.Gateway
	if g == nil || ipv6 {
		return rules
	}
	src, dst := g.Source.String(), g.Network.String()
	permits := []rule{
		{"filter", filter, []string{"-i", name, "-o", g.LAN, "-s", src, "-d", dst, "-j", "ACCEPT"}},
		{"filter", filter, []string{"-i", g.LAN, "-o", name, "-s", dst, "-d", src, "-m", "conntrack", "--ctstate", "ESTABLISHED,RELATED", "-j", "ACCEPT"}},
	}
	rules = append(permits, rules...)
	if g.NAT {
		rules = append(rules, rule{"nat", nat, []string{"-j", "MASQUERADE"}},
			rule{"nat", "POSTROUTING", []string{"-o", g.LAN, "-s", src, "-d", dst, "-j", nat}})
	}
	return rules
}

func (m *manager) iptables(ipv6 bool, table string, args ...string) error {
	tool := "iptables"
	if ipv6 {
		tool = "ip6tables"
	}
	_, err := m.cmd(tool, append([]string{"-w", "4", "-t", table}, args...)...)
	return err
}

func (m *manager) rule(ipv6 bool, r rule, op string) error {
	args := []string{op, r.chain}
	if op == "-A" && (r.chain == "FORWARD" || r.chain == "POSTROUTING") {
		args = []string{"-I", r.chain, "1"}
	}
	return m.iptables(ipv6, r.table, append(args, r.args...)...)
}

func notFound(err error) bool {
	var exit *exec.ExitError
	return errors.As(err, &exit) && exit.ExitCode() == 1
}

func (m *manager) otherLAN(name string, j *journal) (bool, error) {
	list, err := names(m.store.run, ".json")
	if err != nil {
		return false, err
	}
	for _, n := range list {
		if n == name {
			continue
		}
		other, err := m.readJournal(n)
		if err != nil {
			return false, err
		}
		if other != nil && other.Gateway != nil && other.LANIndex == j.LANIndex &&
			other.Gateway.LAN == j.Gateway.LAN && other.RestoreLAN {
			return true, nil
		}
	}
	return false, nil
}

func (m *manager) prepareLAN(name string, j *journal) error {
	g := j.Gateway
	lan, err := net.InterfaceByName(g.LAN)
	if err != nil || lan.Flags&net.FlagUp == 0 || lan.Flags&net.FlagLoopback != 0 {
		return errors.New("LAN is unavailable")
	}
	j.LANIndex = lan.Index
	was := readValue(forwardPath("ipv4", g.LAN))
	if was != "1" && was != "0" {
		return errors.New("cannot read LAN forwarding state")
	}
	j.GlobalForward = readValue("/proc/sys/net/ipv4/ip_forward")
	if j.GlobalForward != "1" && j.GlobalForward != "0" {
		return errors.New("cannot read host forwarding state")
	}
	if !g.Forward && (was != "1" || j.GlobalForward != "1") {
		return errors.New("forwarding is off, explicitly opt in to per-interface forwarding")
	}
	shared, err := m.otherLAN(name, j)
	if err != nil {
		return err
	}
	j.RestoreLAN = was == "0" || shared
	return nil
}

func (m *manager) installFilter(name string, j *journal, ipv6 bool) error {
	if err := m.firewall(ipv6, j.Gateway); err != nil {
		return err
	}
	filter, nat := chains(j)
	if err := m.iptables(ipv6, "filter", "-N", filter); err != nil {
		return fmt.Errorf("cannot create forwarding chain: %w", err)
	}
	if ipv6 {
		j.IPv6Owned = true
	} else {
		j.FilterOwned = true
	}
	if err := m.writeJournal(name, j); err != nil {
		return err
	}
	if !ipv6 && j.Gateway != nil && j.Gateway.NAT {
		if err := m.iptables(false, "nat", "-N", nat); err != nil {
			return err
		}
		j.NATOwned = true
		if err := m.writeJournal(name, j); err != nil {
			return err
		}
	}
	for _, r := range firewallRules(name, j, ipv6) {
		if err := m.rule(ipv6, r, "-A"); err != nil {
			return fmt.Errorf("cannot install %s rule: %w", r.table, err)
		}
	}
	return nil
}

// Interface forwarding flags govern ingress. Also block transit *towards*
// the tunnel, including when another package enables host forwarding later.
func (m *manager) installFirewall(name string, c *Config, j *journal) error {
	if j.Gateway != nil {
		if err := m.prepareLAN(name, j); err != nil {
			return err
		}
	}
	for _, address := range c.Addresses {
		v6 := address.Addr().Is6()
		if v6 && j.IPv6Owned || !v6 && j.FilterOwned {
			continue
		}
		if err := m.installFilter(name, j, v6); err != nil {
			return err
		}
	}
	if j.Gateway == nil {
		return nil
	}
	if err := writeForward("ipv4", j.Gateway.LAN, true); err != nil {
		return err
	}
	return writeForward("ipv4", name, true)
}

func (m *manager) removeFirewall(name string, j *journal) error {
	if !j.FilterOwned && !j.IPv6Owned && !j.NATOwned {
		return nil
	}
	g := j.Gateway
	var errs []error
	if g != nil && j.RestoreLAN {
		shared, err := m.otherLAN(name, j)
		if err != nil {
			return err
		}
		lan, err := net.InterfaceByName(g.LAN)
		if !shared && err == nil && lan.Index == j.LANIndex && readValue("/proc/sys/net/ipv4/ip_forward") == j.GlobalForward &&
			readValue(forwardPath("ipv4", g.LAN)) == "1" {
			if err = writeForward("ipv4", g.LAN, false); err != nil {
				errs = append(errs, err)
			}
		}
	}
	filter, nat := chains(j)
	for _, item := range []struct {
		table, chain string
		owned, ipv6  bool
	}{{"nat", nat, j.NATOwned, false}, {"filter", filter, j.FilterOwned, false}, {"filter", filter, j.IPv6Owned, true}} {
		if !item.owned {
			continue
		}
		if err := m.iptables(item.ipv6, item.table, "-S", item.chain); err != nil {
			if !notFound(err) || m.iptables(item.ipv6, item.table, "-S") != nil {
				errs = append(errs, err)
			}
			continue
		}
		rules := firewallRules(name, j, item.ipv6)
		for i := len(rules) - 1; i >= 0; i-- {
			r := rules[i]
			if r.table != item.table {
				continue
			}
			err := m.rule(item.ipv6, r, "-C")
			if notFound(err) {
				continue
			}
			if err == nil {
				err = m.rule(item.ipv6, r, "-D")
			}
			if err != nil {
				errs = append(errs, err)
			}
		}
		// Do not flush the chain. Unexpected rules must be left for the administrator.
		if err := m.iptables(item.ipv6, item.table, "-X", item.chain); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (m *manager) dsmFirewall(ipv6 bool, g *Gateway) error {
	deps := []string{"x_tables", "ip_tables", "iptable_filter"}
	if ipv6 {
		deps = []string{"x_tables", "ip6_tables", "ip6table_filter"}
	} else if g != nil {
		deps = append(deps, "nf_conntrack", "nf_defrag_ipv4", "nf_conntrack_ipv4", "xt_conntrack")
	}
	if !ipv6 && g != nil && g.NAT {
		deps = append(deps, "nf_nat", "nf_nat_ipv4", "iptable_nat", "nf_nat_masquerade_ipv4", "ipt_MASQUERADE")
	}
	for _, dep := range deps {
		if err := m.dependency(dep); err != nil {
			return err
		}
	}
	return nil
}
