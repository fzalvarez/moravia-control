// Package condominium es el módulo de los condominios de Moravia (spec 019):
// el alta automática en moravia-backend, su vínculo con un cliente y su plan
// (D-141), la suspensión (D-117), el acceso de su administrador y la
// verificación de sus dominios (D-142).
//
// Sus rutas van en /api/v1, con sesión y permiso.
package condominium

import (
	"moravia-control/internal/modules/condominium/adapters/api"
	"moravia-control/internal/modules/condominium/adapters/moravia"
	"moravia-control/internal/modules/condominium/adapters/persistence"
	"moravia-control/internal/modules/condominium/application"
	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/condominium/ports"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/server"

	"gorm.io/gorm"
)

const auditTable = "condominium_audit"

// Config es la conexión con Moravia y los datos para configurar dominios.
type Config struct {
	Moravia moravia.Config // sin BaseURL: las operaciones con Moravia responden 503
	Setup   domain.Setup
}

// Dependencies es lo que el módulo necesita para armarse.
type Dependencies struct {
	DB           *gorm.DB
	Transactions ports.Transactor
	Customers    ports.Customers
	Config       Config
}

// Module es la API pública de condominium.
type Module struct {
	handler *api.Handler
}

// New arma el módulo.
func New(deps Dependencies) *Module {
	var client ports.Moravia
	if deps.Config.Moravia.BaseURL != "" {
		client = moravia.NewClient(deps.Config.Moravia)
	}
	setup := deps.Config.Setup
	service := application.NewService(
		persistence.NewRepository(deps.DB), deps.Transactions, audit.NewLog(deps.DB, auditTable), deps.Customers,
		client, moravia.NewVerifier(setup.AdminProject, setup.PortalProject), setup,
	)
	return &Module{handler: api.NewHandler(service)}
}

// Register monta las rutas de condominium en Authed.
func (m *Module) Register(r server.Routes) {
	m.handler.Register(r)
}
