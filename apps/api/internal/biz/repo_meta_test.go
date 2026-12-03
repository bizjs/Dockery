package biz

import (
	"testing"

	"github.com/go-kratos/kratos/v2/log"
)

func TestEnqueueRefreshIgnoresEmptyRepository(t *testing.T) {
	u := NewRepoMetaUsecase(nil, nil, log.DefaultLogger)
	u.Close()
	u.EnqueueRefresh("")

	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.pending) != 0 {
		t.Fatalf("empty repository was enqueued: %v", u.pending)
	}
}

func TestClose_Idempotent(t *testing.T) {
	u := NewRepoMetaUsecase(nil, nil, log.DefaultLogger)
	u.Close()
	u.Close()
}
