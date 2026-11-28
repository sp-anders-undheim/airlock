//go:build linux

// Package initd is airlock-init: PID 1 inside every session container. It sets up the user's shell environment and
// runs Airlock's own persistent terminal multiplexer, so the shell survives detach and re-attach (SSH or web).
// One attachment at a time: a new client takes over and the old one gets a Takeover frame.
package initd

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"airlock/internal/muxproto"
)

// SocketDir returns the per-user runtime directory.
func SocketDir(uid int) string { return fmt.Sprintf("/tmp/.airlock-%d", uid) }

// SocketPath returns the multiplexer socket path.
func SocketPath(uid int) string { return filepath.Join(SocketDir(uid), "mux.sock") }

const ringSize = 64 << 10

// ---- PTY helpers (stdlib syscall only, no x/sys)

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

func openPTY() (*os.File, string, error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, "", err
	}
	var unlock int32
	if err := ioctl(m.Fd(), syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		m.Close()
		return nil, "", fmt.Errorf("unlockpt: %w", err)
	}
	var n uint32
	if err := ioctl(m.Fd(), syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		m.Close()
		return nil, "", fmt.Errorf("ptsname: %w", err)
	}
	return m, "/dev/pts/" + strconv.Itoa(int(n)), nil
}

type winsize struct{ rows, cols, x, y uint16 }

func setSize(f *os.File, cols, rows int) {
	if cols < 1 || rows < 1 {
		return
	}
	ws := winsize{rows: uint16(rows), cols: uint16(cols)}
	_ = ioctl(f.Fd(), syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
}

// ---- multiplexer

type client struct {
	conn net.Conn
	out  chan []byte
	once sync.Once
}

func (c *client) close() { c.once.Do(func() { close(c.out); c.conn.Close() }) }

// Mux owns the shell and its PTY.
type Mux struct {
	mu      sync.Mutex
	master  *os.File
	shell   *os.Process
	cur     *client
	ring    []byte
	cols    int
	rows    int
	env     []string
	home    string
	rcDir   string
	exitCh  chan int
}

func (m *Mux) appendRing(p []byte) {
	m.ring = append(m.ring, p...)
	if len(m.ring) > ringSize {
		m.ring = append([]byte(nil), m.ring[len(m.ring)-ringSize:]...)
	}
}

// replay returns the recent output trimmed to a line start, prefixed with a screen reset.
func (m *Mux) replay() []byte {
	r := m.ring
	if len(r) >= ringSize {
		if i := bytes.IndexByte(r, '\n'); i >= 0 {
			r = r[i+1:]
		}
	}
	out := append([]byte("\x1b[?1049l\x1b[H\x1b[2J"), r...)
	return out
}

func (m *Mux) send(c *client, frame []byte) {
	defer func() { _ = recover() }() // the channel may be closed concurrently
	select {
	case c.out <- frame:
	default:
		// The client can't keep up; drop it. It can re-attach and gets a replay.
		go c.close()
	}
}

func encode(typ byte, p []byte) []byte {
	var b bytes.Buffer
	_ = muxproto.Write(&b, typ, p)
	return b.Bytes()
}

func (m *Mux) startShell() error {
	master, slaveName, err := openPTY()
	if err != nil {
		return err
	}
	slave, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		master.Close()
		return err
	}
	setSize(master, m.cols, m.rows)
	shell, args, extraEnv := m.shellCommand()
	attr := &os.ProcAttr{Dir: m.home, Env: append(append([]string{}, m.env...), extraEnv...), Files: []*os.File{slave, slave, slave},
		Sys: &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}}
	if _, err := os.Stat(m.home); err != nil {
		attr.Dir = "/"
	}
	p, err := os.StartProcess(shell, args, attr)
	slave.Close()
	if err != nil {
		master.Close()
		return err
	}
	m.master, m.shell = master, p
	go m.pump(master)
	return nil
}

// pump copies PTY output to the ring buffer and the current client.
func (m *Mux) pump(master *os.File) {
	buf := make([]byte, 32<<10)
	for {
		n, err := master.Read(buf)
		if n > 0 {
			p := append([]byte(nil), buf[:n]...)
			m.mu.Lock()
			m.appendRing(p)
			if m.cur != nil {
				m.send(m.cur, encode(muxproto.Data, p))
			}
			m.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

func (m *Mux) shellExited(code int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.master != nil {
		m.master.Close()
	}
	m.master, m.shell = nil, nil
	m.appendRing([]byte("\r\n[airlock] the shell exited; attach again for a new one.\r\n"))
	if m.cur != nil {
		code32 := []byte{byte(code >> 24), byte(code >> 16), byte(code >> 8), byte(code)}
		m.send(m.cur, encode(muxproto.Exit, code32))
		c := m.cur
		m.cur = nil
		go func() { time.Sleep(200 * time.Millisecond); c.close() }()
	}
}

func (m *Mux) handle(conn net.Conn) {
	typ, p, err := muxproto.Read(conn)
	if err != nil || typ != muxproto.Hello {
		conn.Close()
		return
	}
	cols, rows, _ := muxproto.ParseSize(p)
	c := &client{conn: conn, out: make(chan []byte, 1024)}
	go func() {
		for f := range c.out {
			if _, err := conn.Write(f); err != nil {
				conn.Close()
				for range c.out {
				}
				return
			}
		}
	}()
	m.mu.Lock()
	if old := m.cur; old != nil {
		m.send(old, encode(muxproto.Takeover, nil))
		go func() { time.Sleep(200 * time.Millisecond); old.close() }()
	}
	m.cur = c
	m.cols, m.rows = cols, rows
	if m.shell == nil {
		if err := m.startShell(); err != nil {
			m.send(c, encode(muxproto.Data, []byte("[airlock] could not start a shell: "+err.Error()+"\r\n")))
		}
	} else {
		m.send(c, encode(muxproto.Data, m.replay()))
		setSize(m.master, cols, rows)
		// Nudge full-screen programs to redraw at the new client's size.
		if m.shell != nil {
			_ = syscall.Kill(-m.shell.Pid, syscall.SIGWINCH)
		}
	}
	m.mu.Unlock()

	for {
		typ, p, err := muxproto.Read(conn)
		if err != nil {
			break
		}
		m.mu.Lock()
		if m.cur != c {
			m.mu.Unlock()
			break
		}
		switch typ {
		case muxproto.Data:
			if m.master != nil {
				_, _ = m.master.Write(p)
			}
		case muxproto.Resize:
			if cl, rw, ok := muxproto.ParseSize(p); ok && m.master != nil {
				m.cols, m.rows = cl, rw
				setSize(m.master, cl, rw)
			}
		case muxproto.Redraw:
			m.send(c, encode(muxproto.Data, m.replay()))
		}
		m.mu.Unlock()
	}
	m.mu.Lock()
	if m.cur == c {
		m.cur = nil
	}
	m.mu.Unlock()
	c.close()
}

func sanitizePS(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\'' || r == '\\' || r == '`' || r == '$' || r < 0x20 {
			return -1
		}
		return r
	}, s)
}

// shellCommand picks bash (with Airlock's rc file) or sh.
func (m *Mux) shellCommand() (string, []string, []string) {
	user := os.Getenv("USER")
	if user == "" {
		user = "user"
	}
	ctx := sanitizePS(os.Getenv("AIRLOCK_IMAGE")) + " #" + sanitizePS(os.Getenv("AIRLOCK_SESSION"))
	if _, err := os.Stat("/bin/bash"); err == nil {
		rc := filepath.Join(m.rcDir, "bashrc")
		content := `# Generated by airlock-init.
[ -f /etc/bash.bashrc ] && . /etc/bash.bashrc
[ -f "$HOME/.bashrc" ] && . "$HOME/.bashrc"
export HISTFILE="$HOME/.bash_history"
shopt -s histappend
PROMPT_COMMAND="history -a${PROMPT_COMMAND:+; $PROMPT_COMMAND}"
PS1='\[\e[36m\]\u@` + ctx + `\[\e[0m\] \w \$ '
`
		_ = os.WriteFile(rc, []byte(content), 0o644)
		return "/bin/bash", []string{"bash", "--rcfile", rc, "-i"}, []string{"SHELL=/bin/bash"}
	}
	rc := filepath.Join(m.rcDir, "shrc")
	content := "# Generated by airlock-init.\n[ -f \"$HOME/.profile\" ] && . \"$HOME/.profile\"\nexport HISTFILE=\"$HOME/.ash_history\"\nPS1='\\u@" + ctx + " \\w \\$ '\n"
	_ = os.WriteFile(rc, []byte(content), 0o644)
	return "/bin/sh", []string{"sh", "-i"}, []string{"SHELL=/bin/sh", "ENV=" + rc}
}

// Run is PID 1.
func Run() error {
	uid := os.Getuid()
	dir := SocketDir(uid)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	home := os.Getenv("HOME")
	if home == "" {
		home = "/"
	}
	env := os.Environ()
	env = append(env, "TERM=xterm-256color")
	m := &Mux{cols: 80, rows: 24, env: env, home: home, rcDir: dir, exitCh: make(chan int, 1)}
	l, err := net.Listen("unix", SocketPath(uid))
	if err != nil {
		return err
	}
	_ = os.Chmod(SocketPath(uid), 0o600)

	sigs := make(chan os.Signal, 8)
	signal.Notify(sigs, syscall.SIGCHLD, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				if errors.Is(err, net.ErrClosed) {
					return
				}
				time.Sleep(100 * time.Millisecond)
				continue
			}
			go m.handle(conn)
		}
	}()
	fmt.Fprintf(os.Stdout, "airlock-init: ready (uid %d, home %s)\n", uid, home)
	for s := range sigs {
		switch s {
		case syscall.SIGCHLD:
			for {
				var ws syscall.WaitStatus
				pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil)
				if pid <= 0 || err != nil {
					break
				}
				m.mu.Lock()
				isShell := m.shell != nil && m.shell.Pid == pid
				m.mu.Unlock()
				if isShell {
					m.shellExited(ws.ExitStatus())
				}
			}
		case syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP:
			m.mu.Lock()
			if m.shell != nil {
				_ = syscall.Kill(-m.shell.Pid, syscall.SIGHUP)
			}
			m.mu.Unlock()
			l.Close()
			time.Sleep(300 * time.Millisecond)
			return nil
		}
	}
	return nil
}

// Attach connects stdin/stdout to the multiplexer (run by the Core through a Docker exec).
func Attach() error {
	path := SocketPath(os.Getuid())
	var conn net.Conn
	var err error
	for i := 0; i < 100; i++ {
		conn, err = net.Dial("unix", path)
		if err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(conn, os.Stdin)
		if uc, ok := conn.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		}
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(os.Stdout, conn)
		done <- struct{}{}
	}()
	<-done
	conn.Close()
	return nil
}

// PrepareHome sets the owner and mode of a fresh home volume root (run as root with only CAP_CHOWN).
func PrepareHome(dir string, uid, gid int) error {
	if err := os.Chmod(dir, 0o750); err != nil {
		return err
	}
	return os.Chown(dir, uid, gid)
}
