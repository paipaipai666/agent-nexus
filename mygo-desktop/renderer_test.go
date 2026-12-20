package main

import (
	"os"
	"slices"
	"testing"
)

func TestWebViewRenderer(t *testing.T) {
	const key = "WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"
	const fallback = "--disable-features=SkiaGraphite"
	const debug = "--remote-debugging-port=9876"
	for _, tc := range []struct{ platform, input, system, want string }{
		{"windows", "", "", fallback},
		{"windows", debug, "", debug + " " + fallback},
		{"windows", fallback, "", fallback},
		{"windows", "--enable-features=SkiaGraphite", "", "--enable-features=SkiaGraphite"},
		{"windows", "--disable-features=Other", "", "--disable-features=Other"},
		{"windows", debug, "1", debug},
		{"linux", "", "", ""},
		{"darwin", debug, "", debug},
	} {
		t.Setenv(key, tc.input)
		t.Setenv("AGENTNEXUS_MYGO_SYSTEM_RENDERER", tc.system)
		backend := newBackend("agentnexus", t.TempDir())
		if err := configureWebView(tc.platform); err != nil {
			t.Fatal(err)
		}
		if got := os.Getenv(key); got != tc.want {
			t.Errorf("%s %q: got %q, want %q", tc.platform, tc.input, got, tc.want)
		}
		if !slices.Contains(backend.env, key+"="+tc.input) || !slices.Contains(backend.env, "AGENTNEXUS_HOME="+backend.home) {
			t.Error("backend must retain the original environment and isolated home")
		}
	}
}
