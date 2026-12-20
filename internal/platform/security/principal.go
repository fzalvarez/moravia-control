package security

import (
	"context"
	"slices"

	"moravia-control/pkg/apperror"

	"github.com/google/uuid"
)

// Errores de la autenticación y los permisos.
var (
	ErrUnauthenticated        = apperror.Unauthenticated(apperror.CodeUnauthenticated, "Inicia sesión para continuar")
	ErrInvalidToken           = apperror.Unauthenticated(apperror.CodeInvalidToken, "La sesión no es válida; vuelve a iniciar sesión")
	ErrTokenExpired           = apperror.Unauthenticated("TOKEN_EXPIRED", "La sesión venció; renueva el token")
	ErrPermissionDenied       = apperror.Forbidden("PERMISSION_DENIED", "No tienes permiso para esta acción")
	ErrPasswordChangeRequired = apperror.Forbidden("PASSWORD_CHANGE_REQUIRED", "Debes cambiar tu contraseña antes de continuar")
)

type principalKey struct{}

// Permission es un permiso del catálogo. Cada módulo declara los suyos.
type Permission struct {
	Code        string // users.manage: recurso.acción
	Description string // en español: se muestra al armar roles
}

// Principal es el usuario autenticado de la petición: una persona del
// personal interno.
type Principal struct {
	UserID             uuid.UUID
	SessionID          uuid.UUID
	RoleID             uuid.UUID
	Username           string
	Permissions        []string // ordenados; vacío si AllPermissions
	AllPermissions     bool     // rol de sistema (Administrador)
	MustChangePassword bool
}

// Can informa si el usuario tiene el permiso.
func (p Principal) Can(permission string) bool {
	if p.AllPermissions {
		return true
	}
	_, found := slices.BinarySearch(p.Permissions, permission)
	return found
}

// WithPrincipal devuelve un contexto con el usuario autenticado.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// PrincipalFrom devuelve el usuario autenticado; ok es false si la petición no
// pasó por Authenticate.
func PrincipalFrom(ctx context.Context) (p Principal, ok bool) {
	p, ok = ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// RequirePrincipal devuelve el usuario autenticado o ErrUnauthenticated. Lo usan
// los casos de uso que solo corren detrás de Authenticate.
func RequirePrincipal(ctx context.Context) (Principal, error) {
	p, ok := PrincipalFrom(ctx)
	if !ok {
		return Principal{}, ErrUnauthenticated
	}
	return p, nil
}
