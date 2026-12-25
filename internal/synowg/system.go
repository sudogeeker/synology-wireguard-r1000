package synowg

import (
	"bytes"
	"context"
	"debug/elf"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	systemPath    = "/usr/sbin:/usr/bin:/sbin:/bin:/usr/syno/sbin:/usr/syno/bin"
	moduleVersion = "1.0.20220627"
	vermagic      = "4.4.302+ SMP mod_unload"
)

type command func(stdin []byte, tool string, args ...string) (string, error)

func commands(bin string) command {
	return func(stdin []byte, tool string, args ...string) (string, error) {
		exe := tool
		if tool == "wg" {
			exe = filepath.Join(bin, "wg")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Env = []string{"PATH=" + systemPath, "LANG=C", "LC_ALL=C", "WG_ENDPOINT_RESOLUTION_RETRIES=1"}
		cmd.Stdin = bytes.NewReader(stdin)
		// Ignore stderr from tools that might echo a rejected key or input line.
		out, err := cmd.Output()
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s timed out", tool)
		}
		if err != nil {
			return "", fmt.Errorf("%s: %w", tool, err)
		}
		return strings.TrimSpace(string(out)), nil
	}
}

func (m *manager) cmd(tool string, args ...string) (string, error) {
	return m.run(nil, tool, args...)
}

func (m *manager) public(key string) (string, error) {
	value, err := m.run([]byte(key+"\n"), "wg", "pubkey")
	if err != nil || !validKey(value) {
		return "", errors.New("wg could not derive a public key")
	}
	return value, nil
}

func readValue(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}

func fields(data string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(data, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(key)] = strings.Trim(strings.TrimSpace(value), "\"'")
		}
	}
	return out
}

func target(unique, version, arch, kernel string) (string, error) {
	if unique != "synology_r1000_723+" && unique != "synology_r1000_ds723+" {
		return "", errors.New("requires DS723+ r1000, check DSM model and platform")
	}
	v := fields(version)
	product := v["productversion"]
	build, err := strconv.Atoi(v["buildnumber"])
	if err != nil || build < 90074 || (product != "7.4" && !strings.HasPrefix(product, "7.4.")) {
		return "", errors.New("unsupported DSM release, requires DSM 7.4 build 90074 or newer in the 7.4 series")
	}
	if arch != "x86_64" || kernel != "4.4.302+" {
		return "", errors.New("kernel ABI mismatch, requires x86_64 4.4.302+")
	}
	return fmt.Sprintf("%s-%d-%s %s %s", product, build, v["smallfixnumber"], arch, kernel), nil
}

// PlatformIdentity is the read-only part of preflight. The unprivileged CGI
// can report a target mismatch before any administrator authorization.
func PlatformIdentity() (string, error) {
	info := fields(readValue("/etc.defaults/synoinfo.conf"))
	arch, err := commands("")(nil, "uname", "-m")
	if err != nil {
		return "", err
	}
	return target(info["unique"], readValue("/etc.defaults/VERSION"), arch, readValue("/proc/sys/kernel/osrelease"))
}

func modinfo(data []byte) (map[string]string, error) {
	f, err := elf.NewFile(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("invalid module ELF")
	}
	defer f.Close()
	s := f.Section(".modinfo")
	if s == nil || f.Machine != elf.EM_X86_64 || f.Class != elf.ELFCLASS64 || f.Type != elf.ET_REL {
		return nil, errors.New("incompatible kernel module architecture")
	}
	raw, err := s.Data()
	if err != nil {
		return nil, errors.New("cannot read module metadata")
	}
	return fields(strings.ReplaceAll(string(raw), "\x00", "\n")), nil
}

func modulePresent(name string) bool {
	info, err := os.Stat("/sys/module/" + name)
	return err == nil && info.IsDir()
}

// A version string alone cannot distinguish a stock build from the patched module.
// The boot-local owner is checked separately before any unload.
func (m *manager) moduleMatches() bool {
	return m.sourceVersion != "" &&
		readValue("/sys/module/wireguard/version") == moduleVersion &&
		readValue("/sys/module/wireguard/srcversion") == m.sourceVersion &&
		exists("/sys/module/wireguard/parameters/synowg_owner")
}

func (m *manager) dependency(name string) error {
	if modulePresent(name) {
		return nil
	}
	if _, err := m.cmd("modprobe", name); err == nil && modulePresent(name) {
		return nil
	}
	// DSM may ship a flat /lib/modules tree without a usable modules.dep.
	if _, err := m.cmd("insmod", "/lib/modules/"+name+".ko"); err != nil && !modulePresent(name) {
		return fmt.Errorf("missing kernel dependency %s: %w", name, err)
	}
	if !modulePresent(name) {
		return fmt.Errorf("kernel dependency %s unavailable", name)
	}
	return nil
}

func (m *manager) loadModule() (bool, error) {
	path := filepath.Join(m.bin, "wireguard.ko")
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(raw, m.expectedModule) {
		return false, errors.New("installed module integrity check failed, restore the verified helper")
	}
	meta, err := modinfo(raw)
	if err != nil {
		return false, err
	}
	if meta["vermagic"] != vermagic || meta["version"] != moduleVersion || meta["srcversion"] == "" {
		return false, errors.New("module vermagic, version or srcversion mismatch")
	}
	m.sourceVersion = meta["srcversion"]
	if modulePresent("wireguard") {
		if !m.moduleMatches() {
			return false, errors.New("another WireGuard build is already loaded, check version and srcversion")
		}
		return false, nil
	}
	for _, dep := range []string{"ipv6", "udp_tunnel", "ip6_udp_tunnel"} {
		if err = m.dependency(dep); err != nil {
			return false, err
		}
	}
	marker := filepath.Join(m.store.run, "module")
	owner := nonce()
	if err = atomicFile(marker, []byte(owner), 0600); err != nil {
		return false, err
	}
	if _, err = m.cmd("insmod", path, "synowg_owner="+owner); err != nil {
		_ = m.unloadOwned()
		return false, fmt.Errorf("wireguard.ko rejected by kernel: %w, check DSM kernel log and ABI", err)
	}
	if !m.moduleMatches() || readValue("/sys/module/wireguard/parameters/synowg_owner") != owner {
		return false, errors.Join(errors.New("wireguard.ko identity mismatch after insmod"), m.unloadOwned())
	}
	return true, nil
}

// The ownership marker is boot-local. Never force removal or touch shared dependencies.
func (m *manager) unloadOwned() error {
	marker := filepath.Join(m.store.run, "module")
	owner := readValue(marker)
	if len(owner) != 24 || owner != readValue("/sys/module/wireguard/parameters/synowg_owner") {
		return removeFile(marker)
	}
	all, err := m.cmd("wg", "show", "interfaces")
	if err != nil || all != "" || readValue("/sys/module/wireguard/refcnt") != "0" ||
		readValue("/sys/module/wireguard/version") != moduleVersion {
		return removeFile(marker)
	}
	if _, err = m.cmd("rmmod", "wireguard"); err != nil {
		return err
	}
	return removeFile(marker)
}

func (m *manager) preflight() error {
	m.ready = false
	if err := m.store.space(); err != nil {
		return err
	}
	id, err := m.platform()
	if err != nil {
		return err
	}
	loaded, err := m.module()
	if err != nil {
		return err
	}
	if err = m.probeInterface(); err != nil {
		if loaded {
			err = errors.Join(err, m.unloadOwned())
		}
		return err
	}
	m.system = id
	m.ready = true
	return nil
}

type link struct {
	index int
	alias string
	kind  string
	up    bool
}

func (m *manager) link(name string) (link, error) {
	intf, err := net.InterfaceByName(name)
	if err != nil {
		if _, e := os.Stat("/sys/class/net/" + name); os.IsNotExist(e) {
			return link{}, nil
		}
		return link{}, errors.New("cannot verify network interface")
	}
	base := "/sys/class/net/" + name
	kind := fields(readValue(base + "/uevent"))["DEVTYPE"]
	if kind == "" {
		details, err := m.cmd("ip", "-d", "-o", "link", "show", "dev", name)
		if err != nil {
			return link{}, err
		}
		if slices.Contains(strings.Fields(details), "wireguard") {
			kind = "wireguard"
		} else {
			kind = "other"
		}
	}
	return link{index: intf.Index, alias: readValue(base + "/ifalias"), kind: kind, up: intf.Flags&net.FlagUp != 0}, nil
}

func (m *manager) verifyLink(name string, j *journal) (link, error) {
	l, err := m.link(name)
	if err != nil || l.index == 0 {
		return l, err
	}
	if l.kind != "wireguard" || j == nil || j.Alias == "" || l.alias != j.Alias || l.index != j.Index {
		return l, errors.New("interface belongs to another owner, refusing to change it")
	}
	if _, err = m.cmd("wg", "show", name, "public-key"); err != nil {
		return l, errors.New("kernel WireGuard query failed")
	}
	return l, nil
}

// ip link add is exclusive. Configure a random temporary device before claiming a user-visible name.
func (m *manager) create(name string, j *journal, c *Config) (err error) {
	tmp := "swg" + nonce()[:11]
	if _, err = m.cmd("ip", "link", "add", "dev", tmp, "type", "wireguard"); err != nil {
		return fmt.Errorf("native WireGuard link creation failed: %w", err)
	}
	device, err := net.InterfaceByName(tmp)
	if err != nil {
		return errors.New("temporary interface disappeared")
	}
	j.Index = device.Index
	recorded := false
	defer func() {
		if err == nil {
			return
		}
		check, e := net.InterfaceByName(tmp)
		if e == nil && check.Index == j.Index {
			if cleanup := deleteLink(j.Index); cleanup != nil {
				err = errors.Join(err, cleanup)
			} else if recorded {
				err = errors.Join(err, removeFile(m.journalPath(name)))
			}
		}
	}()
	l, err := m.link(tmp)
	if err != nil || l.index != j.Index || l.kind != "wireguard" {
		return errors.New("unexpected kernel interface type")
	}
	if _, err = m.cmd("ip", "link", "set", "dev", tmp, "alias", j.Alias); err != nil {
		return err
	}
	if _, err = m.verifyLink(tmp, j); err != nil {
		return err
	}
	if err = m.writeJournal(name, j); err != nil {
		return err
	}
	recorded = true
	// Write secrets only to the verified, randomly named device. A competing
	// creator of the public name will merely make the final rename fail.
	if c != nil {
		if err = m.configureDevice(tmp, c); err != nil {
			return err
		}
	}
	_, err = m.cmd("ip", "link", "set", "dev", tmp, "name", name)
	return err
}

func (m *manager) probeInterface() error {
	name := "swp" + nonce()[:11]
	j := &journal{Alias: "synowg-" + nonce()}
	if err := m.create(name, j, nil); err != nil {
		return errors.Join(err, m.drop(name, j))
	}
	l, err := m.verifyLink(name, j)
	if err == nil && l.index == 0 {
		err = errors.New("probe interface missing")
	}
	return errors.Join(err, m.drop(name, j))
}

func (m *manager) serviceProbe(name string, c *Config) error {
	ip, port, _, err := c.probeTarget()
	if err != nil {
		return err
	}
	if port == 0 {
		exe := "ping"
		if ip.Is6() {
			exe = "ping6"
		}
		_, err = m.cmd(exe, "-I", name, "-c", "1", "-W", "3", ip.String())
		return err
	}
	d := net.Dialer{Timeout: 4 * time.Second}
	d.Control = func(network, address string, conn syscall.RawConn) error {
		var inner error
		e := conn.Control(func(fd uintptr) {
			inner = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, name)
		})
		return errors.Join(e, inner)
	}
	conn, err := d.Dial("tcp", netip.AddrPortFrom(ip, port).String())
	if err != nil {
		return errors.New("tunnel TCP service unreachable")
	}
	return conn.Close()
}
