package xray

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ghostmask/ghostmask/internal/uierr"
)

var dir string

// SetDir tells the package where the Xray program lives: <data>/xray.
//
// The folder is kept absolute. Start runs the program with that folder as its
// working directory, and a relative program path is then looked up inside it,
// so "chrome-mask-data/xray/xray.exe" was searched for under
// "chrome-mask-data/xray/" and never found.
func SetDir(d string) {
	if abs, err := filepath.Abs(d); err == nil {
		d = abs
	}
	dir = d
}

// BinaryPath is where the Xray program is expected.
func BinaryPath() string {
	name := "xray"
	if runtime.GOOS == "windows" {
		name = "xray.exe"
	}
	return filepath.Join(dir, name)
}

// Installed reports whether the Xray program is in place.
func Installed() bool {
	st, err := os.Stat(BinaryPath())
	return err == nil && !st.IsDir()
}

// tail keeps the end of what the process printed, to explain a failed start.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > 4096 {
		t.b = t.b[len(t.b)-4096:]
	}
	return len(p), nil
}

func (t *tail) lastLine() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(t.b)), "\n")
	s := strings.TrimSpace(lines[len(lines)-1])
	if len(s) > 200 {
		s = s[len(s)-200:]
	}
	return s
}

// Proc is one running Xray process serving one node.
type Proc struct {
	cmd  *exec.Cmd
	port int
	done chan struct{}
	once sync.Once
}

// startTimeout bounds the wait for the local listener. It sits on the launch
// path, so a program that never comes up must not hold a window forever.
const startTimeout = 10 * time.Second

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// Start runs Xray for the node behind link and returns once its local listener
// accepts connections. The caller must Close it.
//
// The config goes in on standard input: it holds the node's credentials, and a
// file would leave them on disk next to the program.
func Start(link string) (*Proc, error) {
	node, err := Parse(link)
	if err != nil {
		return nil, err
	}
	if !Installed() {
		return nil, uierr.New("xrayMissing")
	}
	port, err := freePort()
	if err != nil {
		return nil, fmt.Errorf("xray: no free local port: %w", err)
	}
	cfg, err := node.Config(port)
	if err != nil {
		return nil, err
	}
	out := &tail{}
	cmd := exec.Command(BinaryPath(), "run", "-c", "stdin:")
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(cfg)
	cmd.Stdout = out
	cmd.Stderr = out
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return nil, uierr.New("xrayStart", err.Error())
	}
	p := &Proc{cmd: cmd, port: port, done: make(chan struct{})}
	go func() { _ = cmd.Wait(); close(p.done) }()

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(startTimeout)
	for {
		select {
		case <-p.done:
			// It quit: a config it would not take, most often.
			return nil, uierr.New("xrayStart", out.lastLine())
		default:
		}
		if c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			_ = c.Close()
			return p, nil
		}
		if time.Now().After(deadline) {
			_ = p.Close()
			return nil, uierr.New("xrayStart", "timeout")
		}
		time.Sleep(40 * time.Millisecond)
	}
}

// Addr is the local listener as a proxy URL, for --proxy-server or an HTTP
// client. Chromium and Go both hand the host name to a socks5 proxy, so names
// are resolved at the node and not on this machine.
func (p *Proc) Addr() string { return fmt.Sprintf("socks5://127.0.0.1:%d", p.port) }

// Close stops the process and waits for it to be gone.
func (p *Proc) Close() error {
	p.once.Do(func() {
		if p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	})
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		return fmt.Errorf("xray: process did not exit")
	}
	return nil
}
