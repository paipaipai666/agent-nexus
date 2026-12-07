package server

import (
	"crypto/rand"
	"encoding/base64"
	"sync"
)

var (
	authMu    sync.RWMutex
	authToken string
)

func GenerateToken() string {
	buffer := make([]byte, 32)
	_, _ = rand.Read(buffer)
	token := base64.RawURLEncoding.EncodeToString(buffer)
	authMu.Lock()
	authToken = token
	authMu.Unlock()
	return token
}

func GetToken() string {
	authMu.RLock()
	defer authMu.RUnlock()
	return authToken
}

func SetToken(token string) {
	authMu.Lock()
	authToken = token
	authMu.Unlock()
}
