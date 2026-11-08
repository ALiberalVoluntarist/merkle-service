//go:build integration

package store_test

import (
	"bytes"
	"log/slog"
	"testing"
	"time"

	as "github.com/aerospike/aerospike-client-go/v8"

	"github.com/bsv-blockchain/merkle-service/internal/store"
)

// TestRegistrationStore_MinedMark_RoundTripAndTTLPreserved: BatchMarkMined
// writes the mark and the post-mine TTL in one batch; a later
// AddReturningMined for another URL returns the mark and leaves the TTL in
// place (the pre-fix Add reset it to never-expire).
func TestRegistrationStore_MinedMark_RoundTripAndTTLPreserved(t *testing.T) {
	client := newAerospikeClient(t)
	setName := uniqueSet(t, "reg_mined")
	regStore := store.NewRegistrationStore(client, setName, 3, 100, 0, slog.Default())

	txid := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	_, mined, err := regStore.AddReturningMined(txid, "https://a.example/cb", "tok-a")
	if err != nil {
		t.Fatalf("AddReturningMined: %v", err)
	}
	if mined {
		t.Fatal("fresh registration reported mined")
	}

	mark := store.MinedMark{
		BlockHash:    "00000000000000001499a2239b7a2f921fd1b932669dba773f4a77bc48ceb0d5",
		BlockHeight:  974207,
		SubtreeIndex: 3,
		Path:         []byte{0xde, 0xad, 0xbe, 0xef},
	}
	if err := regStore.BatchMarkMined(map[string]store.MinedMark{txid: mark}, 30*time.Minute); err != nil {
		t.Fatalf("BatchMarkMined: %v", err)
	}

	got, mined, err := regStore.AddReturningMined(txid, "https://b.example/cb", "tok-b")
	if err != nil {
		t.Fatalf("AddReturningMined after mark: %v", err)
	}
	if !mined {
		t.Fatal("expected mined=true after BatchMarkMined")
	}
	if got.BlockHash != mark.BlockHash || got.BlockHeight != mark.BlockHeight || got.SubtreeIndex != mark.SubtreeIndex || !bytes.Equal(got.Path, mark.Path) {
		t.Errorf("mark = %+v, want %+v", got, mark)
	}

	entries, err := regStore.Get(txid)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if len(entries) != 2 {
		t.Errorf("got %d registrations, want 2", len(entries))
	}

	key, err := as.NewKey("test", setName, txid)
	if err != nil {
		t.Fatalf("NewKey: %v", err)
	}
	rec, err := client.Client().GetHeader(nil, key)
	if err != nil {
		t.Fatalf("GetHeader: %v", err)
	}
	// 30 min minus the few seconds this test took; a reset would read as
	// 0 (never expire) or the namespace default.
	if rec.Expiration < 1700 || rec.Expiration > 1800 {
		t.Errorf("record TTL after late Add = %d s, want ~1800 (post-mine TTL preserved)", rec.Expiration)
	}
}

// TestRegistrationStore_MinedMark_AbsentForUnmarkedRecord: a record the block
// path never touched reports mined=false on every Add.
func TestRegistrationStore_MinedMark_AbsentForUnmarkedRecord(t *testing.T) {
	client := newAerospikeClient(t)
	setName := uniqueSet(t, "reg_unmarked")
	regStore := store.NewRegistrationStore(client, setName, 3, 100, 0, slog.Default())
	txid := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	for _, u := range []string{"https://a.example/cb", "https://b.example/cb"} {
		if _, mined, err := regStore.AddReturningMined(txid, u, ""); err != nil || mined {
			t.Fatalf("AddReturningMined(%s) = mined %v, err %v; want false, nil", u, mined, err)
		}
	}
}
