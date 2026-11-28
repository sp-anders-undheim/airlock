#!/usr/bin/env python3
"""Tiny expect-style driver for the Airlock E2E tests (stdlib only).

Spawns `ssh` in a pseudo-terminal, logs in with a password via SSH_ASKPASS (or with a key), and lets a test send
keys and wait for output. Used by scripts/e2e.sh; can also be run by hand:

    python3 scripts/e2e/sshdrive.py alice 'new base' --send 'echo hi\\r' --expect hi
"""
import os
import pty
import re
import select
import signal
import time

ROOT = os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
ASKPASS = os.path.join(ROOT, "scripts", "e2e", "askpass.sh")
ANSI = re.compile(rb"\x1b\[[0-9;?]*[A-Za-z~]|\x1b[78=>]|\x1b[()][0-9A-Za-z]|\x1b\][^\x07]*\x07")


class Session:
    def __init__(self, user, command=None, key=None, port=2222, host="localhost", cols=100, rows=30,
                 password_file=None, env=None):
        args = ["ssh", "-tt", "-p", str(port), "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null",
                "-o", "LogLevel=ERROR", "-o", "ConnectTimeout=10"]
        if key:
            args += ["-i", key, "-o", "IdentitiesOnly=yes", "-o", "PasswordAuthentication=no",
                     "-o", "KbdInteractiveAuthentication=no", "-o", "PreferredAuthentications=publickey"]
        else:
            args += ["-o", "PubkeyAuthentication=no"]
        args.append(f"{user}@{host}")
        if command:
            args.append(command)
        e = dict(os.environ)
        e["AIRLOCK_PWFILE"] = password_file or os.path.join(ROOT, ".secrets", f"{user}_password")
        e["SSH_ASKPASS"] = ASKPASS
        e["SSH_ASKPASS_REQUIRE"] = "force"
        e["TERM"] = "xterm-256color"
        e.pop("NO_COLOR", None)
        if env:
            e.update(env)
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            import fcntl
            import struct
            import termios
            fcntl.ioctl(0, termios.TIOCSWINSZ, struct.pack("HHHH", rows, cols, 0, 0))
            os.execvpe("ssh", args, e)
        self.buf = b""
        self.exitcode = None

    def _read(self, timeout):
        r, _, _ = select.select([self.fd], [], [], timeout)
        if not r:
            return False
        try:
            data = os.read(self.fd, 65536)
        except OSError:
            data = b""
        if not data:
            raise EOFError("ssh closed")
        self.buf += data
        return True

    def text(self):
        return ANSI.sub(b"", self.buf).decode("utf-8", "replace")

    def expect(self, pattern, timeout=30):
        """Wait until pattern (regex) appears in the output since the last expect/clear, then clear the buffer."""
        rx = re.compile(pattern)
        end = time.time() + timeout
        while True:
            m = rx.search(self.text())
            if m:
                self.last = self.text()
                self.clear()
                return m
            left = end - time.time()
            if left <= 0:
                raise TimeoutError(f"timeout waiting for {pattern!r}; last output:\n{self.text()[-1500:]}")
            try:
                self._read(min(left, 0.5))
            except EOFError:
                m = rx.search(self.text())
                if m:
                    self.last = self.text()
                    self.clear()
                    return m
                raise TimeoutError(f"ssh closed while waiting for {pattern!r}; last output:\n{self.text()[-1500:]}")

    def drain(self, seconds=0.5):
        end = time.time() + seconds
        while time.time() < end:
            try:
                self._read(0.1)
            except EOFError:
                break

    def clear(self):
        self.buf = b""

    def send(self, s):
        if isinstance(s, str):
            s = s.encode()
        os.write(self.fd, s)

    def wait(self, timeout=20):
        """Wait for ssh to exit and return its exit code (None on timeout)."""
        end = time.time() + timeout
        while time.time() < end:
            try:
                self._read(0.2)
            except EOFError:
                pass
            pid, status = os.waitpid(self.pid, os.WNOHANG)
            if pid:
                self.exitcode = os.waitstatus_to_exitcode(status)
                return self.exitcode
        return None

    def kill(self):
        try:
            os.kill(self.pid, signal.SIGTERM)
            os.waitpid(self.pid, 0)
        except (ProcessLookupError, ChildProcessError):
            pass


if __name__ == "__main__":
    import argparse
    ap = argparse.ArgumentParser()
    ap.add_argument("user")
    ap.add_argument("command", nargs="?")
    ap.add_argument("--key")
    ap.add_argument("--send", action="append", default=[])
    ap.add_argument("--expect", action="append", default=[])
    a = ap.parse_args()
    s = Session(a.user, a.command, key=a.key)
    try:
        for i, snd in enumerate(a.send):
            time.sleep(1.0)
            s.send(snd.encode().decode("unicode_escape"))
            if i < len(a.expect):
                s.expect(a.expect[i])
                print("matched:", a.expect[i])
        s.drain(1)
        print(s.text()[-2000:])
    finally:
        s.kill()
