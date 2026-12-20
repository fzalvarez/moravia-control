package database

import (
	"errors"

	"moravia-control/pkg/apperror"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// Errores que devuelve TranslateError. Los módulos pueden compararlos con
// errors.Is o reemplazarlos por uno propio usando ViolatedConstraint.
var (
	ErrNotFound         = apperror.NotFound(apperror.CodeNotFound, "El recurso no existe")
	ErrDuplicate        = apperror.Conflict("DUPLICATE_RECORD", "Ya existe un registro con esos datos")
	ErrInvalidReference = apperror.Conflict("INVALID_REFERENCE", "El registro hace referencia a un dato inexistente o que está en uso")
)

// Códigos SQLSTATE de PostgreSQL que se traducen.
const (
	sqlStateUniqueViolation     = "23505"
	sqlStateForeignKeyViolation = "23503"
)

// TranslateError convierte un error de GORM o PostgreSQL en un error de la
// aplicación. operation describe lo que se intentaba hacer ("save sale") y
// va a los logs. Un error que ya es *apperror.Error se devuelve sin cambios.
func TranslateError(err error, operation string) error {
	if err == nil {
		return nil
	}
	if _, ok := apperror.As(err); ok {
		return err
	}
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrNotFound.WithData("operation", operation).Wrap(err)
	}

	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case sqlStateUniqueViolation:
			return ErrDuplicate.
				WithData("operation", operation).
				WithData("constraint", pgErr.ConstraintName).
				Wrap(err)
		case sqlStateForeignKeyViolation:
			return ErrInvalidReference.
				WithData("operation", operation).
				WithData("constraint", pgErr.ConstraintName).
				Wrap(err)
		}
	}
	return apperror.Internal(operation, err)
}

// ViolatedConstraint devuelve el nombre de la restricción de PostgreSQL que
// causó err, o "" si no la causó una restricción. Sirve para devolver un error
// propio del módulo:
//
//	if database.ViolatedConstraint(err) == "uq_routes_code" {
//		return ErrRouteCodeDuplicate
//	}
func ViolatedConstraint(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.ConstraintName
	}
	return ""
}
