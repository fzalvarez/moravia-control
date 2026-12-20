// Package apperror centraliza el manejo de errores de la aplicación.
//
// Dominio, casos de uso y repositorios devuelven *Error. La capa HTTP es la
// única que lo traduce a status y JSON, y el logger el único que lee la causa,
// la ubicación y la pila. Depende solo de la librería estándar y de zap, para
// poder loguearse sin adaptadores.
package apperror

import (
	"errors"
	"runtime"
	"strconv"
	"strings"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Kind clasifica el error sin atarlo a un transporte; la capa HTTP lo traduce a status.
type Kind uint8

const (
	KindInternal        Kind = iota // falla propia: bug, base de datos caída (500)
	KindInvalid                     // datos con formato incorrecto (400)
	KindUnauthenticated             // falta identidad o no es válida (401)
	KindForbidden                   // identidad válida sin permiso (403)
	KindNotFound                    // el recurso no existe (404)
	KindConflict                    // choca con el estado actual: duplicado, concurrencia (409)
	KindBusinessRule                // datos válidos, operación no permitida (422)
	KindUnavailable                 // falla una dependencia externa (503)
	KindTooLarge                    // el cuerpo de la petición supera el máximo permitido (413)
	KindRateLimited                 // demasiadas peticiones en poco tiempo (429)
)

var kindNames = [...]string{
	KindInternal:        "internal",
	KindInvalid:         "invalid",
	KindUnauthenticated: "unauthenticated",
	KindForbidden:       "forbidden",
	KindNotFound:        "not_found",
	KindConflict:        "conflict",
	KindBusinessRule:    "business_rule",
	KindUnavailable:     "unavailable",
	KindTooLarge:        "too_large",
	KindRateLimited:     "rate_limited",
}

func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return "unknown"
}

// isServerFault indica si el error es responsabilidad del sistema y merece pila completa.
func (k Kind) isServerFault() bool {
	return k == KindInternal || k == KindUnavailable
}

// Códigos genéricos. Los de negocio los declara cada módulo (ROUTE_NOT_FOUND, CASH_REGISTER_CLOSED...).
const (
	CodeInternal        = "INTERNAL_ERROR"
	CodeInvalidData     = "INVALID_DATA"
	CodeInvalidJSON     = "INVALID_JSON"
	CodeUnauthenticated = "UNAUTHENTICATED"
	CodeInvalidToken    = "INVALID_TOKEN"
	CodeForbidden       = "FORBIDDEN"
	CodeNotFound        = "RESOURCE_NOT_FOUND"
)

const stackDepth = 32

// Error es el único tipo de error de la aplicación.
//
// Es inmutable: Wrap y los métodos With* devuelven una copia. Por eso un
// *Error puede declararse como variable de paquete (error centinela),
// devolverse sin asignar memoria y compararse con errors.Is.
type Error struct {
	kind    Kind
	code    string // estable, en MAYÚSCULAS: el cliente decide qué mostrar según el código
	message string // para el usuario final
	details any    // viaja al cliente, p. ej. []InvalidField

	cause  error       // solo logs
	data   []zap.Field // solo logs: ids y valores para depurar
	origin uintptr     // última línea que creó o modificó el error
	stack  []uintptr   // solo fallas del servidor
}

// InvalidField detalla un campo que no pasó la validación.
type InvalidField struct {
	Field string `json:"field"`
	Rule  string `json:"rule"`
	Param string `json:"param,omitempty"`
}

// New crea un error de cualquier tipo.
func New(kind Kind, code, message string) *Error { return newError(kind, code, message) }

func Invalid(code, message string) *Error { return newError(KindInvalid, code, message) }
func Unauthenticated(code, message string) *Error {
	return newError(KindUnauthenticated, code, message)
}
func Forbidden(code, message string) *Error    { return newError(KindForbidden, code, message) }
func NotFound(code, message string) *Error     { return newError(KindNotFound, code, message) }
func Conflict(code, message string) *Error     { return newError(KindConflict, code, message) }
func BusinessRule(code, message string) *Error { return newError(KindBusinessRule, code, message) }
func Unavailable(code, message string) *Error  { return newError(KindUnavailable, code, message) }
func TooLarge(code, message string) *Error     { return newError(KindTooLarge, code, message) }
func RateLimited(code, message string) *Error  { return newError(KindRateLimited, code, message) }

// Internal envuelve una falla propia. message describe la operación que falló y
// solo llega a los logs; el cliente recibe un mensaje genérico.
func Internal(message string, cause error) *Error {
	e := newError(KindInternal, CodeInternal, message)
	e.cause = cause
	return e
}

// Validation crea un error de datos inválidos con el detalle por campo.
func Validation(fields ...InvalidField) *Error {
	e := newError(KindInvalid, CodeInvalidData, "Los datos enviados no son válidos")
	e.details = fields
	return e
}

func newError(kind Kind, code, message string) *Error {
	e := &Error{kind: kind, code: code, message: message}
	e.capture()
	return e
}

func (e *Error) clone() *Error {
	c := *e
	c.capture()
	return &c
}

// capture guarda dónde se creó o modificó el error, sin convertirlo a texto.
// Asume la cadena llamador → constructor o método público → newError/clone → capture.
func (e *Error) capture() {
	if e.kind.isServerFault() {
		stack := make([]uintptr, stackDepth)
		e.stack = stack[:runtime.Callers(4, stack)]
		if len(e.stack) > 0 {
			e.origin = e.stack[0]
		}
		return
	}
	var pc [1]uintptr
	if runtime.Callers(4, pc[:]) > 0 {
		e.origin = pc[0]
	}
}

// Wrap devuelve una copia con cause como error de origen (solo logs).
func (e *Error) Wrap(cause error) *Error {
	c := e.clone()
	c.cause = cause
	return c
}

// WithDetails devuelve una copia con información que sí viaja al cliente.
func (e *Error) WithDetails(details any) *Error {
	c := e.clone()
	c.details = details
	return c
}

// WithData devuelve una copia con un par clave/valor que solo va a los logs.
func (e *Error) WithData(key string, value any) *Error {
	c := e.clone()
	c.data = append(e.data[:len(e.data):len(e.data)], zap.Any(key, value))
	return c
}

func (e *Error) Kind() Kind      { return e.kind }
func (e *Error) Code() string    { return e.code }
func (e *Error) Message() string { return e.message }
func (e *Error) Details() any    { return e.details }

func (e *Error) Error() string {
	if e.cause == nil {
		return e.code + ": " + e.message
	}
	return e.code + ": " + e.message + ": " + e.cause.Error()
}

func (e *Error) Unwrap() error { return e.cause }

// Is compara por código: una copia hecha con Wrap o With* sigue siendo
// igual a su centinela.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.code != "" && t.code == e.code
}

// Location devuelve "archivo:línea" de la última línea que creó o modificó el error.
func (e *Error) Location() string {
	if e.origin == 0 {
		return ""
	}
	frame, _ := runtime.CallersFrames([]uintptr{e.origin}).Next()
	return frame.File + ":" + strconv.Itoa(frame.Line)
}

// Stack devuelve la pila de una falla del servidor, o "" para el resto.
func (e *Error) Stack() string {
	if len(e.stack) == 0 {
		return ""
	}
	var b strings.Builder
	frames := runtime.CallersFrames(e.stack)
	for {
		frame, more := frames.Next()
		b.WriteString(frame.Function)
		b.WriteString("\n\t")
		b.WriteString(frame.File)
		b.WriteByte(':')
		b.WriteString(strconv.Itoa(frame.Line))
		b.WriteByte('\n')
		if !more {
			return b.String()
		}
	}
}

// MarshalLogObject permite loguear el error con zap.Object("error", e). La
// ubicación y la pila se convierten a texto recién aquí.
func (e *Error) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("code", e.code)
	enc.AddString("kind", e.kind.String())
	enc.AddString("message", e.message)
	if location := e.Location(); location != "" {
		enc.AddString("location", location)
	}
	if e.cause != nil {
		enc.AddString("cause", e.cause.Error())
	}
	for _, field := range e.data {
		field.AddTo(enc)
	}
	if len(e.stack) > 0 {
		enc.AddString("stack", e.Stack())
	}
	return nil
}

// LogField devuelve el campo de log para cualquier error:
//
//	logger.Error("expire reservations", apperror.LogField(err))
func LogField(err error) zap.Field {
	if e, ok := As(err); ok {
		return zap.Object("error", e)
	}
	return zap.Error(err)
}

// As busca un *Error en la cadena de err.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// From garantiza un *Error: lo que no lo es se trata como falla interna.
func From(err error) *Error {
	if e, ok := As(err); ok {
		return e
	}
	return &Error{kind: KindInternal, code: CodeInternal, message: "unhandled error", cause: err}
}

// IsKind informa si la cadena de err contiene un *Error del tipo dado.
func IsKind(err error, kind Kind) bool {
	e, ok := As(err)
	return ok && e.kind == kind
}
