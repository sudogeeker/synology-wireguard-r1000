package synowg

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"embed"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed release.pub
var releaseKey []byte

const (
	unitName    = "synowg-helper.service"
	unitPath    = "/etc/systemd/system/" + unitName
	cliPath     = "/usr/local/bin/synowg"
	statePath   = installDir + "/versions.json"
	anchor      = installDir + "/anchor"
	current     = installDir + "/current"
	maxBundle   = 16 << 20
	upgradeExit = 80
	revokeExit  = 81
	purgeExit   = 82
	unit        = `[Unit]
Description=SynoWG local WireGuard helper
After=local-fs.target
StartLimitInterval=120
StartLimitBurst=5

[Service]
Type=simple
ExecStart=/usr/local/libexec/synowg/anchor supervise
Restart=on-failure
RestartSec=8
TimeoutStopSec=40
UMask=0077
LimitCORE=0
PrivateTmp=true
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
`
)

var versionRE = regexp.MustCompile(`^([0-9]{1,3})\.([0-9]{1,3})\.([0-9]{1,3})-([0-9]{4})$`)

type Installation struct {
	Version string
	Assets  embed.FS
}

type releases struct {
	Active   string
	Previous string
	Highest  string
	Pending  string
	Failed   string
	Grant    string
}

func releaseNumber(s string) int64 {
	fields := versionRE.FindStringSubmatch(s)
	if len(fields) == 0 {
		return -1
	}
	var n int64
	for _, f := range fields[1:] {
		part, _ := strconv.ParseInt(f, 10, 64)
		n = n*10000 + part
	}
	return n
}

func readReleases() (releases, error) {
	var r releases
	data, err := secureRead(statePath, 1024)
	if err != nil {
		return r, err
	}
	if json.Unmarshal(data, &r) != nil || releaseNumber(r.Active) < 0 || releaseNumber(r.Highest) < releaseNumber(r.Active) ||
		r.Previous != "" && releaseNumber(r.Previous) < 0 || r.Pending != "" && releaseNumber(r.Pending) < 0 ||
		r.Failed != "" && releaseNumber(r.Failed) < 0 {
		return r, errors.New("invalid privileged release metadata")
	}
	return r, nil
}
func (r releases) save() error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return atomicFile(statePath, raw, 0600)
}

func rootDirectory(path string) error {
	if path == "/" {
		return nil
	}
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return errors.New("untrusted installation path")
	}
	if err := rootDirectory(filepath.Dir(path)); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		if err := os.Mkdir(path, 0755); err != nil {
			return err
		}
		return os.Chmod(path, 0755)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("root-owned directory required: %s", path)
	}
	return nil
}

func verifiedSelf() error {
	info, err := os.Stat("/proc/self/exe")
	if err != nil || os.Geteuid() != 0 || !info.Mode().IsRegular() ||
		info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0022 != 0 {
		return errors.New("run the independently verified root-owned copy as administrator")
	}
	return nil
}

func (i Installation) ko() []byte {
	data, _ := i.Assets.ReadFile("out/wireguard.ko")
	return data
}

func (i Installation) expand(dir string) error {
	for _, name := range []string{"wg", "wg-quick", "wireguard.ko"} {
		raw, err := i.Assets.ReadFile("out/" + name)
		if err != nil {
			return err
		}
		mode := os.FileMode(0755)
		if name == "wireguard.ko" {
			mode = 0644
		}
		if err = atomicFile(filepath.Join(dir, name), raw, mode); err != nil {
			return err
		}
	}
	return nil
}

func (i Installation) verify(dir string) error {
	for _, name := range []string{"wg", "wg-quick", "wireguard.ko"} {
		expected, err := i.Assets.ReadFile("out/" + name)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != 0 {
			return fmt.Errorf("invalid privileged file: %s", name)
		}
		raw, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(expected, raw) {
			return fmt.Errorf("integrity check failed: %s", name)
		}
	}
	return nil
}

func useVersion(version string) error {
	if releaseNumber(version) < 0 {
		return errors.New("invalid release")
	}
	tmp := installDir + "/.switch-" + nonce()
	if err := os.Symlink(version, tmp); err != nil {
		return err
	}
	defer os.Remove(tmp)
	return os.Rename(tmp, current)
}

func systemctl(args ...string) error {
	_, err := commands("")(nil, "systemctl", args...)
	return err
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !os.IsNotExist(err)
}

// Installed also detects a partial installation when the local helper cannot answer.
func Installed() bool {
	return exists(installDir) || exists(cliPath) || exists(unitPath) || exists(controlPath)
}

func runtimeStorage() (*store, error) {
	for _, dir := range []string{runtimeDir, filepath.Dir(dataDir)} {
		if err := rootDirectory(dir); err != nil {
			return nil, err
		}
	}
	return openStore(dataDir, runtimeDir+"/private")
}

// Authorize is deliberately separate from SPK installation and DSM package upgrades.
func (i Installation) Authorize() (err error) {
	if err = verifiedSelf(); err != nil {
		return err
	}
	if releaseNumber(i.Version) < 0 {
		return errors.New("invalid bootstrap version")
	}
	lock, err := os.OpenFile("/run/synowg-install.lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	for _, dir := range []string{filepath.Dir(installDir), filepath.Dir(cliPath), filepath.Dir(unitPath)} {
		if err = rootDirectory(dir); err != nil {
			return err
		}
	}
	if exists(installDir) {
		if err = rootDirectory(installDir); err != nil {
			return err
		}
		r, e := readReleases()
		link, _ := os.Readlink(cliPath)
		if e != nil || r.Active != i.Version || link != current+"/synowg" || readValue(unitPath) != strings.TrimSpace(unit) {
			return errors.New("another installation exists, use a signed update or revoke it first")
		}
		if err = i.verify(installDir + "/" + r.Active); err != nil {
			return err
		}
		self, e := os.ReadFile("/proc/self/exe")
		installed, readErr := os.ReadFile(installDir + "/" + r.Active + "/synowg")
		if e != nil || readErr != nil || !bytes.Equal(self, installed) {
			return errors.New("installed helper differs from this bootstrap, use a signed upgrade")
		}
		return systemctl("enable", "--now", unitName)
	}
	if exists(cliPath) || exists(unitPath) {
		return errors.New("CLI or service path already in use")
	}
	if !exists("/var/packages/SynoWG/target") {
		return errors.New("install the SynoWG SPK first")
	}
	if err = os.Mkdir(installDir, 0755); err != nil {
		return err
	}
	createdData := !exists(dataDir)
	createdRun := !exists(runtimeDir)
	var m *manager
	var linked, wroteUnit bool
	defer func() {
		if err == nil {
			return
		}
		if wroteUnit {
			_ = systemctl("disable", "--now", unitName)
			_ = removeFile(unitPath)
			_ = systemctl("daemon-reload")
		}
		if linked {
			_ = removeFile(cliPath)
		}
		if m != nil {
			_ = m.unloadOwned()
		}
		if createdData {
			_ = os.RemoveAll(dataDir)
		}
		if createdRun {
			_ = os.RemoveAll(runtimeDir)
		}
		_ = os.RemoveAll(installDir)
	}()
	dir := installDir + "/" + i.Version
	if err = os.Mkdir(dir, 0755); err != nil {
		return err
	}
	self, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		return err
	}
	if err = atomicFile(dir+"/synowg", self, 0755); err != nil {
		return err
	}
	if err = os.Link(dir+"/synowg", anchor); err != nil {
		return err
	}
	if err = i.expand(dir); err != nil {
		return err
	}
	if err = i.verify(dir); err != nil {
		return err
	}
	s, err := runtimeStorage()
	if err != nil {
		return err
	}
	m = newManager(s, dir, i.ko())
	if err = m.checked(); err != nil {
		return err
	}
	if err = (releases{Active: i.Version, Highest: i.Version, Grant: nonce()}).save(); err != nil {
		return err
	}
	if err = useVersion(i.Version); err != nil {
		return err
	}
	if err = os.Symlink(current+"/synowg", cliPath); err != nil {
		return err
	}
	linked = true
	if err = atomicFile(unitPath, []byte(unit), 0644); err != nil {
		return err
	}
	wroteUnit = true
	if err = systemctl("daemon-reload"); err != nil {
		return err
	}
	if err = systemctl("enable", "--now", unitName); err != nil {
		return err
	}
	for attempt := 0; attempt < 25; attempt++ {
		if reply, e := Call(Request{Action: "status"}, nil); e == nil && reply.Installed && reply.Version == i.Version {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("local helper did not become ready")
}

func verifyUpdate(data, trust, ko []byte, highest string) (string, []byte, error) {
	reject := errors.New("untrusted, incompatible or outdated update")
	header, contents, ok := bytes.Cut(data, []byte{'\n'})
	if !ok || len(header) > 256 || len(contents) <= ed25519.SignatureSize || len(data) > maxBundle {
		return "", nil, reject
	}
	block, _ := pem.Decode(trust)
	if block == nil {
		return "", nil, reject
	}
	public, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return "", nil, reject
	}
	key, ok := public.(ed25519.PublicKey)
	if !ok || !ed25519.Verify(key, data[:len(header)+1], contents[:ed25519.SignatureSize]) {
		return "", nil, reject
	}
	parts := strings.Fields(string(header))
	if len(parts) != 5 || parts[0] != "SynoWG-v1" || parts[1] != "r1000" || releaseNumber(parts[2]) <= releaseNumber(highest) {
		return "", nil, reject
	}
	exe := contents[ed25519.SignatureSize:]
	if parts[3] != fmt.Sprintf("%x", sha256.Sum256(ko)) || parts[4] != fmt.Sprintf("%x", sha256.Sum256(exe)) {
		return "", nil, reject
	}
	return parts[2], exe, nil
}

func (i Installation) stageUpdate(req Request) error {
	r, err := readReleases()
	if err != nil {
		return err
	}
	if r.Pending != "" {
		return errors.New("an update is already pending")
	}
	if req.Action == "helper-rollback" {
		if r.Previous == "" {
			return errors.New("no verified previous helper")
		}
		r.Pending = r.Previous
		return r.save()
	}
	version, exe, err := verifyUpdate(req.Update, releaseKey, i.ko(), r.Highest)
	if err != nil {
		return err
	}
	dir := installDir + "/" + version
	if err = os.Mkdir(dir, 0755); err != nil {
		return err
	}
	if err = atomicFile(dir+"/synowg", exe, 0755); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	// Only signed, hash-verified code is executed. It expands its own embedded assets.
	cmd := exec.Command(dir+"/synowg", "stage", version)
	cmd.Env = []string{"PATH=" + systemPath}
	if err = cmd.Run(); err != nil {
		_ = os.RemoveAll(dir)
		return errors.New("signed helper staging failed")
	}
	ko, err := os.ReadFile(dir + "/wireguard.ko")
	if err != nil || !bytes.Equal(ko, i.ko()) {
		_ = os.RemoveAll(dir)
		return errors.New("signed helper requires a different kernel module")
	}
	r.Pending = version
	if err = r.save(); err != nil {
		_ = os.RemoveAll(dir)
	}
	return err
}

func (i Installation) Stage(version string) error {
	if err := verifiedSelf(); err != nil {
		return err
	}
	if i.Version != version || releaseNumber(version) < 0 {
		return errors.New("upgrade version mismatch")
	}
	dir := installDir + "/" + version
	if path, _ := os.Executable(); path != dir+"/synowg" {
		return errors.New("invalid staging path")
	}
	if err := i.expand(dir); err != nil {
		return err
	}
	return i.verify(dir)
}

func verifyRemoval() error {
	link, err := os.Readlink(cliPath)
	if err != nil || link != current+"/synowg" || readValue(unitPath) != strings.TrimSpace(unit) {
		return errors.New("unexpected root service or CLI path")
	}
	return nil
}

func revoke(purge bool) error {
	if err := verifyRemoval(); err != nil {
		return err
	}
	if err := systemctl("disable", unitName); err != nil {
		return err
	}
	if err := removeFile(unitPath); err != nil {
		return err
	}
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	if err := removeFile(cliPath); err != nil {
		return err
	}
	if purge {
		if err := os.RemoveAll(dataDir); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(runtimeDir); err != nil {
		return err
	}
	_ = removeFile("/run/synowg-install.lock")
	return os.RemoveAll(installDir)
}
