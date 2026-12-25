// Package main is an unprivileged SCGI-to-CGI adapter for the NIC-less test VM.
// nginx and the SPK's index.cgi are real. The DSM dispatcher is a test fixture.
package main

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"time"
)

func serve(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	reader := bufio.NewReader(conn)
	length, err := reader.ReadSlice(':')
	if err != nil {
		return
	}
	size, err := strconv.ParseUint(string(length[:len(length)-1]), 10, 16)
	if err != nil || size == 0 {
		return
	}
	header := make([]byte, size+1)
	if _, err := io.ReadFull(reader, header); err != nil || header[size] != ',' || header[size-1] != 0 {
		return
	}
	pairs := bytes.Split(header[:size-1], []byte{0})
	cmd := exec.Command("/usr/syno/synoman/webman/3rdparty/SynoWG/index.cgi")
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	for i := 0; i+1 < len(pairs); i += 2 {
		name, value := string(pairs[i]), string(pairs[i+1])
		switch name {
		case "REQUEST_METHOD", "REQUEST_URI", "SERVER_PROTOCOL", "SERVER_ADDR", "SERVER_PORT",
			"REMOTE_ADDR", "HTTPS", "HTTP_COOKIE", "HTTP_HOST", "HTTP_ORIGIN", "HTTP_USER_AGENT",
			"HTTP_X_SYNOWG", "HTTP_X_SYNO_TOKEN", "QUERY_STRING", "CONTENT_TYPE":
		case "CONTENT_LENGTH":
			n, err := strconv.ParseUint(value, 10, 17)
			if err != nil {
				return
			}
			cmd.Stdin = io.LimitReader(reader, int64(n))
		default:
			continue
		}
		cmd.Env = append(cmd.Env, name+"="+value)
	}
	cmd.Stdout = conn
	_ = cmd.Run()
}

func main() {
	if _, err := os.Stat("/synowg-lab"); err != nil || os.Geteuid() != 102 {
		os.Exit(1)
	}
	listener, err := net.Listen("unix", "/run/scgi/test.sock")
	if err != nil {
		os.Exit(1)
	}
	for {
		conn, err := listener.Accept()
		if err != nil {
			os.Exit(1)
		}
		serve(conn)
	}
}
