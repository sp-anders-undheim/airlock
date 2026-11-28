// Package logx sets up structured JSON logging (log/slog) and request IDs that are carried across components.
package logx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"os"
	"strings"
)

type ctxKey struct{}

// HeaderRequestID is the header used to carry request IDs between components.
const HeaderRequestID = "X-Request-ID"

// New returns a JSON logger tagged with the component name. AIRLOCK_LOG_LEVEL=debug enables debug logs.
func New(component string) *slog.Logger {
	lvl := slog.LevelInfo
	if strings.EqualFold(os.Getenv("AIRLOCK_LOG_LEVEL"), "debug") {
		lvl = slog.LevelDebug
	}
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: lvl})
	l := slog.New(h).With("component", component)
	slog.SetDefault(l)
	return l
}

// NewID returns a short random ID such as "r-3f9a1c0d2b7e".
func NewID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// WithRequestID stores id in ctx.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// RequestID returns the request ID in ctx, or "".
func RequestID(ctx context.Context) string {
	s, _ := ctx.Value(ctxKey{}).(string)
	return s
}

// Middleware takes X-Request-ID from the request (or creates one), stores it in the context and echoes it.
func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(HeaderRequestID)
		if id == "" || len(id) > 64 || strings.ContainsAny(id, " \r\n\t") {
			id = NewID("r-")
		}
		w.Header().Set(HeaderRequestID, id)
		next.ServeHTTP(w, r.WithContext(WithRequestID(r.Context(), id)))
	})
}

// L returns a logger with the request ID from ctx attached.
func L(ctx context.Context) *slog.Logger {
	if id := RequestID(ctx); id != "" {
		return slog.Default().With("request_id", id)
	}
	return slog.Default()
}
