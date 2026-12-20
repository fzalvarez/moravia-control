package database

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

func TestInTransaction(t *testing.T) {
	db := connectTestDB(t)
	createTestTable(t, db)
	txs := NewTransactions(db)
	ctx := context.Background()
	errFail := errors.New("use case failure")

	insert := func(ctx context.Context, id int) error {
		return Conn(ctx, db).Create(&testRow{ID: id, Name: fmt.Sprintf("row%d", id)}).Error
	}

	t.Run("commits when fn succeeds", func(t *testing.T) {
		err := txs.InTransaction(ctx, func(ctx context.Context) error {
			return insert(ctx, 1)
		})
		if err != nil || countRows(t, db) != 1 {
			t.Errorf("err=%v rows=%d, want 1 row", err, countRows(t, db))
		}
	})

	t.Run("rolls back when fn returns an error", func(t *testing.T) {
		err := txs.InTransaction(ctx, func(ctx context.Context) error {
			if err := Conn(ctx, db).Model(&testRow{}).Where("id = ?", 1).Update("name", "changed").Error; err != nil {
				return err
			}
			return errFail
		})
		var row testRow
		db.First(&row, 1)
		if !errors.Is(err, errFail) || row.Name != "row1" {
			t.Errorf("err=%v name=%q, want the original error and the change rolled back", err, row.Name)
		}
	})

	t.Run("nested call joins the outer transaction", func(t *testing.T) {
		err := txs.InTransaction(ctx, func(ctx context.Context) error {
			if err := insert(ctx, 2); err != nil {
				return err
			}
			if err := txs.InTransaction(ctx, func(ctx context.Context) error {
				return insert(ctx, 3)
			}); err != nil {
				return err
			}
			return errFail
		})
		if !errors.Is(err, errFail) || countRows(t, db) != 1 {
			t.Errorf("err=%v rows=%d, both inserts must be rolled back", err, countRows(t, db))
		}
	})

	t.Run("rolls back when fn panics", func(t *testing.T) {
		func() {
			defer func() { _ = recover() }()
			_ = txs.InTransaction(ctx, func(ctx context.Context) error {
				if err := insert(ctx, 4); err != nil {
					t.Errorf("insert before the panic: %v", err)
				}
				panic("unexpected failure")
			})
		}()
		if countRows(t, db) != 1 {
			t.Errorf("rows=%d, the insert before the panic must be rolled back", countRows(t, db))
		}
	})
}
