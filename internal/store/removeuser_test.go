package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestRemoveUserAndSeats(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "stow.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	admin, _ := s.UpsertUser(ctx, "local:a@x", "a@x", "A", true)
	b, _ := s.UpsertUser(ctx, "local:b@x", "b@x", "B", false)
	if err := s.CreateSession(ctx, "tok", b.ID, "web"); err != nil {
		t.Fatal(err)
	}
	MayAddUser = func(ctx context.Context, have int) error {
		if have >= 2 {
			return errors.New("full")
		}
		return nil
	}
	defer func() { MayAddUser = nil }()
	if _, err := s.UpsertUser(ctx, "local:c@x", "c@x", "C", false); err == nil {
		t.Fatal("a third seat taken")
	}
	if _, err := s.UpsertUser(ctx, "local:b@x", "b@x", "B2", false); err != nil {
		t.Fatalf("someone already here kept out: %v", err)
	}
	if err := s.RemoveUser(ctx, admin.ID); err == nil {
		t.Fatal("admin removed")
	}
	if err := s.RemoveUser(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SessionUser(ctx, "tok"); err == nil {
		t.Fatal("session lives on")
	}
	if _, err := s.UpsertUser(ctx, "local:c@x", "c@x", "C", false); err != nil {
		t.Fatalf("the freed seat: %v", err)
	}
}
