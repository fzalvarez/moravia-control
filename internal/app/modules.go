package app

import (
	"context"
	"slices"

	"moravia-control/internal/modules/condominium"
	"moravia-control/internal/modules/condominium/adapters/moravia"
	condominiumdomain "moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/customer"
	"moravia-control/internal/modules/identity"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
)

// registerModules construye cada módulo, conecta los puertos entre módulos y
// monta sus rutas. Es el único lugar que conoce a todos los módulos. Un módulo
// se construye antes que los que consumen sus puertos, y todos se registran
// igual:
//
//	customers := customer.New(deps.DB, deps.Transactions)
//	customers.Register(r)
//
// Cada módulo usa de r los grupos que necesita: Public o Authed (exige un
// access token válido). Protege sus rutas con security.RequirePermission y
// declara sus permisos en su Permissions, que se reúnen aquí en el catálogo.
//
// Devuelve lo que app usa de los módulos ya armados.
func registerModules(srv *server.Server, deps Dependencies) modules {
	customers := customer.New(deps.DB, deps.Transactions)
	m := deps.Moravia
	condominiums := condominium.New(condominium.Dependencies{
		DB: deps.DB, Transactions: deps.Transactions, Customers: customers.Queries(),
		Config: condominium.Config{
			Moravia: moravia.Config{BaseURL: m.BackendURL, Host: m.BackendHost, Token: m.Token},
			Setup: condominiumdomain.Setup{
				DomainBase: m.DomainBase, ServerIP: m.ServerIP, VercelCNAME: m.VercelCNAME,
				AdminProject: m.AdminProject, PortalProject: m.PortalProject,
			},
		},
	})

	tokens := security.NewTokens(deps.Auth)
	identities := identity.New(identity.Dependencies{
		DB:           deps.DB,
		Transactions: deps.Transactions,
		Tokens:       tokens,
		Auth:         deps.Auth,
		Catalog:      slices.Concat(identity.Permissions, customer.Permissions, condominium.Permissions),
	})

	r := srv.Routes(security.Authenticate(tokens, identities.Principals()))
	identities.Register(r)
	customers.Register(r)
	condominiums.Register(r)

	return modules{identity: identities, tasks: []func(context.Context){identities.CleanupSessions}}
}

// modules es lo que app usa de los módulos al arrancar.
type modules struct {
	identity *identity.Module        // crea el administrador inicial
	tasks    []func(context.Context) // tareas en segundo plano, hasta el apagado
}
