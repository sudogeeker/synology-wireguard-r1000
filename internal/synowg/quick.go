package synowg

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

const quickDir = "/run/synowg-quick"

// The script holds a lock on this directory for the full up or down operation.
// Manual tunnels have a separate journal and never participate in automatic boot.
func verifyNoManualTunnels() error {
	lock, err := os.OpenFile(quickDir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return errors.New("a manual wg-quick operation is in progress")
	}
	list, err := names(quickDir, ".json")
	if err == nil && len(list) > 0 {
		return fmt.Errorf("run wg-quick down %s before revoking the helper", list[0])
	}
	return err
}

// QuickGuard is available only to the local root CLI. Share validation, temporary
// interface setup, ownership and transit guards with the managed service.
func QuickGuard(args []string, input io.Reader) (string, error) {
	if err := verifiedSelf(); err != nil {
		return "", err
	}
	if len(args) != 2 || !validName(args[1]) {
		return "", errors.New("invalid wg-quick arguments")
	}
	if err := privateDir(quickDir); err != nil {
		return "", err
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	m := newManager(&store{run: quickDir}, filepath.Dir(self), nil)
	op, name := args[0], args[1]
	j, err := m.readJournal(name)
	if err != nil {
		return "", err
	}
	if op == "delete" {
		return "", m.drop(name, j)
	}
	raw, err := io.ReadAll(io.LimitReader(input, maxConfig+1))
	if err != nil {
		return "", errors.New("cannot read wg-quick configuration")
	}
	defer clear(raw)
	c, err := Parse(string(raw))
	if err != nil {
		return "", err
	}
	if err = c.Validate(name); err != nil {
		return "", err
	}
	if op == "strip" {
		return c.Text(false, true), nil
	}
	if op != "prepare" && op != "finish" || len(c.Peers) == 0 {
		return "", errors.New("invalid wg-quick operation or missing peer")
	}
	if Installed() || exists("/etc.defaults/synoinfo.conf") {
		if _, err = m.platform(); err != nil {
			return "", err
		}
		r, e := Call(Request{Action: "status"}, nil)
		if e != nil || !r.OK || !r.Active || !r.Module {
			return "", errors.New("run synowg preflight before manual setup")
		}
		if exists(filepath.Join(dataDir, name+".sealed")) {
			return "", errors.New("use synowg for a managed profile")
		}
	} else {
		// Standalone Linux systems use kernel-managed iptables dependencies.
		m.firewall = func(v6 bool, g *Gateway) error {
			if err := m.iptables(v6, "filter", "-S"); err != nil {
				return m.dsmFirewall(v6, g)
			}
			return nil
		}
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(raw))
	if j != nil {
		if j.QuickDigest != digest || op == "prepare" && !j.Complete {
			return "", errors.New("run wg-quick down before changing a manual tunnel")
		}
		l, err := m.verifyLink(name, j)
		if err != nil || !l.up {
			return "", errors.New("manual interface changed, run wg-quick down")
		}
		// The upstream script derives MTU from the endpoint route when omitted.
		if !c.explicitMTU {
			device, err := net.InterfaceByName(name)
			if err != nil {
				return "", err
			}
			c.MTU = device.MTU
		}
		if err = m.verifyNetwork(name, j, c); err != nil {
			return "", err
		}
		if !j.Complete {
			j.Complete = true
			if err = m.writeJournal(name, j); err != nil {
				return "", err
			}
		}
		return "active", nil
	}
	if op != "prepare" {
		return "", errors.New("missing manual tunnel record")
	}
	if _, err = m.routes(c, ""); err != nil {
		return "", err
	}
	j = &journal{Alias: "synowg-" + nonce(), QuickDigest: digest}
	if err = m.create(name, j, c); err == nil {
		if l, check := m.verifyLink(name, j); check != nil || l.index == 0 {
			err = errors.New("manual interface disappeared or changed ownership")
		} else {
			err = m.installFirewall(name, c, j)
		}
	}
	if err != nil {
		if j.Index != 0 {
			err = errors.Join(err, m.drop(name, j))
		}
		return "", err
	}
	return "created", nil
}
