// Command synowg implements a local-only WireGuard administrator client and helper.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/sudogeeker/synology-wireguard-r1000/build"
	wg "github.com/sudogeeker/synology-wireguard-r1000/internal/synowg"
)

var version = "dev"

const usage = `synowg [--json] preflight|status|doctor|logs
synowg new|import|edit NAME FILE [TUNNEL_IP[:PORT]]
synowg peer-set NAME FILE
synowg peer-remove|peer-clear-psk NAME PUBLIC_KEY
synowg target NAME TUNNEL_IP[:PORT]
synowg gateway NAME LAN SOURCE_CIDR DEST_CIDR [--forward] [--nat]
synowg endpoint|preview|up|down|restart NAME
synowg watchdog NAME MINUTES   (0 to disable)
synowg test NAME [TUNNEL_IP[:PORT]]
synowg enable|disable|export|backup NAME
synowg restore NAME BACKUP_ID
synowg remove NAME --purge
synowg upgrade FILE.swu
synowg revoke [--purge]
synowg authorize
synowg web-check
Use "-" to read a configuration from stdin. Export omits all secrets.`

func readFile(path string, limit int64, private bool) ([]byte, error) {
	f := os.Stdin
	if path != "-" {
		file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return nil, errors.New("cannot read input file")
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("expected a regular file")
		}
		if private && (info.Sys().(*syscall.Stat_t).Uid != 0 || info.Mode().Perm()&0077 != 0) {
			return nil, errors.New("protect configuration inputs with root ownership and mode 0600")
		}
		f = file
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("invalid input size")
	}
	return data, nil
}

func request(args []string) (wg.Request, error) {
	bad := errors.New(usage)
	var req wg.Request
	if len(args) == 0 {
		return req, bad
	}
	req.Action = args[0]
	if len(args) > 1 {
		req.Name = args[1]
	}
	switch req.Action {
	case "preflight", "doctor", "status", "logs", "package-stop", "package-start":
		if len(args) != 1 {
			return req, bad
		}
	case "revoke":
		req.Name = ""
		req.Confirm = "REVOKE"
		if len(args) == 2 && args[1] == "--purge" {
			req.Confirm = "PURGE"
		} else if len(args) != 1 {
			return req, bad
		}
	case "upgrade":
		if len(args) != 2 {
			return req, bad
		}
		data, err := readFile(args[1], 16<<20, false)
		req.Name = ""
		req.Update = data
		return req, err
	case "watchdog":
		if len(args) != 3 {
			return req, bad
		}
		value, err := strconv.ParseUint(args[2], 10, 16)
		if err != nil {
			return req, errors.New("watchdog interval must be 0 to 65535 whole minutes")
		}
		minutes := uint16(value)
		req.Minutes = &minutes
	case "test":
		if len(args) == 3 {
			req.Target = args[2]
		} else if len(args) != 2 {
			return req, bad
		}
	case "target", "peer-remove", "peer-clear-psk", "restore", "remove":
		if len(args) != 3 {
			return req, bad
		}
		switch req.Action {
		case "target":
			req.Target = args[2]
		case "restore":
			req.ID = args[2]
		case "remove":
			if args[2] != "--purge" {
				return req, bad
			}
			req.Confirm = "PURGE"
		default:
			req.Peer = args[2]
		}
	case "new", "import", "edit", "peer-set":
		if len(args) != 3 && (len(args) != 4 || req.Action == "peer-set") {
			return req, bad
		}
		data, err := readFile(args[2], 64<<10, true)
		if err != nil {
			return req, err
		}
		req.Config = string(data)
		if len(args) == 4 {
			req.Target = args[3]
		}
	case "gateway":
		if len(args) < 5 {
			return req, bad
		}
		src, e1 := netip.ParsePrefix(args[3])
		dst, e2 := netip.ParsePrefix(args[4])
		if e1 != nil || e2 != nil {
			return req, bad
		}
		req.Gateway = &wg.Gateway{LAN: args[2], Source: src, Network: dst}
		for _, flag := range args[5:] {
			switch flag {
			case "--nat":
				req.Gateway.NAT = true
			case "--forward":
				req.Gateway.Forward = true
			default:
				return req, bad
			}
		}
	case "endpoint", "preview", "up", "down", "restart", "enable", "disable", "export", "backup":
		if len(args) != 2 {
			return req, bad
		}
	default:
		return req, bad
	}
	return req, nil
}

func display(req wg.Request, r wg.Reply) {
	if r.Text != "" {
		fmt.Println(strings.TrimSpace(r.Text))
	}
	if r.ID != "" && req.Action == "backup" {
		fmt.Println(r.ID)
	}
	if len(r.Routes) > 0 {
		fmt.Println(strings.Join(r.Routes, "\n"))
	}
	switch req.Action {
	case "status", "doctor", "preflight":
		fmt.Printf("helper=%s active=%t module_ready=%t %s\n", r.Version, r.Active, r.Module, r.System)
		if r.LastError != "" {
			fmt.Println("last error:", r.LastError)
		}
		if r.FailedRelease != "" {
			fmt.Println("helper activation failed for", r.FailedRelease)
		}
		for _, s := range r.Interfaces {
			fmt.Printf("%s type=%s up=%t boot=%t verified=%t draft=%t test=%s\n", s.Name, s.Type, s.Up, s.Enabled, s.Verified, s.Draft, s.Service.Result)
			if s.ListenPort != 0 {
				fmt.Println("  listen-port", s.ListenPort)
			}
			if s.Error != "" {
				fmt.Println("  error:", s.Error)
			}
			if s.WatchdogMinutes > 0 {
				fmt.Printf("  watchdog %d min\n", s.WatchdogMinutes)
			}
			if s.PortChangedAt > 0 {
				fmt.Println("  last-port-change", time.Unix(s.PortChangedAt, 0).Format(time.RFC3339))
			}
			if s.Server != "" {
				fmt.Print(s.Server)
			}
			for _, p := range s.Peers {
				fmt.Printf("  peer %s handshake=%s unix=%d RX=%d TX=%d\n", p.PublicKey, p.State, p.Handshake, p.RX, p.TX)
			}
			for _, id := range s.Backups {
				fmt.Println("  backup", id)
			}
		}
	case "up", "restart":
		if r.OK {
			fmt.Println("Kernel link up.")
		}
	case "test":
		if r.OK {
			fmt.Println("Recent handshake and tunnel service verified.")
		}
	case "upgrade":
		if r.OK {
			fmt.Println("Helper ready:", r.ID)
		}
	case "revoke":
		if r.OK {
			fmt.Println("Helper service, executable and socket removed.")
		}
	}
}

func waitTransition(req wg.Request, r wg.Reply) error {
	until := time.Now().Add(60 * time.Second)
	for time.Now().Before(until) {
		time.Sleep(300 * time.Millisecond)
		if req.Action == "revoke" {
			if wg.Revoked(req.Confirm == "PURGE") {
				return nil
			}
			continue
		}
		status, err := wg.Call(wg.Request{Action: "status"}, nil)
		if err != nil || !status.OK {
			continue
		}
		if status.Version == r.ID {
			return nil
		}
		if status.FailedRelease == r.ID {
			return errors.New("helper activation failed before switch")
		}
	}
	return errors.New("could not confirm helper transition, check systemd and helper status")
}

func client(args []string) error {
	jsonMode := len(args) > 0 && args[0] == "--json"
	if jsonMode {
		args = args[1:]
	}
	req, err := request(args)
	if err != nil {
		return err
	}
	if req.Action == "up" || req.Action == "restart" {
		preview, err := wg.Call(wg.Request{Action: "preview", Name: req.Name}, nil)
		if err != nil {
			return err
		}
		if !preview.OK {
			return errors.New(preview.Error)
		}
		if !jsonMode {
			fmt.Println(strings.Join(preview.Routes, "\n"))
		}
		req.Token = preview.Token
	}
	reply, err := wg.Call(req, nil)
	if err != nil {
		if req.Action != "revoke" || os.Geteuid() != 0 || !wg.Revoked(req.Confirm == "PURGE") {
			return fmt.Errorf("local helper unavailable: %w", err)
		}
		reply.OK = true
	}
	if reply.OK && (req.Action == "revoke" || req.Action == "upgrade") {
		if err = waitTransition(req, reply); err != nil {
			reply.OK, reply.Error = false, err.Error()
		}
	}
	if jsonMode {
		if err = json.NewEncoder(os.Stdout).Encode(reply); err != nil {
			return err
		}
	} else {
		display(req, reply)
	}
	if !reply.OK {
		return errors.New(reply.Error)
	}
	return nil
}

func main() {
	_ = os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin:/usr/syno/sbin:/usr/syno/bin")
	_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
	args := os.Args[1:]
	inst := wg.Installation{Version: version, Assets: build.Native}
	code := 0
	var err error
	switch {
	case len(args) == 1 && (args[0] == "-h" || args[0] == "--help"):
		fmt.Println(usage)
	case len(args) == 1 && args[0] == "--version":
		fmt.Println(version)
	case len(args) == 1 && args[0] == "web-check":
		err = wg.WatchWeb()
	case len(args) == 1 && args[0] == "authorize":
		err = inst.Authorize()
		if err == nil {
			fmt.Println("SynoWG helper authorized. Continue in DSM.")
		}
	case len(args) == 1 && args[0] == "supervise":
		err = wg.Supervise()
	case len(args) == 1 && args[0] == "serve":
		code, err = inst.Serve()
	case len(args) == 2 && args[0] == "stage":
		err = inst.Stage(args[1])
	case len(args) > 0 && args[0] == "wg-quick":
		var out string
		out, err = wg.QuickGuard(args[1:], os.Stdin)
		if err == nil && out != "" {
			fmt.Print(out)
		}
	default:
		err = client(args)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "synowg:", err)
		os.Exit(1)
	}
	os.Exit(code)
}
