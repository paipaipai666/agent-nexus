//go:build windows

package rag

import (
	"net/url"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func systemProxyURL() *url.URL {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer key.Close()
	enabled, _, err := key.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return nil
	}
	server, _, err := key.GetStringValue("ProxyServer")
	if err != nil || strings.TrimSpace(server) == "" {
		return nil
	}
	server = strings.TrimSpace(server)
	if strings.Contains(server, "=") {
		for _, part := range strings.Split(server, ";") {
			if strings.HasPrefix(strings.ToLower(part), "https=") {
				server = strings.TrimPrefix(part, "https=")
				break
			}
		}
	}
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	parsed, err := url.Parse(server)
	if err != nil {
		return nil
	}
	return parsed
}
