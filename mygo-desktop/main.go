package main

import (
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

//go:embed bridge.js
var preload string

//go:embed check.js
var checkScript string

type Desktop struct {
	backend *Backend
	legacy  string
}

func (d Desktop) LegacyStorage() (map[string]string, error) {
	return readLegacyStorage(d.legacy)
}

func (d Desktop) Connect() (Connection, error) {
	return d.backend.Start()
}

func (d Desktop) Restart() (Connection, error) {
	return d.backend.Restart()
}

func (d Desktop) Running() bool {
	return d.backend.current().running()
}

func configureWebView(platform string) error {
	if platform != "windows" || os.Getenv("AGENTNEXUS_MYGO_SYSTEM_RENDERER") == "1" {
		return nil
	}
	const key = "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"
	args := os.Getenv(key)
	if strings.Contains(args, "--enable-features") || strings.Contains(args, "--disable-features") {
		return nil
	}
	if args != "" {
		args += " "
	}
	return os.Setenv(key, args+"--disable-features=SkiaGraphite")
}

func run() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir := filepath.Dir(exe)
	if runtime.GOOS == "darwin" && filepath.Base(dir) == "MacOS" {
		dir = filepath.Join(filepath.Dir(dir), "Resources")
	}
	web := filepath.Join(dir, "web")
	if _, err := os.Stat(filepath.Join(web, "index.html")); err != nil {
		return err
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	isolated := os.Getenv("AGENTNEXUS_MYGO_PROFILE")
	p, err := resolveProfile(base, user, isolated, os.Getenv("AGENTNEXUS_HOME"))
	if err != nil {
		return err
	}
	mygo.App.SetName("AgentNexus")
	mygo.App.SetPath(mygo.PathUserData, p.ui)
	if !mygo.App.RequestSingleInstanceLock() {
		return nil
	}
	script := preload
	if isolated != "" && len(os.Args) == 2 && os.Args[1] == "--smoke-test" {
		encoded, _ := json.Marshal(isolated)
		script += "\n;(" + checkScript + ")(" + string(encoded) + ")"
	}
	name := "agentnexus"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(dir, "backend", name)
	if _, err := os.Stat(binary); os.IsNotExist(err) && filepath.Base(exe) == "mygo-desktop"+strings.TrimPrefix(name, "agentnexus") {
		binary = filepath.Join(dir, name)
	}
	backend := newBackend(binary, p.home)
	if err := configureWebView(runtime.GOOS); err != nil {
		return err
	}
	defer backend.close()
	mux := http.NewServeMux()
	mux.Handle("/api/", backend)
	mux.Handle("/alive", backend)
	mux.Handle("/health", backend)
	mux.Handle("/", mygo.FileServer(os.DirFS(web)))
	if err := mygo.Protocol.Handle("mygo", mux); err != nil {
		return err
	}
	mygo.BindWindowControls()
	mygo.Bind(Desktop{backend: backend, legacy: p.legacy}, Files{}, &Projects{file: filepath.Join(p.ui, "workspace.json")})
	mygo.App.OnWindowAllClosed(mygo.App.Quit)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "AgentNexus", URL: "/", Frameless: true,
			Page:  mygo.PageOptions{PreloadScript: script},
			Width: 1280, Height: 800, MinWidth: 900, MinHeight: 600, BackgroundColor: "#111318",
		})
		mygo.App.OnSecondInstance(func([]string, string) { win.Restore(); win.Show(); win.Focus() })
		win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
	})
	return mygo.App.Run()
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
