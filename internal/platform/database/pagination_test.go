package database

import (
	"errors"
	"fmt"
	"testing"

	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"gorm.io/gorm"
)

var testSortable = Sortable{
	Columns: map[string]string{"name": "name", "code": "id"},
	Default: "id",
}

func TestOrderByClause(t *testing.T) {
	orderBy, err := testSortable.orderBy(pagination.Request{Sort: "name:desc,code"})
	if err != nil {
		t.Fatal(err)
	}
	columns := orderBy.Columns
	if len(columns) != 3 ||
		columns[0].Column.Name != "name" || !columns[0].Desc ||
		columns[1].Column.Name != "id" || columns[1].Desc ||
		columns[2].Column.Name != "id" {
		t.Errorf("columns = %+v", columns)
	}

	_, err = testSortable.orderBy(pagination.Request{Sort: "key:desc"})
	if !errors.Is(err, pagination.ErrInvalidSort) {
		t.Fatalf("a field that is not allowed must return ErrInvalidSort, got %v", err)
	}
	e, _ := apperror.As(err)
	if fields, _ := e.Details().([]apperror.InvalidField); len(fields) != 1 || fields[0].Rule != "allowed" || fields[0].Param != "key" {
		t.Errorf("details = %+v", e.Details())
	}
}

func TestFindPage(t *testing.T) {
	db := connectTestDB(t)
	createTestTable(t, db)
	for i := 1; i <= 25; i++ {
		if err := db.Create(&testRow{ID: i, Name: fmt.Sprintf("n%02d", i)}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Cada búsqueda arma su consulta: una consulta de GORM encadenada no se reutiliza.
	query := func() *gorm.DB { return db.Model(&testRow{}) }

	page, err := FindPage[testRow](query(), pagination.Request{Page: 2, Limit: 10, Sort: "name:desc"}, testSortable)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 10 || page.Items[0].Name != "n15" || page.Items[9].Name != "n06" ||
		page.TotalItems != 25 || page.TotalPages != 3 || page.Number != 2 {
		t.Errorf("page 2 = %+v", page)
	}

	filtered, err := FindPage[testRow](query().Where("id <= ?", 5), pagination.Request{}, testSortable)
	if err != nil || filtered.TotalItems != 5 || len(filtered.Items) != 5 || filtered.Items[0].ID != 1 {
		t.Errorf("with filter: err=%v page=%+v", err, filtered)
	}

	outOfRange, err := FindPage[testRow](query(), pagination.Request{Page: 9, Limit: 10}, testSortable)
	if err != nil || len(outOfRange.Items) != 0 || outOfRange.TotalItems != 25 {
		t.Errorf("page out of range: err=%v page=%+v", err, outOfRange)
	}

	if _, err := FindPage[testRow](query(), pagination.Request{Sort: "key"}, testSortable); !errors.Is(err, pagination.ErrInvalidSort) {
		t.Errorf("sort not allowed: want ErrInvalidSort, got %v", err)
	}
}
