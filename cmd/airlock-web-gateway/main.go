// Command airlock-web-gateway serves the web UI and bridges browser terminals to the Core.
package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"airlock/internal/coreclient"
	"airlock/internal/logx"
	"airlock/internal/webgw"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		c := &http.Client{Timeout: 3 * time.Second}
		resp, err := c.Get("http://127.0.0.1" + env("AIRLOCK_LISTEN", ":8080") + "/healthz")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		os.Exit(0)
	}
	log := logx.New("web-gateway")
	core, err := coreclient.New(env("AIRLOCK_CORE_URL", "http://core:7000"), env("AIRLOCK_CORE_SECRET_FILE", "/secrets/core_api_secret"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "airlock-web-gateway:", err)
		os.Exit(1)
	}
	s := &webgw.Server{Core: core, Log: log, SecureCookie: env("AIRLOCK_SECURE_COOKIE", "false") == "true"}
	srv := &http.Server{Addr: env("AIRLOCK_LISTEN", ":8080"), Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Info("airlock-web-gateway listening", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("listen", "error", err.Error())
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
}
