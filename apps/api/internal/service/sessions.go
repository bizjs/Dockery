package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"api/internal/conf"
)

const sessionSweepInterval = time.Minute

type webSession struct {
	userID    int
	expiresAt time.Time
}

type webSessions struct {
	name   string
	secure bool
	ttl    time.Duration

	mu      sync.Mutex
	entries map[string]webSession
}

func newWebSessions(config conf.DockerySession) (*webSessions, func()) {
	name := config.CookieName
	if name == "" {
		name = "dockery_session"
	}
	ttl := time.Duration(config.TTLHours) * time.Hour
	if ttl <= 0 {
		ttl = 7 * 24 * time.Hour
	}
	sessions := &webSessions{name: name, secure: config.CookieSecure, ttl: ttl, entries: make(map[string]webSession)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(sessionSweepInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				sessions.removeExpired(now)
			}
		}
	}()
	return sessions, func() {
		cancel()
		<-done
	}
}

func (s *webSessions) removeExpired(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, entry := range s.entries {
		if !now.Before(entry.expiresAt) {
			delete(s.entries, id)
		}
	}
}

func (s *webSessions) start(w http.ResponseWriter, r *http.Request, userID int) {
	var token [32]byte
	// crypto/rand either fills the buffer or terminates on Go 1.25+.
	_, _ = rand.Read(token[:])
	id := hex.EncodeToString(token[:])
	now := time.Now()

	s.mu.Lock()
	if previous, err := r.Cookie(s.name); err == nil {
		delete(s.entries, previous.Value)
	}
	s.entries[id] = webSession{userID: userID, expiresAt: now.Add(s.ttl)}
	s.mu.Unlock()

	s.setCookie(w, id, int(s.ttl.Seconds()))
}

func (s *webSessions) userID(r *http.Request) (int, bool) {
	cookie, err := r.Cookie(s.name)
	if err != nil {
		return 0, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[cookie.Value]
	if !ok || !time.Now().Before(entry.expiresAt) {
		delete(s.entries, cookie.Value)
		return 0, false
	}
	return entry.userID, true
}

func (s *webSessions) end(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(s.name); err == nil {
		s.mu.Lock()
		delete(s.entries, cookie.Value)
		s.mu.Unlock()
	}
	s.setCookie(w, "", -1)
}

func (s *webSessions) setCookie(w http.ResponseWriter, id string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: s.name, Value: id, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode,
	})
}
