// Command airlock-ssh-gateway is the SSH front door: authentication through the Core, the menu TUI and terminal
// relay. It holds only the SSH host key.
package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"airlock/internal/coreclient"
	"airlock/internal/logx"
	"airlock/internal/sshgw"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		conn, err := net.DialTimeout("tcp", "127.0.0.1"+env("AIRLOCK_LISTEN", ":2222"), 3*time.Second)
		if err != nil {
			os.Exit(1)
		}
		_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
		buf := make([]byte, 7)
		n, _ := conn.Read(buf)
		conn.Close()
		if n < 7 || string(buf[:4]) != "SSH-" {
			os.Exit(1)
		}
		os.Exit(0)
	}
	log := logx.New("ssh-gateway")
	core, err := coreclient.New(env("AIRLOCK_CORE_URL", "http://core:7000"), env("AIRLOCK_CORE_SECRET_FILE", "/secrets/core_api_secret"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "airlock-ssh-gateway:", err)
		os.Exit(1)
	}
	core.HTTP = &http.Client{Timeout: 60 * time.Second}
	key, err := sshgw.LoadHostKey(env("AIRLOCK_HOST_KEY", "/data/ssh_host_ed25519_key"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "airlock-ssh-gateway: host key:", err)
		os.Exit(1)
	}
	g := sshgw.New(core, log, key)
	l, err := net.Listen("tcp", env("AIRLOCK_LISTEN", ":2222"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "airlock-ssh-gateway:", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("airlock-ssh-gateway listening", "addr", l.Addr().String())
	_ = g.Serve(ctx, l)
}
