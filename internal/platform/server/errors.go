package server

import (
	"context"
	"errors"
	"net/http"

	"moravia-control/internal/platform/logging"
	"moravia-control/pkg/apperror"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

const internalErrorMessage = "Ocurrió un error interno"

var errRouteNotFound = apperror.NotFound("ROUTE_NOT_FOUND", "La ruta no existe")

var statusByKind = map[apperror.Kind]int{
	apperror.KindInvalid:         http.StatusBadRequest,
	apperror.KindUnauthenticated: http.StatusUnauthorized,
	apperror.KindForbidden:       http.StatusForbidden,
	apperror.KindNotFound:        http.StatusNotFound,
	apperror.KindConflict:        http.StatusConflict,
	apperror.KindTooLarge:        http.StatusRequestEntityTooLarge,
	apperror.KindRateLimited:     http.StatusTooManyRequests,
	apperror.KindBusinessRule:    http.StatusUnprocessableEntity,
	apperror.KindInternal:        http.StatusInternalServerError,
	apperror.KindUnavailable:     http.StatusServiceUnavailable,
}

func statusFor(kind apperror.Kind) int {
	if status, ok := statusByKind[kind]; ok {
		return status
	}
	return http.StatusInternalServerError
}

// errorBody es el formato de error que recibe el cliente.
type errorBody struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Details   any    `json:"details,omitempty"`
	RequestID string `json:"request_id,omitempty"`
}

func respond(c *gin.Context, status int, code, message string, details any) {
	c.AbortWithStatusJSON(status, errorBody{
		Code:      code,
		Message:   message,
		Details:   details,
		RequestID: c.GetString(ctxKeyRequestID),
	})
}

// errorHandler responde y registra el último error de la petición. Es el
// único lugar que traduce apperror.Error a HTTP. En los 5xx el cliente recibe un
// mensaje genérico y el detalle queda en el log como error. Los 4xx son parte
// del uso normal (un token vencido, un dato inválido) y quedan como info.
func (s *Server) errorHandler() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		if len(c.Errors) == 0 {
			return
		}

		err := c.Errors.Last().Err
		logger := logging.From(c.Request.Context()).Named(component)
		if errors.Is(err, context.Canceled) {
			logger.Debug("request canceled by client", zap.String("route", c.FullPath()))
			return
		}

		e := apperror.From(err)
		status := statusFor(e.Kind())
		message, details := e.Message(), e.Details()
		if status >= http.StatusInternalServerError {
			logger.Error("server error", zap.Object("error", e))
			message, details = internalErrorMessage, nil
		} else {
			logger.Info("request error", zap.Object("error", e))
		}

		if c.Writer.Written() {
			return // el handler ya respondió; solo queda el registro
		}
		respond(c, status, e.Code(), message, details)
	}
}
