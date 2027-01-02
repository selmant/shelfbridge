package zlib

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

// errSessionRefused means the API no longer accepts the session.
var errSessionRefused = errors.New("session refused")

var loginErrorRe = regexp.MustCompile(`(?i)access denied|log.?in|sign.?in|unauthori[sz]ed|session`)

// apiError returns what an API reply reports as wrong, or nil. Without a
// valid session the API answers 400 "Access denied"; a 400 with another
// message is about the request, and a new login would not help.
func apiError(status int, body []byte) error {
	var reply struct {
		Success flexString `json:"success"`
		Error   flexString `json:"error"`
	}
	jsonErr := json.Unmarshal(body, &reply)
	text := string(reply.Error)
	switch {
	case status == http.StatusUnauthorized,
		status == http.StatusBadRequest && text == "" && (jsonErr == nil || len(body) == 0),
		loginErrorRe.MatchString(text):
		return fmt.Errorf("HTTP %d %s: %w", status, text, errSessionRefused)
	case jsonErr != nil:
		return noReply(fmt.Errorf("HTTP %d without an api reply (browser check?)", status))
	case status >= http.StatusInternalServerError:
		return noReply(fmt.Errorf("HTTP %d %s", status, text))
	case status != http.StatusOK || text != "":
		return fmt.Errorf("HTTP %d %s", status, text)
	case reply.Success == "0" || reply.Success == "false":
		return errors.New("the api reports a failure without a reason")
	}
	return nil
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
	if err != nil || !slices.Contains(s.apiMirrors(), saved.Base) || saved.Account != s.accountHash() || len(saved.Cookies) == 0 {
		return
	}
	cookies := make([]*http.Cookie, 0, len(saved.Cookies))
	for name, value := range saved.Cookies {
		cookies = append(cookies, &http.Cookie{Name: name, Value: value, Path: "/"})
	}
	s.apiClient.Jar.SetCookies(u, cookies)
	s.logins++
	s.sessions[saved.Base] = s.logins
	slog.Info("zlib session restored")
}

// dropSession forgets the refused session, unless another request has
// already replaced it with a new login. Its cookies go too: the saved ones come
// back without their domain, so a new login would not replace them.
func (s *Source) dropSession(base string, session int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions[base] == session {
		delete(s.sessions, base)
		if u, err := url.Parse(base); err == nil {
			old := s.apiClient.Jar.Cookies(u)
			for _, c := range old {
				c.Path, c.MaxAge = "/", -1
			}
			s.apiClient.Jar.SetCookies(u, old)
		}
	}
}
