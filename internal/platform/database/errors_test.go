package database

import (
	"errors"
	"fmt"
	"testing"

	"moravia-control/pkg/apperror"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

func TestTranslateError(t *testing.T) {
	if TranslateError(nil, "x") != nil {
		t.Error("nil must stay nil")
	}

	own := apperror.BusinessRule("CASH_REGISTER_CLOSED", "La caja está cerrada")
	if TranslateError(own, "x") != error(own) {
		t.Error("an *apperror.Error must be returned unchanged")
	}

	cases := []struct {
		name       string
		err        error
		want       error
		constraint string
	}{
		{"not found", gorm.ErrRecordNotFound, ErrNotFound, ""},
		{"duplicate", fmt.Errorf("driver: %w", &pgconn.PgError{Code: "23505", ConstraintName: "uq_routes_code"}), ErrDuplicate, "uq_routes_code"},
		{"foreign key", &pgconn.PgError{Code: "23503", ConstraintName: "fk_trips_route"}, ErrInvalidReference, "fk_trips_route"},
	}
	for _, tc := range cases {
		translated := TranslateError(tc.err, "save route")
		if !errors.Is(translated, tc.want) {
			t.Errorf("%s: got %v", tc.name, translated)
		}
		if !errors.Is(translated, tc.err) {
			t.Errorf("%s: must keep the original error as the cause", tc.name)
		}
		if ViolatedConstraint(translated) != tc.constraint {
			t.Errorf("%s: constraint = %q, want %q", tc.name, ViolatedConstraint(translated), tc.constraint)
		}
	}

	other := TranslateError(&pgconn.PgError{Code: "40001"}, "save route")
	if !apperror.IsKind(other, apperror.KindInternal) {
		t.Errorf("an unknown error must be internal, got %v", other)
	}
}

func TestTranslateErrorWithPostgres(t *testing.T) {
	db := connectTestDB(t)
	createTestTable(t, db)

	if err := db.Create(&testRow{ID: 1, Name: "repeated"}).Error; err != nil {
		t.Fatal(err)
	}
	err := TranslateError(db.Create(&testRow{ID: 2, Name: "repeated"}).Error, "create row")
	if !errors.Is(err, ErrDuplicate) || ViolatedConstraint(err) != "uq_database_test_rows_name" {
		t.Errorf("real duplicate: err=%v constraint=%q", err, ViolatedConstraint(err))
	}

	var row testRow
	err = TranslateError(db.First(&row, 99).Error, "find row")
	if !errors.Is(err, ErrNotFound) {
		t.Errorf("real not found: %v", err)
	}
}
