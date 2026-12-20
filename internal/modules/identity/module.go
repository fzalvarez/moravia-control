// Package identity es el módulo del personal interno que usa moravia-control: los
// roles con sus permisos, los usuarios, el inicio de sesión y las sesiones.
//
// Sus rutas van en /api/v1: el login es público y el resto pide sesión y
// permiso. El primer administrador lo crea la aplicación al arrancar, con
// ADMIN_*; el comando cmd/admin crea otros o recupera el acceso.
package identity

import (
	"context"
	"time"

	"moravia-control/internal/modules/identity/adapters/api"
	"moravia-control/internal/modules/identity/adapters/persistence"
	"moravia-control/internal/modules/identity/application"
	"moravia-control/internal/modules/identity/ports"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/logging"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/pkg/apperror"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	// auditTable es la tabla del historial del módulo.
	auditTable = "identity_audit"
	// cleanupInterval es cada cuánto se borran las sesiones viejas.
	cleanupInterval = time.Hour
	component       = "identity"
)

// Module es la API pública de identity.
type Module struct {
	service *application.Service
	handler *api.Handler
}

// Dependencies es lo que identity recibe al construirse.
type Dependencies struct {
	DB           *gorm.DB
	Transactions ports.Transactor
	Tokens       *security.Tokens
	Auth         security.Config
	// Catalog son los permisos de todos los módulos (identity.Permissions,
	// contract.Permissions...): con ellos se arman los roles.
	Catalog []security.Permission
}

// New arma el módulo.
func New(d Dependencies) *Module {
	service := application.NewService(application.Dependencies{
		Roles:    persistence.NewRoleRepository(d.DB),
		Users:    persistence.NewUserRepository(d.DB),
		Sessions: persistence.NewSessionRepository(d.DB),
		Audit:    audit.NewLog(d.DB, auditTable),
		Tx:       d.Transactions,
		Tokens:   d.Tokens,
		Auth:     d.Auth,
		Catalog:  d.Catalog,
	})
	return &Module{service: service, handler: api.NewHandler(service, d.Auth)}
}

// AdministratorInput son los datos de un administrador creado fuera de la API:
// por cmd/admin o, el primero, al arrancar.
type AdministratorInput = application.AdministratorInput

// CreateAdministrator crea un usuario con el rol Administrador (y el rol, si
// aún no existe), con la contraseña que eligió quien lo crea. Lo usa el
// comando cmd/admin: para otro administrador o para recuperar el acceso.
func (m *Module) CreateAdministrator(ctx context.Context, in AdministratorInput) (string, error) {
	u, err := m.service.CreateAdministrator(ctx, in)
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// HasUsers dice si ya existe algún usuario.
func (m *Module) HasUsers(ctx context.Context) (bool, error) {
	return m.service.HasUsers(ctx)
}

// CreateInitialAdministrator crea el primer administrador, con contraseña
// temporal, si todavía no hay ningún usuario; devuelve si lo creó. Lo usa el
// arranque de app con ADMIN_*.
func (m *Module) CreateInitialAdministrator(ctx context.Context, in AdministratorInput) (bool, error) {
	return m.service.CreateInitialAdministrator(ctx, in)
}

// Principals arma el usuario autenticado de cada petición: es el
// security.PrincipalLoader que usa security.Authenticate.
func (m *Module) Principals() security.PrincipalLoader {
	return m.service
}

// Register monta las rutas de identity: el login en Public, y el perfil y la
// gestión de usuarios y roles en Authed.
func (m *Module) Register(r server.Routes) {
	m.handler.Register(r)
}

// CleanupSessions borra cada hora las sesiones que vencieron o se cerraron
// hace más de 30 días, hasta que ctx se cancele. app la ejecuta en segundo
// plano.
func (m *Module) CleanupSessions(ctx context.Context) {
	logger := logging.From(ctx).Named(component)
	ticker := time.NewTicker(cleanupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			deleted, err := m.service.DeleteOldSessions(ctx)
			if err != nil {
				logger.Error("failed to delete old sessions", apperror.LogField(err))
				continue
			}
			if deleted > 0 {
				logger.Info("old sessions deleted", zap.Int64("count", deleted))
			}
		}
	}
}
