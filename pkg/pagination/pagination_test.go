package pagination

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"testing"

	"moravia-control/pkg/apperror"
)

func TestNormalized(t *testing.T) {
	cases := []struct {
		in, want Request
	}{
		{Request{}, Request{Page: 1, Limit: DefaultLimit}},
		{Request{Page: -3, Limit: 500}, Request{Page: 1, Limit: MaxLimit}},
		{Request{Page: 2, Limit: 20, Sort: "name"}, Request{Page: 2, Limit: 20, Sort: "name"}},
	}
	for _, tc := range cases {
		if got := tc.in.Normalized(); got != tc.want {
			t.Errorf("Normalized(%+v) = %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestOffset(t *testing.T) {
	if d := (Request{Page: 3, Limit: 20}).Offset(); d != 40 {
		t.Errorf("Offset = %d, want 40", d)
	}
}

func TestCriteria(t *testing.T) {
	cases := []struct {
		sort string
		want []Criterion
	}{
		{"", []Criterion{}},
		{"created_at", []Criterion{{Field: "created_at"}}},
		{"created_at:desc,name", []Criterion{{Field: "created_at", Descending: true}, {Field: "name"}}},
		{" name : DESC , code:asc ", []Criterion{{Field: "name", Descending: true}, {Field: "code"}}},
		{"a,,b,", []Criterion{{Field: "a"}, {Field: "b"}}},
	}
	for _, tc := range cases {
		got, err := Request{Sort: tc.sort}.Criteria()
		if err != nil {
			t.Errorf("Criteria(%q) returned an error: %v", tc.sort, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("Criteria(%q) = %+v, want %+v", tc.sort, got, tc.want)
		}
	}
}

func TestInvalidCriteria(t *testing.T) {
	cases := []struct {
		sort, rule string
	}{
		{"name:down", "direction"},
		{":desc", "field"},
		{"name,date:descending", "direction"},
	}
	for _, tc := range cases {
		_, err := Request{Sort: tc.sort}.Criteria()
		if !errors.Is(err, ErrInvalidSort) {
			t.Errorf("Criteria(%q): want ErrInvalidSort, got %v", tc.sort, err)
			continue
		}
		e, _ := apperror.As(err)
		fields, _ := e.Details().([]apperror.InvalidField)
		if len(fields) != 1 || fields[0].Rule != tc.rule {
			t.Errorf("Criteria(%q): details = %+v, want rule %q", tc.sort, e.Details(), tc.rule)
		}
	}
}

func TestNewPage(t *testing.T) {
	cases := []struct {
		req        Request
		total      int64
		totalPages int
		limit      int
	}{
		{Request{Page: 2, Limit: 20}, 57, 3, 20},
		{Request{Page: 1, Limit: 20}, 60, 3, 20},
		{Request{Page: 1, Limit: 20}, 0, 0, 20},
		{Request{Page: 1, Limit: 500}, 250, 3, MaxLimit}, // informa el límite que se aplicó
	}
	for _, tc := range cases {
		p := NewPage([]int{1}, tc.req, tc.total)
		if p.TotalPages != tc.totalPages || p.Limit != tc.limit {
			t.Errorf("NewPage(%+v, %d): total_pages=%d limit=%d, want %d and %d",
				tc.req, tc.total, p.TotalPages, p.Limit, tc.totalPages, tc.limit)
		}
	}
}

func TestJSON(t *testing.T) {
	data, err := json.Marshal(NewPage[string](nil, Request{Page: 2, Limit: 20}, 57))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"items":[],"page":2,"limit":20,"total_items":57,"total_pages":3}`
	if string(data) != want {
		t.Errorf("JSON = %s, want %s", data, want)
	}
}

func TestMapKeepsPagination(t *testing.T) {
	original := NewPage([]int{1, 2}, Request{Page: 2, Limit: 2}, 5)
	mapped := Map(original, strconv.Itoa)

	if !reflect.DeepEqual(mapped.Items, []string{"1", "2"}) {
		t.Errorf("items = %v", mapped.Items)
	}
	if mapped.Number != 2 || mapped.Limit != 2 || mapped.TotalItems != 5 || mapped.TotalPages != 3 {
		t.Errorf("Map lost the pagination: %+v", mapped)
	}
}
