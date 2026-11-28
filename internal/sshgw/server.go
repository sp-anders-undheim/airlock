// Package sshgw is the SSH gateway: a purpose-built SSH server (x/crypto/ssh) that authenticates through the Core,
// renders the menu TUI, handles the non-interactive shortcuts and relays terminals to sessions through the Core.
// It never offers a host shell, port forwarding, agent forwarding or SFTP.
package sshgw

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"airlock/internal/api"
	"airlock/internal/coreclient"
	"airlock/internal/logx"
)

// Gateway is the SSH server.
type Gateway struct {
	Core *coreclient.Client
	Log  *slog.Logger
	cfg  *ssh.ServerConfig
}

// LoadHostKey loads the ed25519 host key from path, creating it on first start (persistent volume).
func LoadHostKey(path string) (ssh.Signer, error) {
	if b, err := os.ReadFile(path); err == nil {
		return ssh.ParsePrivateKey(b)
	}
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	blk, err := ssh.MarshalPrivateKey(priv, "airlock host key")
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, pem.EncodeToMemory(blk), 0o600); err != nil {
		return nil, err
	}
	return ssh.NewSignerFromKey(priv)
}

func remoteIP(a net.Addr) string {
	host, _, err := net.SplitHostPort(a.String())
	if err != nil {
		return a.String()
	}
	return host
}

func actorFor(c ssh.ConnMetadata) coreclient.Actor {
	return coreclient.Actor{User: c.User(), Channel: "ssh", IP: remoteIP(c.RemoteAddr()), Client: string(c.ClientVersion())}
}

// New creates a gateway with the given host key.
func New(core *coreclient.Client, log *slog.Logger, hostKey ssh.Signer) *Gateway {
	g := &Gateway{Core: core, Log: log}
	cfg := &ssh.ServerConfig{
		ServerVersion: "SSH-2.0-Airlock",
		MaxAuthTries:  6,
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			var id api.Identity
			err := core.Do(ctx, actorFor(c), "POST", "/v1/auth/password", api.AuthPasswordRequest{Username: c.User(), Password: string(pw)}, &id)
			if err != nil {
				time.Sleep(500 * time.Millisecond)
				return nil, loginError(err)
			}
			return &ssh.Permissions{Extensions: map[string]string{"method": "password", "user": id.Username}}, nil
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
			var id api.Identity
			if err := core.Do(ctx, actorFor(c), "POST", "/v1/auth/publickey", api.AuthKeyRequest{Username: c.User(), Key: line}, &id); err != nil {
				return nil, errors.New("key not accepted")
			}
			return &ssh.Permissions{Extensions: map[string]string{"method": "publickey", "fingerprint": ssh.FingerprintSHA256(key), "user": id.Username}}, nil
		},
	}
	cfg.AddHostKey(hostKey)
	g.cfg = cfg
	return g
}

// loginError turns a failed password check into the SSH error. When the Core supplies a message (no access yet,
// request pending or rejected, account disabled, directory unreachable, use a key; UX §2.1), it is sent as an auth
// banner so the client prints it before "Permission denied". Wrong passwords and unknown users get nothing extra.
func loginError(err error) error {
	plain := errors.New("invalid credentials")
	var ae *coreclient.APIError
	if errors.As(err, &ae) {
		if b, ok := ae.Body.Details["banner"].(string); ok && b != "" {
			return &ssh.BannerError{Err: plain, Message: b}
		}
	}
	return plain
}

// Serve accepts connections until ctx is done.
func (g *Gateway) Serve(ctx context.Context, l net.Listener) error {
	go func() { <-ctx.Done(); l.Close() }()
	for {
		nc, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			g.Log.Warn("accept", "error", err.Error())
			time.Sleep(100 * time.Millisecond)
			continue
		}
		go g.handleConn(ctx, nc)
	}
}

func (g *Gateway) handleConn(ctx context.Context, nc net.Conn) {
	_ = nc.SetDeadline(time.Now().Add(60 * time.Second))
	sc, chans, reqs, err := ssh.NewServerConn(nc, g.cfg)
	if err != nil {
		nc.Close()
		var ae *ssh.ServerAuthError
		if errors.As(err, &ae) {
			g.Log.Info("ssh login failed", "remote", nc.RemoteAddr().String())
		}
		return
	}
	_ = nc.SetDeadline(time.Time{})
	defer sc.Close()
	rid := logx.NewID("r-")
	cctx := logx.WithRequestID(ctx, rid)
	actor := actorFor(sc)
	if u := sc.Permissions.Extensions["user"]; u != "" {
		// The Core's canonical username (logins are case-insensitive; a UPN maps to the account name).
		actor.User = u
	}
	method := sc.Permissions.Extensions["method"]
	fp := sc.Permissions.Extensions["fingerprint"]
	rctx, cancel := context.WithTimeout(cctx, 10*time.Second)
	_ = g.Core.Do(rctx, actor, "POST", "/v1/auth/result", api.LoginEvent{Username: actor.User, Method: method, Fingerprint: fp, Success: true}, nil)
	cancel()
	g.Log.Info("ssh login", "user", actor.User, "method", method, "remote", actor.IP, "request_id", rid)

	// No port forwarding or other global requests.
	go ssh.DiscardRequests(reqs)
	var wg sync.WaitGroup
	for nch := range chans {
		if nch.ChannelType() != "session" {
			_ = nch.Reject(ssh.Prohibited, "only interactive sessions are allowed")
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			g.handleSession(cctx, actor, fp, ch, creqs)
		}()
	}
	wg.Wait()
}

type ptyInfo struct {
	term       string
	cols, rows int
}

func parseString(b []byte) (string, []byte, bool) {
	if len(b) < 4 {
		return "", nil, false
	}
	n := binary.BigEndian.Uint32(b)
	if uint32(len(b)-4) < n {
		return "", nil, false
	}
	return string(b[4 : 4+n]), b[4+n:], true
}

func parseDims(b []byte) (int, int) {
	if len(b) < 8 {
		return 80, 24
	}
	return int(binary.BigEndian.Uint32(b)), int(binary.BigEndian.Uint32(b[4:]))
}

func exitStatus(ch ssh.Channel, code int) {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], uint32(code))
	_, _ = ch.SendRequest("exit-status", false, b[:])
}

// handleSession processes channel requests and starts the TUI or a shortcut.
func (g *Gateway) handleSession(ctx context.Context, actor coreclient.Actor, loginFP string, ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	env := map[string]string{}
	var pty *ptyInfo
	resize := make(chan [2]int, 4)
	started := make(chan struct{})
	var once sync.Once
	var run func()
	go func() {
		for req := range reqs {
			ok := false
			switch req.Type {
			case "pty-req":
				term, rest, good := parseString(req.Payload)
				if good {
					c, r := parseDims(rest)
					pty = &ptyInfo{term: term, cols: c, rows: r}
					ok = true
				}
			case "env":
				k, rest, good := parseString(req.Payload)
				v, _, good2 := parseString(rest)
				if good && good2 && (k == "NO_COLOR" || k == "LANG" || strings.HasPrefix(k, "LC_") || k == "AIRLOCK_ASCII" || k == "COLORTERM") {
					env[k] = v
				}
				ok = true
			case "window-change":
				c, r := parseDims(req.Payload)
				select {
				case resize <- [2]int{c, r}:
				default:
				}
				ok = true
			case "shell":
				ok = true
				once.Do(func() {
					run = func() { g.runShell(ctx, actor, loginFP, ch, pty, env, resize) }
					close(started)
				})
			case "exec":
				cmd, _, good := parseString(req.Payload)
				ok = good
				if good {
					once.Do(func() {
						run = func() { g.runExec(ctx, actor, loginFP, ch, cmd, pty, env, resize) }
						close(started)
					})
				}
			case "subsystem":
				ok = false // no SFTP in v1 (Q32)
			}
			if req.WantReply {
				_ = req.Reply(ok, nil)
			}
		}
		once.Do(func() { close(started) })
	}()
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		return
	case <-ctx.Done():
		return
	}
	if run != nil {
		run()
	}
}

func (g *Gateway) runShell(ctx context.Context, actor coreclient.Actor, loginFP string, ch ssh.Channel, pty *ptyInfo, env map[string]string, resize chan [2]int) {
	if pty == nil {
		fmt.Fprint(ch, "airlock: the menu needs a terminal. Use `ssh -t`, or try: ls, ls --json, resume [N], new IMAGE[:TAG]\r\n")
		exitStatus(ch, 2)
		return
	}
	u := newUI(ctx, g, actor, loginFP, ch, pty, env, resize)
	code := u.Run()
	exitStatus(ch, code)
}
