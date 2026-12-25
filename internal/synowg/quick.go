package synowg

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// QuickGuard is for the packaged Linux wg-quick script, run manually by root.
// This is not a socket action. The managed service never invokes wg-quick.
func QuickGuard(args []string, input io.Reader) (string, error) {
	if err := verifiedSelf(); err != nil {
		return "", err
	}
	if len(args) < 2 || !validName(args[1]) {
		return "", errors.New("invalid wg-quick arguments")
	}
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	m := manager{run: commands(filepath.Dir(self))}
	op, name := args[0], args[1]
	if op == "delete" && len(args) == 4 {
		index, err := strconv.Atoi(args[2])
		owner := args[3]
		if err != nil || index <= 0 || !strings.HasPrefix(owner, "wg-quick-") || len(owner) != 45 {
			return "", errors.New("invalid wg-quick ownership")
		}
		l, err := m.verifyLink(name, &journal{Index: index, Alias: owner})
		if err != nil || l.index == 0 {
			return "", err
		}
		return "", deleteLink(l.index)
	}
	if len(args) != 2 {
		return "", errors.New("unexpected wg-quick arguments")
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
	switch op {
	case "strip":
		return c.Text(false, true), nil
	case "check":
		if len(c.Peers) == 0 {
			return "", errors.New("wg-quick requires a peer")
		}
		_, err = m.routes(c, "")
		return "", err
	case "endpoints":
		return "", m.checkEndpoints(name, c)
	default:
		return "", errors.New("unknown wg-quick operation")
	}
}
