package testutil

import (
	"slices"
	"strings"

	"moravia-control/internal/platform/security"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// PermissionsHeader es el encabezado con el que una prueba indica los permisos
// del usuario de la petición: "customers.view,customers.manage", o "*" para
// todos.
const PermissionsHeader = "X-Test-Permissions"

// Session reemplaza a security.Authenticate en las pruebas de rutas: deja en
// el contexto un usuario con los permisos de PermissionsHeader. Sin el
// encabezado, la petición queda sin sesión y las rutas que la piden responden
// 401.
//
//	routes := srv.Routes(testutil.Session())
func Session() gin.HandlerFunc {
	return func(c *gin.Context) {
		header, ok := c.Request.Header[PermissionsHeader]
		if !ok {
			c.Next()
			return
		}
		p := security.Principal{UserID: uuid.New(), SessionID: uuid.New(), Username: "prueba"}
		for _, code := range strings.Split(strings.Join(header, ","), ",") {
			switch code = strings.TrimSpace(code); code {
			case "":
			case "*":
				p.AllPermissions = true
			default:
				p.Permissions = append(p.Permissions, code)
			}
		}
		slices.Sort(p.Permissions)
		c.Request = c.Request.WithContext(security.WithPrincipal(c.Request.Context(), p))
		c.Next()
	}
}
