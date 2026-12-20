// Package ports declara lo que el módulo identity necesita del exterior: sus
// repositorios, el historial y las transacciones.
package ports

import (
	"context"
	"time"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// RoleRepository guarda los roles.
type RoleRepository interface {
	Create(ctx context.Context, r domain.Role) error
	Get(ctx context.Context, id uuid.UUID) (domain.Role, error)
	// GetForUpdate bloquea la fila hasta el fin de la transacción.
	GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Role, error)
	// GetSystem devuelve el rol de sistema, o ErrRoleNotFound si aún no existe.
	GetSystem(ctx context.Context) (domain.Role, error)
	Update(ctx context.Context, r domain.Role) error
	List(ctx context.Context, filter domain.RoleFilter, req pagination.Request) (pagination.Page[domain.Role], error)
}

// UserRepository guarda los usuarios.
type UserRepository interface {
	Create(ctx context.Context, u domain.User) error
	Get(ctx context.Context, id uuid.UUID) (domain.User, error)
	// GetForUpdate bloquea la fila hasta el fin de la transacción.
	GetForUpdate(ctx context.Context, id uuid.UUID) (domain.User, error)
	// GetByUsernameForUpdate busca por username (ya en minúsculas) y bloquea
	// la fila: los intentos de login de un usuario se atienden de a uno.
	GetByUsernameForUpdate(ctx context.Context, username string) (domain.User, error)
	Update(ctx context.Context, u domain.User) error
	List(ctx context.Context, filter domain.UserFilter, req pagination.Request) (pagination.Page[domain.User], error)
	CountActiveInRole(ctx context.Context, roleID uuid.UUID) (int, error)
	// Exists dice si hay al menos un usuario, activo o no.
	Exists(ctx context.Context) (bool, error)
	// Lock bloquea, hasta el fin de la transacción, los cambios de rol y de
	// estado de los usuarios y roles: así dos cambios simultáneos no dejan el
	// sistema sin administrador ni un rol inactivo con usuarios activos.
	Lock(ctx context.Context) error
}

// SessionRepository guarda las sesiones.
type SessionRepository interface {
	Create(ctx context.Context, s domain.Session) error
	// GetForUpdate bloquea la fila hasta el fin de la transacción.
	GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Session, error)
	Update(ctx context.Context, s domain.Session) error
	// Access lee la sesión con su usuario y el rol del usuario.
	Access(ctx context.Context, sessionID uuid.UUID) (domain.Access, error)
	// RevokeUserSessions cierra las sesiones abiertas del usuario, salvo
	// except (uuid.Nil: todas).
	RevokeUserSessions(ctx context.Context, userID, except uuid.UUID, at time.Time) error
	// DeleteClosed borra las sesiones que vencieron o se cerraron antes de
	// before. Devuelve cuántas borró.
	DeleteClosed(ctx context.Context, before time.Time) (int64, error)
}

// AuditLog es el historial del módulo (tabla identity_audit). Lo implementa
// audit.Log.
type AuditLog interface {
	Record(ctx context.Context, e audit.Entry) error
	History(ctx context.Context, entity, entityID string, req pagination.Request) (pagination.Page[audit.Record], error)
}

// Transactor ejecuta fn en una transacción: si fn falla, se revierte todo lo
// que hizo. Lo implementa database.Transactions.
type Transactor interface {
	InTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}
