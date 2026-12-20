package security

import (
	"context"
	"strings"

	"moravia-control/internal/platform/logging"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// PrincipalLoader arma el usuario autenticado a partir de un access token
// válido: verifica que la sesión siga abierta y que el usuario esté activo, y
// carga sus permisos. Lo implementa el módulo identity.
type PrincipalLoader interface {
	LoadPrincipal(ctx context.Context, claims Claims) (Principal, error)
}

// Authenticate exige un access token válido (Authorization: Bearer <token>) y
// deja en el contexto el usuario autenticado.
func Authenticate(tokens *Tokens, loader PrincipalLoader) gin.HandlerFunc {
	return func(c *gin.Context) {
		token, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
		if !ok || token == "" {
			abort(c, ErrUnauthenticated)
			return
		}
		claims, err := tokens.Verify(token)
		if err != nil {
			abort(c, err)
			return
		}
		ctx := c.Request.Context()
		p, err := loader.LoadPrincipal(ctx, claims)
		if err != nil {
			abort(c, err)
			return
		}
		ctx = WithPrincipal(ctx, p)
		ctx = logging.ToContext(ctx, logging.From(ctx).With(zap.String("user_id", p.UserID.String())))
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}

// RequirePermission exige que el usuario tenga el permiso. Va después de
// Authenticate. Mientras el usuario deba cambiar su contraseña no tiene
// ningún permiso: solo puede usar las rutas de su perfil.
func RequirePermission(permission string) gin.HandlerFunc {
	return func(c *gin.Context) {
		p, ok := PrincipalFrom(c.Request.Context())
		switch {
		case !ok:
			abort(c, ErrUnauthenticated)
		case p.MustChangePassword:
			abort(c, ErrPasswordChangeRequired)
		case !p.Can(permission):
			abort(c, ErrPermissionDenied.WithDetails(map[string]string{"permission": permission}))
		default:
			c.Next()
		}
	}
}

func abort(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}
