package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"html"
	"io"
	"mime"
	"net/http"
	"net/http/cgi"
	"os"
	"strings"
	"syscall"

	wg "github.com/sudogeeker/synology-wireguard-r1000/internal/synowg"
	"github.com/sudogeeker/synology-wireguard-r1000/ui"
)

var version, digest string

func writeJSON(w http.ResponseWriter, r wg.Reply) error {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if r.Code == "FORBIDDEN" {
		w.WriteHeader(http.StatusForbidden)
	}
	return json.NewEncoder(w).Encode(r)
}

// Each CGI process serves one request. Report a successful response only
// after cgi.Serve has also flushed its output to the dispatcher.
type handler struct {
	completed wg.WebStage
}

// Only fixed, embedded code is allowed. A browser navigation and its normal
// script/style subrequests cannot supply a DSM session-token header.
func cspHash(asset string) string {
	digest := sha256.Sum256([]byte(asset))
	return "'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) + "'"
}

func (h *handler) home(w http.ResponseWriter, access wg.CGIAccess, bootstrap bool) {
	var release, checksum, command string
	if access == wg.CGIAdmin {
		release, checksum = version, digest
		command = strings.ReplaceAll(ui.Authorize, "@DIGEST@", digest)
	}
	if bootstrap {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if err := json.NewEncoder(w).Encode(map[string]string{
			"version": release, "digest": checksum, "command": command,
		}); err != nil {
			wg.WebCGIError.Report(2)
			return
		}
	} else {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; script-src "+
			cspHash(ui.Messages)+" "+cspHash(ui.App)+"; style-src "+cspHash(ui.Style)+
			"; connect-src 'self'; frame-ancestors 'self'; form-action 'none'; base-uri 'none'")
		page := strings.NewReplacer("@VERSION@", release, "@DIGEST@", checksum,
			"@AUTHORIZE@", html.EscapeString(command), "@STYLE@", ui.Style,
			"@MESSAGES@", ui.Messages, "@APP@", ui.App).Replace(ui.Index)
		if _, err := io.WriteString(w, page); err != nil {
			wg.WebCGIError.Report(2)
			return
		}
	}
	if access == wg.CGIChallenge {
		h.completed = wg.WebChallenge
	} else {
		h.completed = wg.WebHome
	}
}

func decode(r *http.Request) (wg.Request, error) {
	var req wg.Request
	kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || r.ContentLength <= 0 {
		return req, errors.New("missing body")
	}
	switch kind {
	case "application/json":
		if r.ContentLength > 128<<10 {
			return req, errors.New("request too large")
		}
		if err = wg.Decode(io.LimitReader(r.Body, 128<<10), &req); err != nil || req.Update != nil || req.Action == "upgrade" {
			return req, errors.New("invalid request")
		}
	case "application/octet-stream":
		if r.ContentLength > 16<<20 {
			return req, errors.New("update too large")
		}
		req.Action = "upgrade"
		req.Update, err = io.ReadAll(io.LimitReader(r.Body, 16<<20))
		if err != nil || int64(len(req.Update)) != r.ContentLength {
			return req, errors.New("incomplete update")
		}
	default:
		return req, errors.New("invalid request format")
	}
	return req, nil
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	headers := w.Header()
	headers.Set("Cache-Control", "no-store")
	headers.Set("X-Content-Type-Options", "nosniff")
	headers.Set("Referrer-Policy", "no-referrer")
	headers.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'self'; base-uri 'none'")
	s := wg.CGISession()
	access := wg.AuthenticateCGI(s)
	bootstrap := r.URL.Query().Get("bootstrap") == "1"
	if access == wg.CGIDenied || (access != wg.CGIAdmin && (bootstrap || r.Method != http.MethodGet)) {
		http.Error(w, "DSM administrator session required", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet {
		if bootstrap && (s.Header != "1" || s.SynoToken == "") {
			http.Error(w, "DSM administrator session required", http.StatusForbidden)
			return
		}
		h.home(w, access, bootstrap)
		return
	}
	if !s.SameOrigin() {
		wg.WebOrigin.Report(http.StatusForbidden)
		http.Error(w, "Forbidden", 403)
		return
	}
	req, err := decode(r)
	if err != nil {
		http.Error(w, "Invalid request", 400)
		return
	}
	reply, err := wg.Call(req, s)
	if err != nil {
		wg.WebHelper.Report(1)
		reply = wg.Reply{Code: "INITIALIZE", Version: version, OK: req.Action == "status"}
		if wg.Installed() {
			reply.Code = "HELPER_OFFLINE"
		}
		if reply.OK {
			reply.System, err = wg.PlatformIdentity()
			if err != nil {
				reply.LastError = err.Error()
			}
		} else {
			reply.Error = "Local administrator helper unavailable"
		}
	} else if reply.Code == "FORBIDDEN" {
		wg.WebHelper.Report(http.StatusForbidden)
	} else if req.Action == "status" {
		if reply.OK && reply.Installed {
			h.completed = wg.WebStatus
		} else {
			wg.WebHelper.Report(2)
		}
	}
	if writeJSON(w, reply) != nil {
		h.completed = 0
		wg.WebCGIError.Report(2)
	}
}

func main() {
	_ = os.Setenv("PATH", "/usr/sbin:/usr/bin:/sbin:/bin:/usr/syno/sbin:/usr/syno/bin")
	_ = syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
	wg.WebEntered.Report(1)
	h := new(handler)
	if err := cgi.Serve(h); err != nil {
		wg.WebCGIError.Report(1)
		os.Exit(1)
	}
	if h.completed == wg.WebChallenge {
		h.completed.Report(7)
	} else if h.completed != 0 {
		h.completed.Report(http.StatusOK)
	}
}
