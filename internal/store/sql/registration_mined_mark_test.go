package sql

import (
	"bytes"
	"context"
	"testing"
	"time"

	storepkg "github.com/bsv-blockchain/merkle-service/internal/store"
)

// TestRegistrationStore_MinedMarkRoundTrip: BatchMarkMined stamps the row and
// sets expires_at; a later AddReturningMined for another URL returns the mark
// and keeps both registrations.
func TestRegistrationStore_MinedMarkRoundTrip(t *testing.T) {
	db, d := newTestDB(t)
	s := newRegistrationStore(db, d, 0)

	_, freshMined, freshErr := s.AddReturningMined("tx1", "http://cb1", "tok1")
	if freshErr != nil {
		t.Fatalf("AddReturningMined: %v", freshErr)
	}
	if freshMined {
		t.Fatal("fresh registration reported mined")
	}

	mark := storepkg.MinedMark{BlockHash: "blk", BlockHeight: 42, SubtreeIndex: 7, Path: []byte{1, 2, 3}}
	if markErr := s.BatchMarkMined(map[string]storepkg.MinedMark{"tx1": mark, "unknown": mark}, 30*time.Minute); markErr != nil {
		t.Fatalf("BatchMarkMined: %v", markErr)
	}

	got, mined, err := s.AddReturningMined("tx1", "http://cb2", "tok2")
	if err != nil {
		t.Fatalf("AddReturningMined after mark: %v", err)
	}
	if !mined {
		t.Fatal("expected mined=true after BatchMarkMined")
	}
	if got.BlockHash != mark.BlockHash || got.BlockHeight != mark.BlockHeight || got.SubtreeIndex != mark.SubtreeIndex || !bytes.Equal(got.Path, mark.Path) {
		t.Errorf("mark = %+v, want %+v", got, mark)
	}

	var withTTL int
	if qErr := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM registrations WHERE txid = 'tx1' AND expires_at IS NOT NULL").Scan(&withTTL); qErr != nil {
		t.Fatalf("query expires_at: %v", qErr)
	}
	if withTTL != 1 {
		t.Errorf("expires_at not set by BatchMarkMined")
	}

	entries, err := s.Get("tx1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("got %d registrations, want 2 (late Add must not disturb the row)", len(entries))
	}

	var unknownRows int
	if qErr := db.QueryRowContext(context.Background(), "SELECT COUNT(*) FROM registrations WHERE txid = 'unknown'").Scan(&unknownRows); qErr != nil {
		t.Fatalf("query unknown: %v", qErr)
	}
	if unknownRows != 0 {
		t.Errorf("BatchMarkMined created a row for an unregistered txid")
	}
}

// TestRegistrationStore_MinedMark_ReAddKeepsTTL: Add on a marked row leaves
// expires_at alone (ON CONFLICT DO NOTHING never touches it).
func TestRegistrationStore_MinedMark_ReAddKeepsTTL(t *testing.T) {
	db, d := newTestDB(t)
	s := newRegistrationStore(db, d, 0)
	if err := s.Add("tx1", "http://cb1", ""); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := s.BatchMarkMined(map[string]storepkg.MinedMark{"tx1": {BlockHash: "blk", Path: []byte{9}}}, time.Hour); err != nil {
		t.Fatalf("BatchMarkMined: %v", err)
	}
	var before string
	if err := db.QueryRowContext(context.Background(), "SELECT expires_at FROM registrations WHERE txid = 'tx1'").Scan(&before); err != nil {
		t.Fatalf("read expires_at: %v", err)
	}
	if err := s.Add("tx1", "http://cb2", ""); err != nil {
		t.Fatalf("second Add: %v", err)
	}
	var after string
	if err := db.QueryRowContext(context.Background(), "SELECT expires_at FROM registrations WHERE txid = 'tx1'").Scan(&after); err != nil {
		t.Fatalf("re-read expires_at: %v", err)
	}
	if before == "" || before != after {
		t.Errorf("expires_at changed by a late Add: %q -> %q", before, after)
	}
}
