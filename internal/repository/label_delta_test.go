//go:build test

package repository

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"testing"
	"time"

	"windshift/internal/database"
	"windshift/internal/testutils"
)

type labelMeasuredTx struct {
	database.Tx
	writes int
	rows   int64
}

func (tx *labelMeasuredTx) ExecWriteContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	tx.writes++
	result, err := tx.Tx.ExecWriteContext(ctx, query, args...)
	if err == nil {
		count, _ := result.RowsAffected()
		tx.rows += count
	}
	return result, err
}

func TestReplaceLabelsRetainsAssociationsAndBatchesDelta(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	data := setupRepositoryTestData(t, db)
	repo := NewLabelRepository(db.Database)
	ids := make([]int, 24)
	for i := range ids {
		id, _, err := repo.Create(fmt.Sprintf("delta-%02d", i), "#123456")
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = int(id)
	}
	if err := repo.ReplaceItemLabels(data.ItemID, ids[:20]); err != nil {
		t.Fatal(err)
	}
	var retainedID int
	if err := db.QueryRow("SELECT id FROM item_labels WHERE item_id = ? AND label_id = ?", data.ItemID, ids[0]).Scan(&retainedID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		target []int
		writes int
		rows   int64
	}{
		{"add one", ids[:21], 1, 1},
		{"no-op duplicates", append(slices.Clone(ids[:21]), ids[0]), 0, 0},
		{"remove and batch add", append(slices.Clone(ids[:19]), ids[21:]...), 2, 5},
		{"clear", nil, 1, 22},
		{"empty no-op", []int{}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start := time.Now()
			tx, err := db.Begin()
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			measured := &labelMeasuredTx{Tx: tx}
			if err := repo.ReplaceItemLabelsTx(context.Background(), measured, data.ItemID, tc.target); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: writes=%d affected_rows=%d transaction=%s", db.Engine, measured.writes, measured.rows, time.Since(start))
			if measured.writes != tc.writes || measured.rows != tc.rows {
				t.Errorf("writes=%d rows=%d want=%d/%d", measured.writes, measured.rows, tc.writes, tc.rows)
			}
			labels, err := repo.ListForItem(data.ItemID)
			if err != nil {
				t.Fatal(err)
			}
			want := slices.Clone(tc.target)
			slices.Sort(want)
			want = slices.Compact(want)
			got := make([]int, len(labels))
			for i := range labels {
				got[i] = labels[i].ID
			}
			slices.Sort(got)
			if !slices.Equal(got, want) {
				t.Fatalf("labels=%v want=%v", got, want)
			}
			if len(want) > 0 {
				var id int
				if err := db.QueryRow("SELECT id FROM item_labels WHERE item_id = ? AND label_id = ?", data.ItemID, ids[0]).Scan(&id); err != nil {
					t.Fatal(err)
				}
				if id != retainedID {
					t.Errorf("retained association replaced: %d -> %d", retainedID, id)
				}
			}
		})
	}
}

func TestReplaceLabelDeltaRollsBackOnMissingLabel(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	data := setupRepositoryTestData(t, db)
	repo := NewLabelRepository(db.Database)
	id, _, err := repo.Create("retained on rollback", "#123456")
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceItemLabels(data.ItemID, []int{int(id)}); err != nil {
		t.Fatal(err)
	}
	if err := repo.ReplaceItemLabels(data.ItemID, []int{99999999}); err == nil {
		t.Fatal("expected foreign-key failure")
	}
	labels, err := repo.ListForItem(data.ItemID)
	if err != nil || len(labels) != 1 || labels[0].ID != int(id) {
		t.Fatalf("rollback lost labels: %v, %v", labels, err)
	}
}

func TestLabelDeltaLargeSetUsesBoundedBatches(t *testing.T) {
	db := testutils.CreateTestDB(t, true)
	data := setupRepositoryTestData(t, db)
	repo := NewLabelRepository(db.Database)
	ids := make([]int, 401)
	if err := database.WithTx(db.Database, func(tx database.Tx) error {
		for i := range ids {
			if err := tx.QueryRowWrite("INSERT INTO labels (name) VALUES (?) RETURNING id", fmt.Sprintf("large-delta-%d", i)).Scan(&ids[i]); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, target := range [][]int{ids, nil} {
		err := database.WithTx(db.Database, func(tx database.Tx) error {
			measured := &labelMeasuredTx{Tx: tx}
			if err := repo.ReplaceItemLabelsTx(context.Background(), measured, data.ItemID, target); err != nil {
				return err
			}
			if measured.writes != 2 || measured.rows != 401 {
				t.Errorf("large delta: writes=%d rows=%d", measured.writes, measured.rows)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		labels, err := repo.ListForItem(data.ItemID)
		if err != nil || len(labels) != len(target) {
			t.Fatalf("large set count=%d want=%d err=%v", len(labels), len(target), err)
		}
	}
}
