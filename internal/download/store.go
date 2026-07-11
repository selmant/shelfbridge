package download

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"github.com/selmant/annaindexer/internal/model"
)

var ErrNotFound = errors.New("download id not found")

type PendingGrab struct {
	Source      model.SourceName
	RemoteKey   string
	Title       string
	Author      string
	Format      string
	SizeBytes   int64
	Magnet      string
	Filename    string
	DirectURL   string
	Expires     time.Time
}

type Store struct {
	mu   sync.RWMutex
	ttl  time.Duration
	data map[string]PendingGrab
}

func NewStore(ttl time.Duration) *Store {
	return &Store{
		ttl:  ttl,
		data: make(map[string]PendingGrab),
	}
}

func (s *Store) Put(grab PendingGrab) (string, error) {
	id, err := randomID()
	if err != nil {
		return "", err
	}
	grab.Expires = time.Now().Add(s.ttl)
	s.mu.Lock()
	s.data[id] = grab
	s.mu.Unlock()
	return id, nil
}

func (s *Store) Get(id string) (PendingGrab, error) {
	s.mu.RLock()
	grab, ok := s.data[id]
	s.mu.RUnlock()
	if !ok || time.Now().After(grab.Expires) {
		return PendingGrab{}, ErrNotFound
	}
	return grab, nil
}

func (s *Store) SetDirectURL(id, url string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	grab, ok := s.data[id]
	if !ok || time.Now().After(grab.Expires) {
		return ErrNotFound
	}
	grab.DirectURL = url
	s.data[id] = grab
	return nil
}

func randomID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}
