//go:build !windows

package rag

import "net/url"

func systemProxyURL() *url.URL {
	return nil
}
