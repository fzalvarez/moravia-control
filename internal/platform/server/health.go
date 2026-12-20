package server

import (
	"net/http"

	"moravia-control/internal/platform/logging"
	"moravia-control/pkg/apperror"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

type healthResponse struct {
	Status string            `json:"status"`
	Checks map[string]string `json:"checks,omitempty"`
}

// live confirma que el proceso responde; no revisa dependencias.
func (s *Server) live(c *gin.Context) {
	c.JSON(http.StatusOK, healthResponse{Status: "ok"})
}

// ready comprueba las dependencias registradas con AddHealthCheck. Responde
// 503 si alguna falla o si el servidor se está apagando, para que el
// balanceador deje de enviarle tráfico.
func (s *Server) ready(c *gin.Context) {
	if s.shuttingDown.Load() {
		c.JSON(http.StatusServiceUnavailable, healthResponse{Status: "shutting_down"})
		return
	}

	healthy := true
	results := make(map[string]string, len(s.checks))
	for _, hc := range s.checks {
		if err := hc.check(c.Request.Context()); err != nil {
			healthy = false
			results[hc.name] = apperror.From(err).Message()
			logging.From(c.Request.Context()).Named(component).Warn("health check failed",
				zap.String("check", hc.name), apperror.LogField(err))
			continue
		}
		results[hc.name] = "ok"
	}

	if !healthy {
		c.JSON(http.StatusServiceUnavailable, healthResponse{Status: "unavailable", Checks: results})
		return
	}
	c.JSON(http.StatusOK, healthResponse{Status: "ok", Checks: results})
}
