// Package ports declara lo que condominium necesita del exterior: su
// repositorio, el historial, las transacciones, los clientes y Moravia.
package ports

import (
	"context"

	"moravia-control/internal/modules/condominium/domain"
	customerdomain "moravia-control/internal/modules/customer/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// Repository guarda los condominios.
type Repository interface {
	Create(ctx context.Context, c domain.Condominium) error
	Get(ctx context.Context, id uuid.UUID) (domain.Condominium, error)
	GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Condominium, error)
	// ExistsSlug informa si ya hay un condominio con ese slug.
	ExistsSlug(ctx context.Context, slug string) (bool, error)
	Update(ctx context.Context, c domain.Condominium) error
	// List devuelve todos, o los de un cliente si customerID no es nil.
	List(ctx context.Context, customerID *uuid.UUID) ([]domain.Condominium, error)
}

// AuditLog es el historial del módulo (tabla condominium_audit).
type AuditLog interface {
	Record(ctx context.Context, e audit.Entry) error
	History(ctx context.Context, entity, entityID string, req pagination.Request) (pagination.Page[audit.Record], error)
}

// Transactor ejecuta fn en una transacción.
type Transactor interface {
	InTransaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// Customers es lo que condominium usa del módulo customer.
type Customers interface {
	RequireActive(ctx context.Context, id uuid.UUID) (customerdomain.Customer, error)
	FindByIDs(ctx context.Context, ids []uuid.UUID) ([]customerdomain.Customer, error)
}

// CreateRequest son los datos del alta en Moravia.
type CreateRequest struct {
	Slug            string
	Name            string
	AdminUsername   string
	AdminFirstNames string
	AdminLastNames  string
	DatosPeruAPIKey string
	DeepSeekAPIKey  string
	Actor           domain.Actor
}

// CreateResult es lo que devuelve el alta en Moravia.
type CreateResult struct {
	Remote      domain.Remote
	Addresses   domain.Addresses
	AdminAccess domain.AdminAccess
}

// Moravia es la API interna de moravia-backend (specs 015 y 019).
type Moravia interface {
	List(ctx context.Context) ([]domain.Remote, error)
	Get(ctx context.Context, slug string) (domain.Remote, error)
	Create(ctx context.Context, req CreateRequest) (CreateResult, error)
	Suspend(ctx context.Context, slug, reason string, actor domain.Actor) (domain.Remote, error)
	Reactivate(ctx context.Context, slug, reason string, actor domain.Actor) (domain.Remote, error)
	History(ctx context.Context, slug string) ([]domain.StateChange, error)
	ResetAdminAccess(ctx context.Context, slug, username string, actor domain.Actor) (domain.AdminAccess, error)
}

// Verifier comprueba que las direcciones del condominio respondan con la app
// correcta.
type Verifier interface {
	Verify(ctx context.Context, slug string, addresses domain.Addresses) []domain.Check
}
