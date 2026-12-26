package synowg

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// This test can run only in the PID and network namespace prepared by tests/linux.sh.
func TestIsolatedLinux(t *testing.T) {
	bin := os.Getenv("SYNOWG_TEST_BIN")
	if bin == "" {
		t.Skip("run make test-linux")
	}
	if os.Getppid() != 1 || os.Geteuid() != 0 {
		t.Fatal("namespace fixture required")
	}
	dir := t.TempDir()
	s, err := openStore(filepath.Join(dir, "private"), filepath.Join(dir, "run"))
	if err != nil {
		t.Fatal(err)
	}
	managerForBoot := func(at time.Time) *manager {
		m := newManager(s, bin, nil)
		m.platform = func() (string, error) { return "isolated-host-kernel", nil }
		m.module = func() (bool, error) {
			if !modulePresent("wireguard") {
				return false, errors.New("no kernel module")
			}
			return false, nil
		}
		m.firewall = func(bool, *Gateway) error { return nil }
		m.tick(true, at)
		return m
	}
	m := managerForBoot(time.Now())
	command := func(program string, args ...string) string {
		t.Helper()
		out, e := m.cmd(program, args...)
		if e != nil {
			t.Fatalf("%s failed: %v", program, e)
		}
		return out
	}
	if command("ip", "route", "show", "default") != "default via 198.18.0.2 dev client" {
		t.Fatal("wrong network namespace")
	}
	initial := command("ip", "route", "show", "table", "main")
	initialFW := command("iptables", "-S")
	initialNAT := command("iptables", "-t", "nat", "-S")
	initialIPv6 := command("ip6tables", "-S")
	operation := func(r Request) Reply {
		t.Helper()
		reply := m.handle(r)
		if !reply.OK {
			t.Fatalf("%s: %s", r.Action, reply.Error)
		}
		return reply
	}
	do := func(action string) Reply {
		t.Helper()
		return operation(Request{Action: action, Name: "wg0"})
	}
	apply := func(action string) Reply {
		t.Helper()
		preview := do("preview")
		return operation(Request{Action: action, Name: "wg0", Token: preview.Token})
	}
	failed := func(r Request) {
		t.Helper()
		if m.handle(r).OK {
			t.Fatalf("unexpected success: %s", r.Action)
		}
	}
	now := func() Status {
		t.Helper()
		return do("status").Interfaces[0]
	}
	server := func(args ...string) string {
		t.Helper()
		return command("ip", append([]string{"netns", "exec", "server"}, args...)...)
	}
	up := func(want bool) {
		t.Helper()
		if now().Up != want {
			t.Fatalf("expected up=%t", want)
		}
	}
	checkForward := func(value string) {
		t.Helper()
		if readValue("/proc/sys/net/ipv4/ip_forward") != value {
			t.Fatal("global forwarding changed")
		}
	}
	do("preflight")
	key := command("wg", "genkey")
	psk := command("wg", "genpsk")
	serverKey := command("wg", "genkey")
	public, e := m.public(serverKey)
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "server.key")
	pskPath := filepath.Join(dir, "psk")
	if e = atomicFile(path, []byte(serverKey+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = atomicFile(pskPath, []byte(psk+"\n"), 0600); e != nil {
		t.Fatal(e)
	}
	cfg := fmt.Sprintf("[Interface]\nPrivateKey = %s\nAddress = 10.77.0.2/32\nMTU = 1392\n[Peer]\nPublicKey = %s\nPresharedKey = %s\nAllowedIPs = 10.77.0.1/32\nEndpoint = 198.18.0.2:51820\nPersistentKeepalive = 25\n", key, public, psk)
	operation(Request{Action: "import", Name: "wg0", Config: cfg})
	before := now().Revision
	if len(before) != 24 {
		t.Fatal("missing profile revision")
	}
	failed(Request{Action: "import", Name: "wg0", Config: cfg, Revision: "absent"})
	minutes := uint16(1)
	operation(Request{Action: "watchdog", Name: "wg0", Minutes: &minutes, Revision: before})
	stale := m.handle(Request{Action: "edit", Name: "wg0", Config: cfg, Revision: before})
	if stale.OK || stale.Code != "PROFILE_CHANGED" || now().Draft {
		t.Fatal("stale browser edit overwrote a newer version")
	}
	failed(Request{Action: "enable", Name: "wg0"})
	failed(Request{Action: "up", Name: "wg0"})
	failed(Request{Action: "import", Name: "wg0", Config: cfg + "PostUp = false\n"})
	command("ip", "link", "add", "wg0", "type", "wireguard")
	failed(Request{Action: "preview", Name: "wg0"})
	failed(Request{Action: "down", Name: "wg0"})
	command("ip", "link", "show", "wg0")
	command("ip", "link", "del", "wg0")
	command("ip", "route", "add", "10.77.0.0/24", "dev", "client")
	failed(Request{Action: "preview", Name: "wg0"})
	command("ip", "route", "del", "10.77.0.0/24", "dev", "client")
	apply("up")
	up(true)
	if s := now(); s.Type != "wireguard" || len(s.Peers) != 1 || s.Peers[0].State != "never" {
		t.Fatal("false handshake")
	}
	failed(Request{Action: "test", Name: "wg0", Target: "10.77.0.1"})
	if now().Service.Result != "never" {
		t.Fatal("missing handshake reported as a service outage")
	}
	failed(Request{Action: "enable", Name: "wg0"})
	first := time.Now()
	beforePort := now().ListenPort
	index := readValue("/sys/class/net/wg0/ifindex")
	m.tick(true, first)
	// A worker restart must preserve both the first-check time and the cooldown.
	m = managerForBoot(first.Add(59 * time.Second))
	if now().ListenPort != beforePort || now().WatchdogMinutes != 1 {
		t.Fatal("watchdog fired before its first full interval")
	}
	var changes int
	runWG := m.run
	countingWG := func(stdin []byte, program string, args ...string) (string, error) {
		if program == "wg" && strings.Join(args, " ") == "set wg0 listen-port 0" {
			changes++
		}
		return runWG(stdin, program, args...)
	}
	m.run = countingWG
	m.tick(true, first.Add(time.Minute))
	changed := now()
	if changes != 1 || changed.PortChangedAt != first.Unix()+60 || changed.ListenPort == beforePort || changed.Config.Port != 0 ||
		changed.Config.Target != "" || !changed.Up || readValue("/sys/class/net/wg0/ifindex") != index {
		t.Fatal("expected a live, single port rotation without changing the profile")
	}
	m = managerForBoot(first.Add(119 * time.Second))
	if s := now(); s.ListenPort != changed.ListenPort || s.PortChangedAt != changed.PortChangedAt {
		t.Fatal("watchdog cooldown not enforced")
	}
	m.run = countingWG
	m.tick(true, first.Add(120*time.Second))
	if changes != 2 || !now().Up {
		t.Fatal("stale peer should reselect once after cooldown")
	}
	m.run = runWG
	off := uint16(0)
	operation(Request{Action: "watchdog", Name: "wg0", Minutes: &off})
	beforePort = now().ListenPort
	m.tick(true, first.Add(10*time.Minute))
	if !now().Up || now().ListenPort != beforePort || readValue("/sys/class/net/wg0/ifindex") != index {
		t.Fatal("idle link changed while watchdog disabled")
	}
	t.Log("no test target, live rotation, first check and cooldown across worker restarts, disable and continued operation verified")
	server(filepath.Join(bin, "wg"), "set", "wgserver", "listen-port", "51820", "private-key", path,
		"peer", now().PublicKey, "preshared-key", pskPath, "allowed-ips", "10.77.0.2/32,192.168.54.0/24")
	apply("restart")
	do("up")
	operation(Request{Action: "target", Name: "wg0", Target: "10.77.0.1"})
	do("test")
	do("enable")
	do("enable")
	server("ping", "-c", "2", "-W", "2", "10.77.0.2")
	st := now()
	if len(st.Peers) != 1 || st.Peers[0].RX == 0 || st.Peers[0].TX == 0 || st.Peers[0].State != "recent" || !st.Service.fresh() {
		t.Fatal("invalid handshake, traffic or service state")
	}
	if !strings.Contains(command("ip", "route", "get", "10.77.0.1"), "dev wg0") {
		t.Fatal("wrong route")
	}
	t.Logf("real bidirectional peer traffic RX=%d TX=%d", st.Peers[0].RX, st.Peers[0].TX)
	checkForward("0")
	if command("iptables", "-t", "nat", "-S") != initialNAT {
		t.Fatal("endpoint created NAT")
	}
	second := func(action string) Reply {
		t.Helper()
		return operation(Request{Action: action, Name: "wg1"})
	}
	operation(Request{Action: "new", Name: "wg1", Config: "[Interface]\nAddress = fd77::2/128\nListenPort =\n"})
	v6Key := do("status").Interfaces[1].PublicKey
	server(filepath.Join(bin, "wg"), "set", "wgserver", "peer", v6Key, "allowed-ips", "fd77::2/128")
	peer := fmt.Sprintf("[Peer]\nPublicKey = %s\nAllowedIPs = fd77::1/128\nEndpoint =\n", public)
	operation(Request{Action: "peer-set", Name: "wg1", Config: peer})
	operation(Request{Action: "target", Name: "wg1", Target: "fd77::1"})
	preview := second("preview")
	operation(Request{Action: "up", Name: "wg1", Token: preview.Token})
	passive := do("status").Interfaces[1]
	if !passive.Up || passive.ListenPort == 0 || passive.Config.Port != 0 || passive.Config.Peers[0].Endpoint != "" ||
		passive.Peers[0].State != "never" || !strings.HasSuffix(command("wg", "show", "wg1", "endpoints"), "(none)") {
		t.Fatal("passive peer acquired a fixed endpoint, port or handshake")
	}
	server(filepath.Join(bin, "wg"), "set", "wgserver", "peer", v6Key, "endpoint", fmt.Sprintf("198.18.0.1:%d", passive.ListenPort))
	server("ping6", "-c", "2", "-W", "3", "fd77::2")
	second("test")
	if p := do("status").Interfaces[1]; p.Peers[0].State != "recent" || p.Peers[0].RX == 0 || p.Peers[0].TX == 0 ||
		p.Config.Port != 0 || p.Config.Peers[0].Endpoint != "" {
		t.Fatal("passive peer handshake, counters or saved profile mismatch")
	}
	t.Log("blank Endpoint and ListenPort, kernel UDP port, inbound handshake and bidirectional transfer verified")
	do("test")
	second("down")
	operation(Request{Action: "peer-remove", Name: "wg1", Peer: public})
	operation(Request{Action: "remove", Name: "wg1", Confirm: "PURGE"})
	if command("ip6tables", "-S") != initialIPv6 {
		t.Fatal("IPv6 firewall leak")
	}
	t.Log("concurrent IPv4 and IPv6 tunnels, fresh keys, peer editing and scoped cleanup verified")
	preview = do("preview")
	do("doctor")
	operation(Request{Action: "up", Name: "wg0", Token: preview.Token})
	failed(Request{Action: "test", Name: "wg0", Target: "10.77.0.1:9"})
	if s := now(); s.Service.Result != "unreachable" || s.Peers[0].State != "recent" {
		t.Fatal("closed service and absent handshake conflated")
	}
	if s := now(); !s.Enabled || !s.Up || s.Service.Target != "10.77.0.1:9" || s.Config.Target != "10.77.0.1" {
		t.Fatal("on-demand probe changed the active or stored profile")
	}
	do("test")
	t.Log("unreachable TCP service with a valid handshake correctly distinguished")
	apply("restart")
	up(true)
	do("down")
	do("down")
	for i := 0; i < 2; i++ {
		m = managerForBoot(time.Now())
		up(true)
		do("test")
		server("ping", "-c", "1", "-W", "2", "10.77.0.2")
		if i == 0 {
			m.tick(false, time.Now())
			up(false)
		}
	}
	command("ip", "link", "del", "wg0")
	m.tick(true, time.Now())
	up(true)
	command("ip", "route", "del", "10.77.0.1/32", "dev", "wg0")
	m.tick(true, time.Now().Add(40*time.Second))
	if !strings.Contains(command("ip", "route", "get", "10.77.0.1"), "dev wg0") {
		t.Fatal("lost route did not recover")
	}
	j, err := m.readJournal("wg0")
	if err != nil || j == nil {
		t.Fatal("missing ownership data")
	}
	filter, _ := chains(j)
	command("iptables", "-D", "FORWARD", "-i", "wg0", "-j", filter)
	m.tick(true, time.Now().Add(80*time.Second))
	do("test")
	do("doctor")
	command("wg", "set", "wg0", "peer", public, "allowed-ips", "10.77.0.4/32")
	m.tick(true, time.Now().Add(120*time.Second))
	do("test")
	command("ip", "link", "set", "dev", "wg0", "mtu", "1300")
	m.tick(true, time.Now().Add(160*time.Second))
	do("test")
	if !strings.Contains(command("ip", "link", "show", "wg0"), "mtu 1392") {
		t.Fatal("MTU drift did not recover")
	}
	t.Log("recovered missing route, transit guard, peer AllowedIPs and MTU")
	do("disable")
	do("disable")
	m.tick(false, time.Now())
	m = managerForBoot(time.Now())
	up(false)
	t.Log("two simulated package boots, link recovery and disable verified")
	apply("up")
	backup := do("backup")
	edit := Request{Action: "edit", Name: "wg0", Config: strings.Replace(do("export").Text, "1392", "1380", 1), Target: "10.77.0.1"}
	operation(edit)
	run := m.run
	m.run = func(stdin []byte, program string, args ...string) (string, error) {
		if program == "ip" && strings.Contains(strings.Join(args, " "), "mtu 1380") {
			return "", errors.New("injected MTU failure")
		}
		return run(stdin, program, args...)
	}
	ticket := do("preview")
	failed(Request{Action: "up", Name: "wg0", Token: ticket.Token})
	m.run = run
	up(false)
	if s := now(); s.Config.MTU != 1380 || s.Draft || command("iptables", "-S") != initialFW {
		t.Fatal("failed setup should clean its own link and keep the selected configuration")
	}
	apply("up")
	if !strings.Contains(command("ip", "link", "show", "wg0"), "mtu 1380") {
		t.Fatal("retry did not use the newly selected MTU")
	}
	operation(Request{Action: "restore", Name: "wg0", ID: backup.ID})
	apply("restart")
	do("test")
	checkForward("0")
	// A second address on the very same peer can reach the NAS, but must
	// not inherit the first address's permission to traverse the gateway.
	server("ip", "addr", "add", "10.77.0.9/32", "dev", "wgserver")
	command("ip", "-n", "home", "route", "add", "10.77.0.9/32", "via", "192.168.54.1")
	// A LAN whose ingress forwarding was disabled must not acquire a path
	// to an unrelated network. Count outbound requests independently of replies.
	command("ip", "-n", "home", "route", "add", "198.18.0.2/32", "via", "192.168.54.1")
	lanTransit := func(want bool) {
		t.Helper()
		watch := []string{"FORWARD", "-i", "eth0", "-o", "client", "-d", "198.18.0.2", "-j", "ACCEPT"}
		command("iptables", append([]string{"-A"}, watch...)...)
		_, _ = m.cmd("ip", "netns", "exec", "home", "ping", "-c", "1", "-W", "1", "198.18.0.2")
		observed := command("iptables", "-n", "-v", "-x", "-L", "FORWARD")
		command("iptables", append([]string{"-D"}, watch...)...)
		for _, line := range strings.Split(observed, "\n") {
			f := strings.Fields(line)
			if len(f) >= 9 && f[2] == "ACCEPT" && f[5] == "eth0" && f[6] == "client" {
				if (f[0] != "0") != want {
					t.Fatalf("unexpected LAN transit to unrelated interface: %s", line)
				}
				return
			}
		}
		t.Fatal("missing LAN transit counter")
	}
	expanded := strings.Replace(do("export").Text, "10.77.0.1/32", "10.77.0.1/32, 10.77.0.9/32", 1)
	operation(Request{Action: "edit", Name: "wg0", Config: expanded, Target: "10.77.0.1"})
	gateway := &Gateway{LAN: "eth0", Source: netip.MustParsePrefix("10.77.0.1/32"), Network: netip.MustParsePrefix("192.168.54.0/24"), NAT: true}
	unassigned := *gateway
	unassigned.Network = netip.MustParsePrefix("192.168.55.0/24")
	command("ip", "route", "add", unassigned.Network.String(), "dev", "eth0")
	operation(Request{Action: "gateway", Name: "wg0", Gateway: &unassigned})
	failed(Request{Action: "preview", Name: "wg0"})
	command("ip", "route", "del", unassigned.Network.String(), "dev", "eth0")
	operation(Request{Action: "gateway", Name: "wg0", Gateway: gateway})
	failed(Request{Action: "up", Name: "wg0", Token: do("preview").Token})
	checkForward("0")
	if readValue(forwardPath("ipv4", "eth0")) != "0" {
		t.Fatal("enabled forwarding without explicit consent")
	}
	do("test")
	gateway.Forward = true
	operation(Request{Action: "gateway", Name: "wg0", Gateway: gateway})
	apply("up")
	do("test")
	server("ping", "-c", "2", "-W", "3", "192.168.54.2")
	server("ping", "-c", "1", "-W", "3", "-I", "10.77.0.9", "10.77.0.2")
	command("iptables", "-P", "FORWARD", "ACCEPT")
	if _, err := m.cmd("ip", "netns", "exec", "server", "ping", "-I", "10.77.0.9", "-c", "1", "-W", "1", "192.168.54.2"); err == nil {
		t.Fatal("gateway forwarded an out-of-scope source")
	}
	command("iptables", "-P", "FORWARD", "DROP")
	t.Log("gateway required consent, authorized source reached LAN and second source reached only NAS")
	checkForward("0")
	if readValue(forwardPath("ipv4", "eth0")) != "1" {
		t.Fatal("missing LAN forwarding")
	}
	lanTransit(false)
	otherGW := *gateway
	otherGW.Source = netip.MustParsePrefix("10.78.0.1/32")
	other := strings.ReplaceAll(cfg, "10.77.", "10.78.")
	operation(Request{Action: "new", Name: "wg1", Config: strings.Replace(other, "PrivateKey = "+key+"\n", "", 1),
		Target: "10.78.0.1", Gateway: &otherGW})
	operation(Request{Action: "up", Name: "wg1", Token: second("preview").Token})
	server("ping", "-c", "1", "-W", "3", "192.168.54.2")
	do("down")
	if readValue(forwardPath("ipv4", "eth0")) != "1" {
		t.Fatal("first gateway took forwarding away from another gateway")
	}
	lanTransit(false)
	second("down")
	operation(Request{Action: "remove", Name: "wg1", Confirm: "PURGE"})
	if readValue(forwardPath("ipv4", "eth0")) != "0" {
		t.Fatal("leaked per-link forwarding")
	}
	if command("iptables", "-S") != initialFW {
		t.Fatal("foreign firewall changed")
	}
	if err = os.WriteFile("/proc/sys/net/ipv4/ip_forward", []byte("1\n"), 0); err != nil {
		t.Fatal(err)
	}
	apply("up")
	do("test")
	server("ping", "-c", "1", "-W", "3", "192.168.54.2")
	lanTransit(true)
	t.Log("shared LAN guard confined new forwarding and preserved pre-existing forwarding")
	do("down")
	checkForward("1")
	operation(Request{Action: "endpoint", Name: "wg0"})
	apply("up")
	do("test")
	if readValue(forwardPath("ipv4", "wg0")) != "0" || command("iptables", "-t", "nat", "-S") != initialNAT {
		t.Fatal("endpoint forwarding or NAT active")
	}
	command("iptables", "-P", "FORWARD", "ACCEPT")
	if _, err = m.cmd("ip", "netns", "exec", "server", "ping", "-c", "1", "-W", "1", "192.168.54.2"); err == nil {
		t.Fatal("endpoint forwarded to the LAN")
	}
	command("iptables", "-P", "FORWARD", "DROP")
	do("down")
	checkForward("1")
	if command("iptables", "-S") != initialFW {
		t.Fatal("endpoint firewall leak")
	}
	t.Log("scoped gateway and NAT, LAN reachability and forwarding originally 0 and 1 verified")
	apply("up")
	owned, err := m.readJournal("wg0")
	if err != nil || owned == nil {
		t.Fatal("missing replacement fixture")
	}
	operation(Request{Action: "watchdog", Name: "wg0", Minutes: &minutes})
	command("ip", "link", "del", "wg0")
	command("ip", "link", "add", "wg0", "type", "wireguard")
	command("ip", "link", "set", "wg0", "up")
	command("wg", "set", "wg0", "listen-port", "50123", "peer", public, "allowed-ips", "10.77.0.1/32")
	m.checkWatches(time.Now())
	m.checkWatches(time.Now().Add(3 * time.Minute))
	if command("wg", "show", "wg0", "listen-port") != "50123" {
		t.Fatal("watchdog changed a same-name replacement")
	}
	failed(Request{Action: "down", Name: "wg0"})
	command("ip", "link", "show", "wg0")
	if command("iptables", "-S") != initialFW {
		t.Fatal("replacement inherited old transit guard")
	}
	if err = deleteLink(owned.Index); err != nil {
		t.Fatal(err)
	}
	command("ip", "link", "show", "wg0")
	command("ip", "link", "del", "wg0")
	do("down")
	if command("iptables", "-S") != initialFW {
		t.Fatal("stale ownership left firewall state")
	}
	t.Log("same-name replacement protected by kernel interface index")
	apply("up")
	command("ip", "link", "set", "wg0", "down")
	command("ip", "link", "set", "wg0", "name", "renamed0")
	command("ip", "link", "add", "wg0", "type", "wireguard")
	failed(Request{Action: "down", Name: "wg0"})
	command("ip", "link", "show", "wg0")
	if _, err := m.cmd("ip", "link", "show", "renamed0"); err == nil {
		t.Fatal("renamed tunnel escaped cleanup")
	}
	command("ip", "link", "del", "wg0")
	if command("iptables", "-S") != initialFW {
		t.Fatal("renamed tunnel left a stale forwarding rule")
	}
	t.Log("renamed managed device removed without touching its same-name replacement")
	status, _ := json.Marshal(do("status"))
	for _, secret := range []string{key, psk} {
		for _, text := range []string{string(status), do("export").Text, do("logs").Text, readValue(filepath.Join(s.dir, "wg0.sealed"))} {
			if strings.Contains(text, secret) {
				t.Fatal("secret disclosure")
			}
		}
	}
	if command("ip", "route", "show", "table", "main") != initial {
		t.Fatal("route leak")
	}
	failed(Request{Action: "remove", Name: "wg0"})
	operation(Request{Action: "remove", Name: "wg0", Confirm: "PURGE"})
	if len(do("status").Interfaces) != 0 {
		t.Fatal("profile not removed")
	}
	// Verify the packaged upstream wg-quick path as well as the managed netlink path.
	quick := filepath.Join(dir, "quick0.conf")
	script := filepath.Join(bin, "wg-quick")
	reject := func(action string) {
		t.Helper()
		if _, err := m.cmd(script, action, quick); err == nil {
			t.Fatalf("wg-quick accepted unsafe %s", action)
		}
	}
	for _, raw := range []string{
		strings.Replace(cfg, "[Interface]", "[Interface]\nPostUp = false", 1),
		strings.Replace(cfg, "10.77.0.1/32", "0.0.0.0/0", 1),
		strings.Replace(cfg, "10.77.0.1/32", "192.168.54.0/24", 1),
	} {
		if err = atomicFile(quick, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		reject("up")
	}
	if err = atomicFile(quick, []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
	reject("up")
	if err = os.Chmod(quick, 0600); err != nil {
		t.Fatal(err)
	}
	if stripped := command(script, "strip", quick); strings.Contains(stripped, key) || strings.Contains(stripped, psk) ||
		!strings.Contains(stripped, public) {
		t.Fatal("wg-quick redaction failed")
	}
	command("ip", "link", "add", "quick0", "type", "wireguard")
	reject("up")
	reject("down")
	command("ip", "link", "del", "quick0")
	command(script, "up", quick)
	command(script, "up", quick)
	command("ping", "-c", "1", "-W", "3", "10.77.0.1")
	rules := command("iptables", "-S")
	if !strings.Contains(rules, "-i quick0 -j SWF") || !strings.Contains(rules, "-o quick0 -j SWF") ||
		verifyNoManualTunnels() == nil {
		t.Fatal("manual tunnel missing guards or revocation interlock")
	}
	if readValue(forwardPath("ipv4", "quick0")) != "0" {
		t.Fatal("manual endpoint forwarding enabled")
	}
	if err = atomicFile(quick, []byte(strings.Replace(cfg, "1392", "1340", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	reject("up")
	if err = os.Remove(quick); err != nil {
		t.Fatal(err)
	}
	command(script, "down", "quick0")
	command(script, "down", quick)
	manual := strings.Replace(cfg, "MTU = 1392", "Table = off", 1)
	if err = atomicFile(quick, []byte(manual), 0600); err != nil {
		t.Fatal(err)
	}
	command(script, "up", quick)
	if command("ip", "route", "show", "dev", "quick0") != "" {
		t.Fatal("manual Table=off installed a route")
	}
	command("ping", "-I", "quick0", "-c", "1", "-W", "3", "10.77.0.1")
	command(script, "down", quick)
	checkForward("1")
	if command("ip", "route", "show", "table", "main") != initial || command("iptables", "-S") != initialFW ||
		verifyNoManualTunnels() != nil {
		t.Fatal("manual tunnel left runtime state")
	}
	t.Log("kernel-only wg-quick, repeat up/down, ownership, input restrictions, encryption and redaction verified")
}
