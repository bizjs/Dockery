package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"api/internal/conf"
)

func TestWebSessionsReapExpiredEntriesWithoutLoginTraffic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sessions, stop := newWebSessions(conf.DockerySession{TTLHours: 1})
		defer stop()
		login := func() {
			request := httptest.NewRequest(http.MethodPost, "/api/auth/login", nil)
			sessions.start(httptest.NewRecorder(), request, 1)
		}
		count := func() int {
			sessions.mu.Lock()
			defer sessions.mu.Unlock()
			return len(sessions.entries)
		}

		login()
		time.Sleep(30 * time.Minute)
		login()
		time.Sleep(31 * time.Minute)
		synctest.Wait()
		if got := count(); got != 1 {
			t.Fatalf("expected the active session only after the first expired, got %d", got)
		}

		stop()
		time.Sleep(30 * time.Minute)
		synctest.Wait()
		if got := count(); got != 1 {
			t.Fatalf("session cleanup ran after shutdown: got %d entries", got)
		}
	})
}
