package synowg

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
)

const (
	dataDir     = "/usr/local/etc/synowg"
	runtimeDir  = "/run/synowg"
	installDir  = "/usr/local/libexec/synowg"
	controlPath = runtimeDir + "/local.sock"
)

type Settings struct {
	Text    string
	Target  string
	Gateway *Gateway
}

func settings(c *Config) Settings {
	return Settings{Text: c.Text(true, false), Target: c.Target, Gateway: c.Gateway}
}

func (s Settings) config(name string) (*Config, error) {
	c, err := Parse(s.Text)
	if err != nil {
		return nil, err
	}
	c.Target, c.Gateway = s.Target, s.Gateway
	if err = c.Validate(name); err != nil {
		return nil, err
	}
	return c, nil
}

type snapshot struct {
	ID       string
	Settings Settings
}

// A single authenticated record is the atomic unit of configuration, rollback and boot policy.
type profile struct {
	Revision  string
	Current   Settings
	Draft     *Settings
	Previous  *Settings
	Verified  bool
	Enabled   bool
	BootGrant string
	Backups   []snapshot
	// The sealed record commits a trial even if the helper exits before journal cleanup.
	ConfirmedAlias string
}

func (p *profile) candidate() Settings {
	if p.Draft != nil {
		return *p.Draft
	}
	return p.Current
}

type store struct {
	dir, run string
	seal     cipher.AEAD
	grant    string
}

func privateDir(path string) error {
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("unsafe directory owner or permissions")
	}
	return nil
}

func secureRead(path string, limit int64) ([]byte, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > limit ||
		info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return nil, errors.New("unsafe file type, size, ownership or mode")
	}
	return io.ReadAll(io.LimitReader(file, limit))
}

func atomicFile(path string, data []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	file, err := os.CreateTemp(dir, ".new-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err == nil {
		err = file.Chmod(mode)
	}
	if err == nil {
		err = file.Sync()
	}
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	parent, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err = os.Rename(file.Name(), path); err != nil {
		return err
	}
	return parent.Sync()
}

func removeFile(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func nonce() string {
	var data [12]byte
	rand.Read(data[:])
	return hex.EncodeToString(data[:])
}

func openStore(dir, run string) (*store, error) {
	for _, d := range []string{dir, run} {
		if err := privateDir(d); err != nil {
			return nil, err
		}
	}
	keyPath := filepath.Join(dir, "master.key")
	key, err := secureRead(keyPath, 32)
	if os.IsNotExist(err) {
		prior, check := filepath.Glob(filepath.Join(dir, "*.sealed"))
		if check != nil || len(prior) > 0 {
			return nil, errors.New("storage key missing, recover the original key")
		}
		key = make([]byte, 32)
		rand.Read(key)
		err = atomicFile(keyPath, key, 0600)
	}
	if err != nil || len(key) != 32 {
		return nil, errors.New("invalid storage key or permissions")
	}
	block, err := aes.NewCipher(key)
	clear(key)
	if err != nil {
		return nil, err
	}
	seal, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	return &store{dir: dir, run: run, seal: seal}, nil
}

func (s *store) load(name string) (*profile, error) {
	if !validName(name) {
		return nil, errors.New("invalid interface name")
	}
	data, err := secureRead(filepath.Join(s.dir, name+".sealed"), 2<<20)
	if err != nil {
		return nil, err
	}
	plain, err := s.seal.Open(nil, nil, data, []byte("SynoWG/v1/"+name))
	if err != nil {
		return nil, errors.New("profile authentication failed")
	}
	defer clear(plain)
	var p profile
	if json.Unmarshal(plain, &p) != nil {
		return nil, errors.New("profile decoding failed")
	}
	if _, err = p.Current.config(name); err != nil {
		return nil, err
	}
	if p.Enabled && !p.Verified {
		return nil, errors.New("unverified boot profile")
	}
	// Revocation destroys the installation's grant, while preserving encrypted keys.
	// A later manual authorization cannot implicitly revive an old startup decision.
	p.Enabled = p.Enabled && p.BootGrant == s.grant
	return &p, nil
}

func (s *store) save(name string, p *profile) error {
	if _, err := p.Current.config(name); err != nil {
		return err
	}
	if p.Draft != nil {
		if _, err := p.Draft.config(name); err != nil {
			return err
		}
	}
	if p.Enabled && !p.Verified {
		return errors.New("manual verification is required")
	}
	if p.Enabled {
		p.BootGrant = s.grant
	} else {
		p.BootGrant = ""
	}
	p.Revision = nonce()
	plain, err := json.Marshal(p)
	if err != nil {
		return err
	}
	defer clear(plain)
	sealed := s.seal.Seal(nil, nil, plain, []byte("SynoWG/v1/"+name))
	if len(sealed) > 2<<20 {
		return errors.New("sealed profile too large")
	}
	return atomicFile(filepath.Join(s.dir, name+".sealed"), sealed, 0600)
}

func names(dir, ext string) ([]string, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var list []string
	for _, file := range files {
		if name, ok := strings.CutSuffix(file.Name(), ext); ok && validName(name) {
			list = append(list, name)
		}
	}
	sort.Strings(list)
	return list, nil
}

func (s *store) space() error {
	var stats syscall.Statfs_t
	if err := syscall.Statfs(s.dir, &stats); err != nil {
		return err
	}
	if stats.Bavail*uint64(stats.Bsize) < 8<<20 {
		return errors.New("insufficient storage, free at least 8 MiB")
	}
	return nil
}

func (s *store) logPath() string { return filepath.Join(s.dir, "events.log") }

// Only fixed event identifiers, validated interface names and outcomes enter the audit log.
func (s *store) event(name, action string, ok bool) {
	if !validName(name) {
		name = "-"
	}
	path := s.logPath()
	if st, err := os.Stat(path); err == nil && st.Size() >= 128<<10 {
		if os.Rename(path, path+".1") != nil {
			return
		}
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	outcome := "failed"
	if ok {
		outcome = "ok"
	}
	fmt.Fprintf(f, "%s %s %s %s\n", time.Now().UTC().Format(time.RFC3339), name, action, outcome)
}

func (s *store) logs() string {
	data, _ := secureRead(s.logPath(), 132<<10)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) > 100 {
		lines = lines[len(lines)-100:]
	}
	return strings.Join(lines, "\n")
}
