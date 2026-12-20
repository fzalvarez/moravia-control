package template

import (
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/server"

	"gorm.io/gorm"
)

// auditTable es la tabla del historial del módulo (<module>_audit), creada por
// su migración con la misma forma que las demás tablas de historial.
const auditTable = "example_audit"

// Module es la API pública del módulo. Lo construye app, que monta sus
// rutas y entrega a otros módulos los adaptadores que consumen por sus puertos.
type Module struct {
	// casos de uso (application) y manejadores HTTP (adapters/api)
}

// New arma el módulo con la plataforma y los puertos de otros módulos que
// necesita. Aquí se crean los repositorios y el historial y se inyectan en los
// casos de uso:
//
//	service := application.NewService(persistence.NewRepository(db), products, transactions, audit.NewLog(db, auditTable))
//	return &Module{service: service, handler: api.NewHandler(service)}
func New(db *gorm.DB, transactions *database.Transactions) *Module {
	_, _ = db, transactions
	return &Module{}
}

// Queries es lo que el módulo ofrece a otros módulos. Cada módulo que lo
// consume declara en sus ports solo los métodos que usa.
//
//	func (m *Module) Queries() *application.Service { return m.service }

// Register monta las rutas del módulo. Cada módulo usa de r los grupos que
// necesita: Public (sin sesión) o Authed (con sesión y permisos).
func (m *Module) Register(r server.Routes) {
	_ = r // m.handler.Register(r)
}
