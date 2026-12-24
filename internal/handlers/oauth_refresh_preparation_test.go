//go:build test

package handlers

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"windshift/internal/auth"
	"windshift/internal/database"
)

type refreshTimingDB struct {
	database.Database
	active      atomic.Bool
	started     time.Time
	preparation time.Duration
	occupancy   time.Duration
}

func (db *refreshTimingDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	db.preparation = time.Since(db.started)
	tx, err := db.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	db.active.Store(true)
	return &refreshTimingTx{Tx: tx, db: db, started: time.Now()}, nil
}

type refreshTimingTx struct {
	database.Tx
	db      *refreshTimingDB
	started time.Time
}

func (tx *refreshTimingTx) Commit() error {
	err := tx.Tx.Commit()
	tx.db.occupancy = time.Since(tx.started)
	tx.db.active.Store(false)
	return err
}

func (tx *refreshTimingTx) Rollback() error {
	defer tx.db.active.Store(false)
	return tx.Tx.Rollback()
}

type refreshEntropyObserver struct {
	io.Reader
	active    *atomic.Bool
	salts     atomic.Int32
	saltsInTx atomic.Int32
}

func (r *refreshEntropyObserver) Read(p []byte) (int, error) {
	// bcrypt requests a 16-byte salt; access and refresh credentials use 28 and 32 bytes.
	if len(p) == 16 {
		r.salts.Add(1)
		if r.active.Load() {
			r.saltsInTx.Add(1)
		}
	}
	return r.Reader.Read(p)
}

func TestOAuthRefreshRotationHashesBeforeWriterAcquisition(t *testing.T) {
	h, tm, db, initial := newOAuthRefreshRotationTest(t)
	client, err := h.lookupEnabledClientByClientID(refreshTestClientID)
	if err != nil {
		t.Fatal(err)
	}
	old, err := h.lookupRefreshToken(initial.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}

	hashStart := time.Now()
	if _, err := tm.HashToken(initial.AccessToken); err != nil {
		t.Fatal(err)
	}
	hashDuration := time.Since(hashStart)
	timing := &refreshTimingDB{Database: db}
	h.db = timing
	observer := &refreshEntropyObserver{Reader: rand.Reader, active: &timing.active}
	rand.Reader = observer
	t.Cleanup(func() { rand.Reader = observer.Reader })
	timing.started = time.Now()
	rotation, err := h.rotateRefreshToken(context.Background(), client, old,
		[]string{auth.ScopeMCPAccess, auth.ScopeItemsRead}, refreshTestResource)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("bcrypt reference=%s; pre-transaction preparation=%s; writer transaction occupancy=%s; bcrypt salts in transaction=%d",
		hashDuration, timing.preparation, timing.occupancy, observer.saltsInTx.Load())
	if observer.salts.Load() != 1 {
		t.Fatalf("bcrypt salt requests = %d, want 1", observer.salts.Load())
	}
	if observer.saltsInTx.Load() != 0 {
		t.Error("replacement bcrypt hashing started while holding the writer transaction")
	}
	var hash string
	if err := db.QueryRow(`SELECT token_hash FROM api_tokens WHERE token_prefix = ?`, tm.GetTokenPrefix(rotation.Response.AccessToken)).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	cost, err := bcrypt.Cost([]byte(hash))
	if err != nil || cost != bcrypt.DefaultCost {
		t.Fatalf("bcrypt cost = %d, err=%v, want %d", cost, err, bcrypt.DefaultCost)
	}
}

type refreshRotationFaultDB struct {
	database.Database
	beforeBegin   func() error
	commitFailure bool
}

func (db *refreshRotationFaultDB) BeginTx(ctx context.Context, opts *sql.TxOptions) (database.Tx, error) {
	if db.beforeBegin != nil {
		if err := db.beforeBegin(); err != nil {
			return nil, err
		}
	}
	tx, err := db.Database.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	if db.commitFailure {
		return &refreshCommitFailureTx{Tx: tx}, nil
	}
	return tx, nil
}

type refreshCommitFailureTx struct{ database.Tx }

func (tx *refreshCommitFailureTx) Commit() error {
	return errors.New("injected refresh commit failure")
}

func TestOAuthRefreshRotationRejectsInactiveUserAfterPreparation(t *testing.T) {
	for _, deactivateAtBegin := range []bool{false, true} {
		name := "already inactive"
		if deactivateAtBegin {
			name = "deactivated after preparation"
		}
		t.Run(name, func(t *testing.T) {
			h, _, db, initial := newOAuthRefreshRotationTest(t)
			deactivate := func() error {
				_, err := db.ExecWrite(`UPDATE users SET is_active = false WHERE id = 1`)
				return err
			}
			if deactivateAtBegin {
				h.db = &refreshRotationFaultDB{Database: db, beforeBegin: deactivate}
			} else if err := deactivate(); err != nil {
				t.Fatal(err)
			}
			rr := redeemRefresh(h, initial.RefreshToken)
			if rr.Code != http.StatusInternalServerError {
				t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
			}
			var body map[string]string
			if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if body["error"] != oauthErrServerError || body["error_description"] != "mint replacement access token: cannot create token for inactive user" || len(body) != 2 {
				t.Fatalf("inactive denial = %v", body)
			}
			assertRefreshRotationUnchanged(t, db, initial.RefreshToken)
		})
	}
}

func TestOAuthRefreshRotationReturnsNoCredentialsOnCommitFailure(t *testing.T) {
	h, tm, db, initial := newOAuthRefreshRotationTest(t)
	client, err := h.lookupEnabledClientByClientID(refreshTestClientID)
	if err != nil {
		t.Fatal(err)
	}
	old, err := h.lookupRefreshToken(initial.RefreshToken)
	if err != nil {
		t.Fatal(err)
	}
	h.db = &refreshRotationFaultDB{Database: db, commitFailure: true}
	rotation, err := h.rotateRefreshToken(context.Background(), client, old,
		[]string{auth.ScopeMCPAccess, auth.ScopeItemsRead}, refreshTestResource)
	if rotation != nil || err == nil || err.Error() != "commit refresh rotation: injected refresh commit failure" {
		t.Fatalf("rotation=%v error=%v", rotation, err)
	}
	assertRefreshRotationUnchanged(t, db, initial.RefreshToken)
	if _, _, err := tm.ValidateToken(initial.AccessToken); err != nil {
		t.Fatalf("original credential invalid after rollback: %v", err)
	}
}

func assertRefreshRotationUnchanged(t *testing.T, db database.Database, refreshPlain string) {
	t.Helper()
	var revoked sql.NullTime
	var successor sql.NullInt64
	if err := db.QueryRow(`SELECT revoked_at, rotated_to_id FROM oauth_refresh_tokens WHERE token_hash = ?`, hashRefreshToken(refreshPlain)).Scan(&revoked, &successor); err != nil {
		t.Fatal(err)
	}
	if revoked.Valid || successor.Valid {
		t.Fatalf("old refresh changed: revoked=%v successor=%v", revoked, successor)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM oauth_refresh_tokens`); n != 1 {
		t.Fatalf("refresh rows = %d, want 1", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM api_tokens`); n != 1 {
		t.Fatalf("access rows = %d, want 1", n)
	}
	if n := countRows(t, db, `SELECT COUNT(*) FROM api_tokens WHERE expires_at > CURRENT_TIMESTAMP`); n != 1 {
		t.Fatalf("unexpired access rows = %d, want 1", n)
	}
}
