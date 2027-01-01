package zlib

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
)

// errSessionRefused means the API no longer accepts the session.
var errSessionRefused = errors.New("session refused")

// sessionRefused: the API answers 400 "Access denied" without a valid session.
func sessionRefused(status int) bool {
	return status == http.StatusBadRequest || status == http.StatusUnauthorized
}

type savedSession struct {
	Base    string            `json:"base"`
	Account string            `json:"account"` // hash, to notice a changed account
	Cookies map[string]string `json:"cookies"`
}

func (s *Source) sessionPath() string {
	if s.cfg.DataDir == "" || !s.hasCredentials() {
		return ""
	}
	return filepath.Join(s.cfg.DataDir, "zlib-session.json")
}

func (s *Source) accountHash() string {
	sum := sha256.Sum256([]byte(s.cfg.ZLibEmail))
	return hex.EncodeToString(sum[:])
}

// saveSession keeps the login cookies for the next start. Failing to save is
// not an error for the caller: the session works until the process ends.
func (s *Source) saveSession(base string) {
	path := s.sessionPath()
	u, err := url.Parse(base)
	if path == "" || err != nil {
		return
	}
	saved := savedSession{Base: base, Account: s.accountHash(), Cookies: map[string]string{}}
	for _, c := range s.apiClient.Jar.Cookies(u) {
		saved.Cookies[c.Name] = c.Value
	}
	data, err := json.Marshal(saved)
	if err == nil {
		err = os.MkdirAll(s.cfg.DataDir, 0o700)
	}
	if err == nil {
		err = os.WriteFile(path+".tmp", data, 0o600)
	}
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		slog.Warn("zlib session not saved", "err", err)
	}
}

func (s *Source) restoreSession() {
	path := s.sessionPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			slog.Warn("zlib session not restored", "err", err)
		}
		return
	}
	var saved savedSession
	if err := json.Unmarshal(data, &saved); err != nil {
		slog.Warn("zlib session not restored", "err", err)
		return
	}
	u, err := url.Parse(saved.Base)
	if err != nil || saved.Base != s.apiBase() || saved.Account != s.accountHash() || len(saved.Cookies) == 0 {
		return
	}
	cookies := make([]*http.Cookie, 0, len(saved.Cookies))
	for name, value := range saved.Cookies {
		cookies = append(cookies, &http.Cookie{Name: name, Value: value, Path: "/"})
	}
	s.apiClient.Jar.SetCookies(u, cookies)
	s.loggedIn = true
	slog.Info("zlib session restored")
}

func (s *Source) dropSession() {
	s.mu.Lock()
	s.loggedIn = false
	s.mu.Unlock()
}
