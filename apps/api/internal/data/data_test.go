package data

import (
	"io"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"

	"api/internal/biz"
	"api/internal/conf"
)

func TestNewDataUsesSingleConnectionPoolAndHandlesConcurrentWrites(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "dockery.db")
	cfg := &conf.Data{
		Database: conf.Database{
			Driver: "sqlite",
			Source: "file:" + dbPath + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)",
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	d, cleanup, err := NewData(cfg, logger)
	if err != nil {
		t.Fatalf("NewData: %v", err)
	}
	t.Cleanup(cleanup)

	if got := d.sqlDB.Stats().MaxOpenConnections; got != 1 {
		t.Fatalf("MaxOpenConnections = %d, want 1", got)
	}

	auditRepo := NewAuditRepo(d)
	var wg sync.WaitGroup
	errs := make(chan error, 32)
	for i := range 32 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- auditRepo.Create(t.Context(), &biz.AuditEntry{
				Actor:   "tester",
				Action:  biz.ActionTokenIssued,
				Target:  "repository:org/app",
				Success: i%2 == 0,
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent write failed: %v", err)
		}
	}
}
