package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"startup-kursach/backend/internal/domain"
	"startup-kursach/backend/internal/testutil"
)

func TestArchiveAndChecksAreSerialized(t *testing.T) {
	db := testutil.Database(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := db.Create(ctx, domain.Service{Name: "Concurrent", Host: "localhost", Port: 443})
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	checked := make(chan error, 1)
	go func() {
		checked <- db.CheckService(ctx, s.ID, "manual", time.Hour, func(context.Context, string, int) (domain.Certificate, error) {
			close(entered)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return domain.Certificate{}, errors.New("fixture failure")
		})
	}()
	<-entered
	archived := make(chan error, 1)
	go func() { _, err := db.Archive(ctx, s.ID); archived <- err }()
	select {
	case err := <-archived:
		t.Fatalf("archive passed active check lock: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if err := <-checked; err != nil {
		t.Fatal(err)
	}
	if err := <-archived; err != nil {
		t.Fatal(err)
	}
	s, err = db.Get(ctx, s.ID)
	if err != nil || s.ArchivedAt == nil || s.LastCheck == nil {
		t.Fatalf("lost serialized updates: %+v %v", s, err)
	}
	called := false
	err = db.CheckService(ctx, s.ID, "scheduled", 0, func(context.Context, string, int) (domain.Certificate, error) {
		called = true
		return domain.Certificate{}, nil
	})
	if !errors.Is(err, domain.ErrArchived) || called {
		t.Fatalf("archived service probed: %v %v", called, err)
	}
}
