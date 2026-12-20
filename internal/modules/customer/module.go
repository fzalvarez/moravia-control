// Package customer es el módulo de los clientes de la empresa: quien firma y
// paga. Cada cliente tiene como máximo una instancia viva por producto
// (módulo instance).
//
// Sus rutas van en /api/v1, con sesión y permiso.
package customer

import (
	"moravia-control/internal/modules/customer/adapters/api"
	"moravia-control/internal/modules/customer/adapters/persistence"
	"moravia-control/internal/modules/customer/application"
	"moravia-control/internal/modules/customer/ports"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/server"

	"gorm.io/gorm"
)

// auditTable es la tabla del historial del módulo.
const auditTable = "customer_audit"

// Module es la API pública de customer.
type Module struct {
	service *application.Service
	handler *api.Handler
}

// New arma el módulo.
func New(db *gorm.DB, transactions ports.Transactor) *Module {
	service := application.NewService(persistence.NewRepository(db), transactions, audit.NewLog(db, auditTable))
	return &Module{service: service, handler: api.NewHandler(service)}
}

// Queries es lo que customer ofrece a otros módulos: Get, RequireActive,
// FindByIDs y CountActive. Cada módulo declara en sus puertos solo lo que usa.
func (m *Module) Queries() *application.Service {
	return m.service
}

// Register monta las rutas de customer en Authed.
func (m *Module) Register(r server.Routes) {
	m.handler.Register(r)
}
