package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), filepath.Join(t.TempDir(), "domestic-dispute.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestSessions(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	r := Record{ID: "s1", TVHash: "tv", PairCode: "ABC123", State: []byte(`{"a":1}`), CreatedAt: now, UpdatedAt: now}
	if err := s.Save(ctx, r); err != nil {
		t.Fatal(err)
	}
	id, err := s.SessionByPairCode(ctx, "ABC123")
	if err != nil || id != "s1" {
		t.Fatalf("pair code lookup: %q %v", id, err)
	}
	r.PairCode, r.ControllerHash, r.State = "", "ctl", []byte(`{"a":2}`)
	if err := s.Save(ctx, r); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load(ctx, "s1")
	if err != nil || string(got.State) != `{"a":2}` || got.ControllerHash != "ctl" || got.PairCode != "" || !got.CreatedAt.Equal(now) {
		t.Fatalf("load: %+v %v", got, err)
	}
	if _, err := s.SessionByPairCode(ctx, "ABC123"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("old code should be gone: %v", err)
	}
	if _, err := s.Load(ctx, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	unpaired := Record{ID: "s2", TVHash: "tv", State: []byte(`{}`), CreatedAt: now, UpdatedAt: now}
	if err := s.Save(ctx, unpaired); err != nil {
		t.Fatal(err)
	}
	n, err := s.Prune(ctx, now.Add(-time.Hour), now.Add(time.Minute))
	if err != nil || n != 1 {
		t.Fatalf("prune: %d %v", n, err)
	}
	if _, err := s.Load(ctx, "s1"); err != nil {
		t.Fatal("the paired session should survive")
	}
}

func TestQuestionUses(t *testing.T) {
	ctx := context.Background()
	s := open(t)
	now := time.Now()
	for _, id := range []string{"q1", "q2", "q1"} {
		if err := s.MarkUsed(ctx, id, now); err != nil {
			t.Fatal(err)
		}
	}
	uses, err := s.Uses(ctx)
	if err != nil || uses["q1"] != 2 || uses["q2"] != 1 {
		t.Fatalf("uses %v %v", uses, err)
	}
}

func TestReopenKeepsData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "domestic-dispute.db")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.Save(ctx, Record{ID: "s1", TVHash: "x", State: []byte(`{}`), CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.Load(ctx, "s1"); err != nil {
		t.Fatal(err)
	}
}
