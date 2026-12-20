// Package ports declara lo que el módulo customer necesita del exterior: su
// repositorio, el historial y las transacciones.
package ports

import (
	"context"

	"moravia-control/internal/modules/customer/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// Repository guarda los clientes.
type Repository interface {
	Create(ctx context.Context, c domain.Customer) error
	Get(ctx context.Context, id uuid.UUID) (domain.Customer, error)
	// GetForUpdate bloquea la fila hasta el fin de la transacción.
	GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Customer, error)
	Update(ctx context.Context, c domain.Customer) error
	List(ctx context.Context, filter domain.Filter, req pagination.Request) (pagination.Page[domain.Customer], error)
	// FindByIDs devuelve los clientes pedidos que existan, en cualquier orden.
	FindByIDs(ctx context.Context, ids []uuid.UUID) ([]domain.Customer, error)
	// CountActive cuenta los clientes activos, sin contar los de except.
	CountActive(ctx context.Context, except []uuid.UUID) (int64, error)
}

// AuditLog es el historial del módulo (tabla customer_audit). Lo implementa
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
