package server

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"moravia-control/pkg/apperror"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const component = "server"

// Config del servidor; la llena el paquete config. Los campos en cero toman
// los valores por defecto.
type Config struct {
	Port           int      // 8080
	CORSOrigins    []string // vacío: sin CORS, solo mismo origen
	TrustedProxies []string // IPs o rangos CIDR; vacío: no se confía en X-Forwarded-For
	MaxBodySize    int64    // bytes; 1 MB. Una ruta puede ampliarlo con BodyLimit
	RateLimitPerIP Limit    // límite general de /api/v1 por IP; cero lo desactiva

	ReadHeaderTimeout time.Duration // 5s
	ReadTimeout       time.Duration // 15s
	WriteTimeout      time.Duration // 30s
	IdleTimeout       time.Duration // 60s
	ShutdownTimeout   time.Duration // 15s
}

func (c Config) withDefaults() Config {
	values := []struct {
		field    *time.Duration
		fallback time.Duration
	}{
		{&c.ReadHeaderTimeout, 5 * time.Second},
		{&c.ReadTimeout, 15 * time.Second},
		{&c.WriteTimeout, 30 * time.Second},
		{&c.IdleTimeout, 60 * time.Second},
		{&c.ShutdownTimeout, 15 * time.Second},
	}
	for _, v := range values {
		if *v.field == 0 {
			*v.field = v.fallback
		}
	}
	if c.Port == 0 {
		c.Port = 8080
	}
	if c.MaxBodySize == 0 {
		c.MaxBodySize = 1 << 20
	}
	return c
}

// MarshalLogObject permite registrar la configuración con zap.Object o zap.Any.
func (c Config) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddInt("port", c.Port)
	enc.AddString("max_body_size", formatSize(c.MaxBodySize))
	enc.AddString("rate_limit_per_ip", c.RateLimitPerIP.String())

	if err := enc.AddArray("cors_origins", stringList(c.CORSOrigins)); err != nil {
		return err
	}
	return enc.AddArray("trusted_proxies", stringList(c.TrustedProxies))
}

type stringList []string

func (l stringList) MarshalLogArray(enc zapcore.ArrayEncoder) error {
	for _, s := range l {
		enc.AppendString(s)
	}
	return nil
}

type healthCheck struct {
	name  string
	check func(context.Context) error
}

// Server es el servidor HTTP de la aplicación.
type Server struct {
	cfg          Config
	root         *zap.Logger // sin nombre: base del logger de cada petición
	logger       *zap.Logger
	engine       *gin.Engine
	api          *gin.RouterGroup
	checks       []healthCheck
	shuttingDown atomic.Bool
}

// New arma el router con los middlewares comunes y los endpoints de salud.
func New(cfg Config, logger *zap.Logger) (*Server, error) {
	cfg = cfg.withDefaults()
	gin.SetMode(gin.ReleaseMode)
	useJSONFieldNames()

	engine := gin.New()
	engine.HandleMethodNotAllowed = true
	if err := engine.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		return nil, apperror.Invalid("INVALID_CONFIG", "invalid trusted proxies").Wrap(err)
	}

	s := &Server{cfg: cfg, root: logger, logger: logger.Named(component), engine: engine}

	engine.Use(s.requestID(), s.requestLogger(), s.errorHandler(), recovery())
	if len(cfg.CORSOrigins) > 0 {
		corsConfig := cors.Config{
			AllowOrigins:  cfg.CORSOrigins,
			AllowMethods:  []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
			AllowHeaders:  []string{"Origin", "Content-Type", "Accept", "Authorization", HeaderRequestID, "Idempotency-Key"},
			ExposeHeaders: []string{HeaderRequestID, "Content-Disposition", "Idempotent-Replayed", "Retry-After"},
			// Un front en otro origen (en desarrollo, otro puerto) envía y recibe la
			// cookie del refresh token: el navegador lo exige explícito.
			AllowCredentials: true,
			MaxAge:           12 * time.Hour,
		}
		if err := corsConfig.Validate(); err != nil {
			return nil, apperror.Invalid("INVALID_CONFIG", "invalid CORS origins").Wrap(err)
		}
		engine.Use(cors.New(corsConfig))
	}
	engine.Use(s.defaultBodyLimit())

	engine.NoRoute(func(c *gin.Context) { _ = c.Error(errRouteNotFound) })
	engine.NoMethod(func(c *gin.Context) {
		respond(c, http.StatusMethodNotAllowed, "METHOD_NOT_ALLOWED", "El método no está permitido en esta ruta", nil)
	})
	engine.GET("/health/live", s.live)
	engine.GET("/health/ready", s.ready)

	s.api = engine.Group("/api/v1")
	s.api.Use(RateLimitBy(cfg.RateLimitPerIP, ByIP)) // /health/* queda afuera

	return s, nil
}

// API devuelve el grupo /api/v1 donde cada módulo registra sus rutas.
func (s *Server) API() *gin.RouterGroup {
	return s.api
}

// ServeHTTP permite usar el servidor como http.Handler, p. ej. en tests con
// httptest, sin abrir un puerto.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.engine.ServeHTTP(w, r)
}

// AddHealthCheck suma una dependencia que /health/ready comprueba, p. ej.
// la base de datos. check debe respetar el tiempo límite del contexto.
func (s *Server) AddHealthCheck(name string, check func(context.Context) error) {
	s.checks = append(s.checks, healthCheck{name: name, check: check})
}

// Run escucha en el puerto configurado hasta que ctx se cancele; entonces
// deja de aceptar conexiones y espera a las peticiones en curso durante
// ShutdownTimeout. Devuelve error si no puede abrir el puerto o si el servidor falla.
func (s *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", ":"+strconv.Itoa(s.cfg.Port))
	if err != nil {
		return apperror.Internal("open port "+strconv.Itoa(s.cfg.Port), err)
	}
	return s.serve(ctx, listener)
}

func (s *Server) serve(ctx context.Context, listener net.Listener) error {
	// Los errores internos de net/http (handshakes, conexiones rotas) van a zap como advertencias.
	netHTTPLog, err := zap.NewStdLogAt(s.logger, zapcore.WarnLevel)
	if err != nil {
		return apperror.Internal("create net/http error log", err)
	}
	srv := &http.Server{
		Handler:           s.engine,
		ReadHeaderTimeout: s.cfg.ReadHeaderTimeout,
		ReadTimeout:       s.cfg.ReadTimeout,
		WriteTimeout:      s.cfg.WriteTimeout,
		IdleTimeout:       s.cfg.IdleTimeout,
		ErrorLog:          netHTTPLog,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(listener) }()

	s.logger.Info("server listening", zap.String("address", listener.Addr().String()))
	for _, route := range s.engine.Routes() {
		s.logger.Debug("route registered", zap.String("method", route.Method), zap.String("route", route.Path))
	}

	select {
	case err := <-serveErr:
		return apperror.Internal("serve HTTP", err)
	case <-ctx.Done():
	}

	s.shuttingDown.Store(true)
	s.logger.Info("shutting down server", zap.Duration("max_wait", s.cfg.ShutdownTimeout))
	shutdownCtx, cancel := context.WithTimeout(context.Background(), s.cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return apperror.Internal("shut down server", err)
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return apperror.Internal("serve HTTP", err)
	}
	s.logger.Info("server stopped")
	return nil
}
