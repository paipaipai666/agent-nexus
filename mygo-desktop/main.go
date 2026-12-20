package main

import (
	_ "embed"
	"errors"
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

type Desktop struct {
	backend *Backend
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
	web := filepath.Join(dir, "web")
	if _, err := os.Stat(filepath.Join(web, "index.html")); err != nil {
		return err
	}
	mygo.App.SetName("AgentNexus MyGo Preview")
	if profile := os.Getenv("AGENTNEXUS_MYGO_PROFILE"); profile != "" {
		if !filepath.IsAbs(profile) {
			return errors.New("AGENTNEXUS_MYGO_PROFILE must be an absolute directory")
		}
		mygo.App.SetPath(mygo.PathUserData, profile)
	}
	home, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	name := "agentnexus"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	backend := newBackend(filepath.Join(dir, name), home)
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
	mygo.Bind(Desktop{backend: backend}, Files{}, &Projects{file: filepath.Join(home, "workspace.json")})
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "AgentNexus MyGo Preview", URL: "/", Frameless: true,
			Page:  mygo.PageOptions{PreloadScript: preload},
			Width: 1280, Height: 800, MinWidth: 900, MinHeight: 600, BackgroundColor: "#111318",
		})
		win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { e.PreventDefault() })
	})
	return mygo.App.Run()
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
