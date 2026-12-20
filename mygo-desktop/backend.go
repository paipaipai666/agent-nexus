package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Connection struct {
	Port  int    `json:"port"`
	Token string `json:"auth_token"`
}

func (c Connection) address() string {
	return "127.0.0.1:" + strconv.Itoa(c.Port)
}

type child struct {
	Connection
	cmd  *exec.Cmd
	done chan struct{}
}

func (p *child) running() bool {
	if p == nil {
		return false
	}
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

var localTransport = &http.Transport{DialContext: (&net.Dialer{Timeout: time.Second}).DialContext}
var localClient = &http.Client{Transport: localTransport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (p *child) request(method, path string) bool {
	req, err := http.NewRequest(method, "http://"+p.address()+path, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Authorization", "Bearer "+p.Token)
	res, err := localClient.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == http.StatusOK && p.running()
}

func (p *child) stop() {
	if !p.running() {
		return
	}
	if p.Token != "" {
		p.request(http.MethodPost, "/api/runtime/shutdown")
		select {
		case <-p.done:
			return
		case <-time.After(4 * time.Second):
		}
	}
	_ = p.cmd.Process.Kill()
	<-p.done
}

type Backend struct {
	mu     sync.Mutex
	binary string
	home   string
	env    []string
	active *child
	closed bool
}

func newBackend(binary, home string) *Backend {
	return &Backend{binary: binary, home: home, env: append(os.Environ(), "AGENTNEXUS_HOME="+home)}
}

func (b *Backend) Start() (Connection, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.active.running() {
		return b.active.Connection, nil
	}
	return b.start()
}

func (b *Backend) start() (Connection, error) {
	if b.closed {
		return Connection{}, errors.New("窗口正在关闭")
	}
	cmd := exec.Command(b.binary, "serve", "--host", "127.0.0.1", "--port", "0", "--desktop", "--exit-on-stdin-close")
	cmd.Dir = b.home
	cmd.Env = b.env
	cmd.Stderr = os.Stderr
	stdout, writer, err := os.Pipe()
	if err != nil {
		return Connection{}, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		stdout.Close()
		writer.Close()
		return Connection{}, err
	}
	cmd.Stdout = writer
	release, err := startChild(cmd)
	writer.Close()
	if err != nil {
		stdin.Close()
		stdout.Close()
		return Connection{}, err
	}
	p := &child{cmd: cmd, done: make(chan struct{})}
	ready := make(chan Connection, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			var c Connection
			if json.Unmarshal(scanner.Bytes(), &c) == nil && c.Port > 0 && c.Port <= 65535 && c.Token != "" {
				ready <- c
				break
			}
		}
		_, _ = io.Copy(io.Discard, stdout)
	}()
	go func() {
		_ = cmd.Wait()
		release()
		stdout.Close()
		close(p.done)
	}()
	timer := time.NewTimer(120 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(75 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case c := <-ready:
			p.Connection = c
		case <-ticker.C:
			if p.Token != "" && p.request(http.MethodGet, "/alive") {
				b.active = p
				return p.Connection, nil
			}
		case <-p.done:
			return Connection{}, fmt.Errorf("后端启动失败 (%s)", cmd.ProcessState)
		case <-timer.C:
			p.Token = ""
			p.stop()
			return Connection{}, errors.New("后端启动超时")
		}
	}
}

func (b *Backend) Restart() (Connection, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.active.stop()
	return b.start()
}

func (b *Backend) close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.closed = true
	b.active.stop()
}

func (b *Backend) current() *child {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.active
}

func (b *Backend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/api/runtime/shutdown" || !(path == "/alive" || path == "/health" || strings.HasPrefix(path, "/api/")) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	p := b.current()
	if !p.running() {
		http.Error(w, "backend offline", http.StatusServiceUnavailable)
		return
	}
	proxy := httputil.ReverseProxy{
		Transport: localTransport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&url.URL{Scheme: "http", Host: p.address()})
			pr.Out.Header.Set("Authorization", "Bearer "+p.Token)
			pr.Out.Header.Del("Cookie")
		},
	}
	proxy.ServeHTTP(w, r)
}
