package download

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"

	"github.com/selmant/shelfbridge/internal/model"
)

var ErrNotFound = errors.New("download id not found")

type PendingGrab struct {
	Source    model.SourceName
	RemoteKey string
	Title     string
	Author    string
	Format    string
	SizeBytes int64
	MD5       string
	Magnet    string
	Filename  string
	DirectURL string
	Expires   time.Time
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
	s.removeExpiredLocked(time.Now())
	s.data[id] = grab
	s.mu.Unlock()
	return id, nil
}

func (s *Store) Get(id string) (PendingGrab, error) {
	now := time.Now()
	s.mu.Lock()
	grab, ok := s.data[id]
	if !ok || now.After(grab.Expires) {
		if ok {
			delete(s.data, id)
		}
		s.mu.Unlock()
		return PendingGrab{}, ErrNotFound
	}
	s.mu.Unlock()
	return grab, nil
}

func (s *Store) removeExpiredLocked(now time.Time) {
	for id, grab := range s.data {
		if now.After(grab.Expires) {
			delete(s.data, id)
		}
	}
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
