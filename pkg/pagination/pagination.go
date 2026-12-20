// Package pagination define los parámetros y el resultado de las consultas
// paginadas. No depende de GORM: la persistencia aplica la Request a la
// consulta y valida los campos de orden contra su lista de columnas permitidas.
//
// Los parámetros llegan en el query string:
//
//	?page=2&limit=20&sort=created_at:desc,name
package pagination

import (
	"strings"

	"moravia-control/pkg/apperror"
)

const (
	DefaultLimit = 10
	MaxLimit     = 100
)

// ErrInvalidSort indica que el parámetro sort no se puede interpretar o
// pide un campo que no se permite ordenar.
var ErrInvalidSort = apperror.Invalid("INVALID_SORT", "El parámetro sort no es válido")

// Request son los parámetros de paginación del query string.
type Request struct {
	Page  int    `form:"page"`
	Limit int    `form:"limit"`
	Sort  string `form:"sort"` // campo[:asc|:desc] separados por coma
}

// Normalized aplica los valores por defecto y el límite máximo.
func (r Request) Normalized() Request {
	if r.Page < 1 {
		r.Page = 1
	}
	switch {
	case r.Limit < 1:
		r.Limit = DefaultLimit
	case r.Limit > MaxLimit:
		r.Limit = MaxLimit
	}
	return r
}

// Offset es la cantidad de registros a saltar (OFFSET) de una
// solicitud normalizada.
func (r Request) Offset() int {
	return (r.Page - 1) * r.Limit
}

// Criterion es un campo de orden: "created_at:desc" → {Field: "created_at", Descending: true}.
type Criterion struct {
	Field      string
	Descending bool
}

// Criteria interpreta Sort. La dirección es opcional (asc por defecto) y no
// distingue mayúsculas. No valida que el campo exista: eso lo hace la
// persistencia contra su lista de columnas permitidas.
func (r Request) Criteria() ([]Criterion, error) {
	parts := strings.Split(r.Sort, ",")
	criteria := make([]Criterion, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		field, dir, _ := strings.Cut(part, ":")
		criterion := Criterion{Field: strings.TrimSpace(field)}
		switch strings.ToLower(strings.TrimSpace(dir)) {
		case "", "asc":
		case "desc":
			criterion.Descending = true
		default:
			return nil, invalidSort(part, "direction")
		}
		if criterion.Field == "" {
			return nil, invalidSort(part, "field")
		}
		criteria = append(criteria, criterion)
	}
	return criteria, nil
}

func invalidSort(part, rule string) error {
	return ErrInvalidSort.WithDetails([]apperror.InvalidField{
		{Field: "sort", Rule: rule, Param: part},
	})
}

// Page es una página de resultados de tipo T.
type Page[T any] struct {
	Items      []T   `json:"items"`
	Number     int   `json:"page"`
	Limit      int   `json:"limit"`
	TotalItems int64 `json:"total_items"`
	TotalPages int   `json:"total_pages"`
}

// NewPage arma la página con los valores que realmente se aplicaron.
func NewPage[T any](items []T, r Request, total int64) Page[T] {
	r = r.Normalized()
	if items == nil {
		items = []T{} // en JSON sale [] y no null
	}
	return Page[T]{
		Items:      items,
		Number:     r.Page,
		Limit:      r.Limit,
		TotalItems: total,
		TotalPages: int((total + int64(r.Limit) - 1) / int64(r.Limit)),
	}
}

// Map transforma los elementos y conserva los datos de paginación
// (modelo GORM → dominio, dominio → DTO).
func Map[T, U any](p Page[T], fn func(T) U) Page[U] {
	items := make([]U, len(p.Items))
	for i, e := range p.Items {
		items[i] = fn(e)
	}
	return Page[U]{
		Items:      items,
		Number:     p.Number,
		Limit:      p.Limit,
		TotalItems: p.TotalItems,
		TotalPages: p.TotalPages,
	}
}
