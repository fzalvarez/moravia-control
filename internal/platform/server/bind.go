package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync"

	"moravia-control/pkg/apperror"

	"github.com/gin-gonic/gin"
	"github.com/gin-gonic/gin/binding"
	"github.com/go-playground/validator/v10"
)

// BindJSON lee el cuerpo JSON en dst y lo valida con las etiquetas binding.
// Si falla, registra el error en c y devuelve false: el handler solo debe
// retornar.
//
//	var req CreateRouteRequest
//	if !server.BindJSON(c, &req) {
//		return
//	}
//
// Es estricta: rechaza los campos que dst no tiene y cualquier cosa después
// del objeto. Un campo mal escrito o enviado a la ruta equivocada responde 400
// en vez de perderse sin aviso.
func BindJSON(c *gin.Context, dst any) bool {
	if err := DecodeJSON(c.Request.Body, dst); err != nil {
		_ = c.Error(InputError(err))
		return false
	}
	return true
}

// errTrailingData indica que después del valor JSON venía algo más.
var errTrailingData = errors.New("trailing data after JSON value")

// DecodeJSON lee body en dst con las mismas reglas que BindJSON y lo valida.
// Devuelve el error sin convertir: el llamador lo pasa por InputError. La usan
// los handlers que leen el cuerpo más de una vez, p. ej. para elegir el tipo
// de dst según un campo.
func DecodeJSON(body io.Reader, dst any) error {
	if body == nil {
		return io.EOF
	}
	decoder := json.NewDecoder(body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	// Después del valor solo pueden quedar espacios.
	var maxErr *http.MaxBytesError
	switch _, err := decoder.Token(); {
	case errors.Is(err, io.EOF):
	case errors.As(err, &maxErr):
		return err
	default:
		return errTrailingData
	}
	return binding.Validator.ValidateStruct(dst)
}

// BindQuery lee el query string en dst (p. ej. pagination.Request)
// y lo valida. Se usa igual que BindJSON.
func BindQuery(c *gin.Context, dst any) bool {
	if err := c.ShouldBindQuery(dst); err != nil {
		_ = c.Error(InputError(err))
		return false
	}
	return true
}

// unknownFieldPrefix es el inicio del error de encoding/json ante un campo que
// el destino no tiene.
const unknownFieldPrefix = "json: unknown field "

// InputError convierte un error al leer o validar la petición en un error
// de la aplicación. Lo usan BindJSON y BindQuery, y los handlers que
// leen el cuerpo por su cuenta (p. ej. archivos multipart).
func InputError(err error) error {
	var maxErr *http.MaxBytesError
	var verrs validator.ValidationErrors
	var typeErr *json.UnmarshalTypeError
	var syntaxErr *json.SyntaxError

	switch {
	case errors.As(err, &maxErr):
		return apperror.TooLarge("BODY_TOO_LARGE",
			fmt.Sprintf("El cuerpo supera el máximo de %s", formatSize(maxErr.Limit)))
	case errors.As(err, &verrs):
		fields := make([]apperror.InvalidField, len(verrs))
		for i, field := range verrs {
			fields[i] = apperror.InvalidField{Field: fieldPath(field), Rule: field.Tag(), Param: field.Param()}
		}
		return apperror.Validation(fields...)
	case errors.As(err, &typeErr):
		return apperror.Validation(apperror.InvalidField{Field: typeErr.Field, Rule: "type", Param: typeErr.Type.String()})
	case errors.Is(err, io.EOF):
		return apperror.Invalid(apperror.CodeInvalidJSON, "El cuerpo de la petición está vacío")
	case errors.Is(err, errTrailingData):
		return apperror.Invalid(apperror.CodeInvalidJSON, "El cuerpo debe tener un solo valor JSON").Wrap(err)
	case errors.As(err, &syntaxErr), errors.Is(err, io.ErrUnexpectedEOF):
		return apperror.Invalid(apperror.CodeInvalidJSON, "El cuerpo no es un JSON válido").Wrap(err)
	case strings.HasPrefix(err.Error(), unknownFieldPrefix):
		// encoding/json no tiene un tipo para este error: solo el texto.
		field := strings.Trim(strings.TrimPrefix(err.Error(), unknownFieldPrefix), `"`)
		return apperror.Validation(apperror.InvalidField{Field: field, Rule: "unknown"})
	default:
		return apperror.Invalid(apperror.CodeInvalidData, "Los datos enviados no son válidos").Wrap(err)
	}
}

// fieldPath devuelve la ruta del campo con sus nombres JSON, sin el tipo
// raíz: "CreateRoute.stops[2].name" → "stops[2].name".
func fieldPath(field validator.FieldError) string {
	path := field.Namespace()
	if _, rest, ok := strings.Cut(path, "."); ok {
		return rest
	}
	return path
}

var jsonNamesOnce sync.Once

// useJSONFieldNames hace que el validador reporte el nombre del campo en el JSON
// o el query string ("departure_date") en vez del nombre Go ("DepartureDate").
// También registra las reglas de los datos opcionales que un PATCH quita con
// "": en un *string, omitempty no salta el texto vacío.
//
//	Phone *string `json:"phone" binding:"omitnil,e164_or_empty"`
func useJSONFieldNames() {
	jsonNamesOnce.Do(func() {
		v, ok := binding.Validator.Engine().(*validator.Validate)
		if !ok {
			return
		}
		v.RegisterAlias("e164_or_empty", "max=0|e164")
		v.RegisterAlias("email_or_empty", "max=0|email")
		v.RegisterTagNameFunc(func(field reflect.StructField) string {
			for _, tag := range []string{"json", "form"} {
				name, _, _ := strings.Cut(field.Tag.Get(tag), ",")
				if name == "-" {
					return ""
				}
				if name != "" {
					return name
				}
			}
			return field.Name
		})
	})
}

// formatSize muestra un tamaño en bytes en la unidad exacta más grande: 1 MB, 512 KB, 1500 B.
func formatSize(bytes int64) string {
	for _, unit := range []struct {
		name  string
		bytes int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
		if bytes >= unit.bytes && bytes%unit.bytes == 0 {
			return fmt.Sprintf("%d %s", bytes/unit.bytes, unit.name)
		}
	}
	return fmt.Sprintf("%d B", bytes)
}
