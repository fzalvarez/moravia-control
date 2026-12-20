package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"moravia-control/internal/platform/logging"
	"moravia-control/internal/platform/request"
	"moravia-control/pkg/apperror"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

// HeaderRequestID es el encabezado con el que se recibe y devuelve el id de la petición.
const HeaderRequestID = "X-Request-ID"

const (
	ctxKeyRequestID    = "server.request_id"
	ctxKeyOriginalBody = "server.original_body"
	maxRequestIDLen    = 64

	// largeBodyDeadline es el tiempo de lectura y escritura que tienen las rutas
	// con BodyLimit: un cuerpo grande en una conexión lenta no debe cortarse
	// por los tiempos generales del servidor.
	largeBodyDeadline = 2 * time.Minute
)

// requestID usa el X-Request-ID recibido si es válido o genera uno, lo
// devuelve en la respuesta y guarda en el contexto el logger de la petición y
// sus datos (request.Info).
func (s *Server) requestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		id := c.GetHeader(HeaderRequestID)
		if !validRequestID(id) {
			id = uuid.NewString()
		}
		c.Header(HeaderRequestID, id)
		c.Set(ctxKeyRequestID, id)

		logger := s.root.With(zap.String("request_id", id))
		ctx := logging.ToContext(c.Request.Context(), logger)
		ctx = request.WithInfo(ctx, request.Info{ID: id, IP: c.ClientIP(), UserAgent: c.Request.UserAgent()})
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// validRequestID acepta hasta 64 caracteres entre A-Z a-z 0-9 - _ . para que un
// cliente no pueda inyectar texto arbitrario en los logs.
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLen {
		return false
	}
	for _, r := range id {
		valid := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'
		if !valid {
			return false
		}
	}
	return true
}

// requestLogger escribe una línea por petición, sin cuerpos. Omite los
// endpoints de salud para no llenar el log con los chequeos del orquestador.
func (s *Server) requestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		route := c.FullPath()
		if strings.HasPrefix(route, "/health/") {
			return
		}
		if route == "" {
			route = c.Request.URL.Path // ruta inexistente: no hay plantilla
		}
		logging.From(c.Request.Context()).Named(component).Info("request",
			zap.String("method", c.Request.Method),
			zap.String("route", route),
			zap.Int("status", c.Writer.Status()),
			zap.Duration("duration", time.Since(start)),
			zap.Int("bytes", max(c.Writer.Size(), 0)),
			zap.String("ip", c.ClientIP()),
		)
	}
}

// recovery convierte un pánico en un error interno con su pila, para que
// errorHandler lo responda y registre como cualquier otro.
func recovery() gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			value := recover()
			if value == nil {
				return
			}
			if value == http.ErrAbortHandler { // convención de net/http para cortar la respuesta: se respeta
				panic(value)
			}
			_ = c.Error(apperror.Internal("unhandled panic", fmt.Errorf("%v", value)))
			c.Abort()
		}()
		c.Next()
	}
}

// defaultBodyLimit aplica MaxBodySize a toda petición con cuerpo. Guarda el
// cuerpo original para que BodyLimit pueda reemplazar el límite en una ruta.
func (s *Server) defaultBodyLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.Body != nil && c.Request.Body != http.NoBody {
			c.Set(ctxKeyOriginalBody, c.Request.Body)
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.cfg.MaxBodySize)
		}
		c.Next()
	}
}

// BodyLimit reemplaza el límite de cuerpo global en una ruta y amplía sus
// tiempos de lectura y escritura. Solo para las rutas que lo necesitan:
//
//	r.POST("/users/import", server.BodyLimit(10<<20), h.Import)
func BodyLimit(maxBytes int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		// Se envuelve el cuerpo original: envolver el ya limitado dejaría vigente el límite menor.
		if original, ok := c.Get(ctxKeyOriginalBody); ok {
			c.Request.Body = http.MaxBytesReader(c.Writer, original.(io.ReadCloser), maxBytes)
		}
		rc := http.NewResponseController(c.Writer)
		deadline := time.Now().Add(largeBodyDeadline)
		_ = rc.SetReadDeadline(deadline) // no todos los writers lo soportan (p. ej. en pruebas)
		_ = rc.SetWriteDeadline(deadline)
		c.Next()
	}
}
