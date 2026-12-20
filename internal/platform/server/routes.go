package server

import (
	"moravia-control/pkg/apperror"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Routes son los grupos donde cada módulo monta sus rutas. Cada módulo usa
// solo los que necesita:
//
//	func (m *Module) Register(r server.Routes) {
//		m.handler.Register(r)
//	}
type Routes struct {
	Public *gin.RouterGroup // /api/v1 sin sesión: login y renovación de la sesión
	Authed *gin.RouterGroup // /api/v1 con sesión
}

// Routes arma los grupos de rutas. authenticate es el middleware que exige
// sesión en Authed: security.Authenticate, o testutil.Session en las pruebas.
func (s *Server) Routes(authenticate gin.HandlerFunc) Routes {
	return Routes{Public: s.api, Authed: s.api.Group("", authenticate)}
}

// PathUUID lee un UUID de la ruta. Si no lo es, registra el error y devuelve
// false: el handler solo debe retornar.
//
//	id, ok := server.PathUUID(c, "company_id")
//	if !ok {
//		return
//	}
func PathUUID(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		_ = c.Error(apperror.Validation(apperror.InvalidField{Field: name, Rule: "uuid"}))
		return uuid.Nil, false
	}
	return id, true
}

// List es la respuesta de las listas acotadas, que no se paginan (permisos,
// productos): {"items": [...]}. Las listas que crecen responden una
// pagination.Page.
type List[T any] struct {
	Items []T `json:"items"`
}

// ToList transforma los elementos con fn (dominio → DTO). Una lista vacía sale
// como [] y no como null.
func ToList[T, U any](items []T, fn func(T) U) List[U] {
	out := make([]U, len(items))
	for i, item := range items {
		out[i] = fn(item)
	}
	return List[U]{Items: out}
}
