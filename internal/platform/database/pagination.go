package database

import (
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Sortable es la lista de campos por los que se puede ordenar una consulta
// paginada: nombre público (el del query string) → columna SQL.
type Sortable struct {
	Columns map[string]string
	Default string // columna que desempata y garantiza un orden estable, p. ej. "id"
}

// FindPage cuenta los registros de query y trae la página pedida, ordenada
// solo por columnas permitidas. query debe traer el modelo o la tabla y los
// filtros, y armarse en cada llamada: GORM modifica en el lugar una consulta
// encadenada, así que no se reutiliza. fetchOnly se aplica únicamente a la
// consulta que trae los elementos (p. ej. Preload), no al conteo.
func FindPage[M any](
	query *gorm.DB,
	req pagination.Request,
	sortable Sortable,
	fetchOnly ...func(*gorm.DB) *gorm.DB,
) (pagination.Page[M], error) {
	req = req.Normalized()

	orderBy, err := sortable.orderBy(req)
	if err != nil {
		return pagination.Page[M]{}, err
	}

	var total int64
	if err := query.Session(&gorm.Session{}).Count(&total).Error; err != nil {
		return pagination.Page[M]{}, TranslateError(err, "count page records")
	}

	var items []M
	if int64(req.Offset()) < total {
		fetch := query.Session(&gorm.Session{}).Scopes(fetchOnly...)
		if len(orderBy.Columns) > 0 {
			fetch = fetch.Clauses(orderBy)
		}
		err := fetch.Offset(req.Offset()).Limit(req.Limit).Find(&items).Error
		if err != nil {
			return pagination.Page[M]{}, TranslateError(err, "fetch page records")
		}
	}
	return pagination.NewPage(items, req, total), nil
}

// orderBy arma el ORDER BY como columnas de GORM, nunca como texto crudo, y
// agrega la columna por defecto al final para desempatar.
func (s Sortable) orderBy(req pagination.Request) (clause.OrderBy, error) {
	criteria, err := req.Criteria()
	if err != nil {
		return clause.OrderBy{}, err
	}

	columns := make([]clause.OrderByColumn, 0, len(criteria)+1)
	for _, criterion := range criteria {
		column, allowed := s.Columns[criterion.Field]
		if !allowed {
			return clause.OrderBy{}, pagination.ErrInvalidSort.WithDetails([]apperror.InvalidField{
				{Field: "sort", Rule: "allowed", Param: criterion.Field},
			})
		}
		columns = append(columns, clause.OrderByColumn{
			Column: clause.Column{Name: column},
			Desc:   criterion.Descending,
		})
	}
	if s.Default != "" {
		columns = append(columns, clause.OrderByColumn{Column: clause.Column{Name: s.Default}})
	}
	return clause.OrderBy{Columns: columns}, nil
}
