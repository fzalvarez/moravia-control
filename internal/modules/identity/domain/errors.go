package domain

import "moravia-control/pkg/apperror"

// Errores centinela de identity. Se declaran aquí para que los casos de uso los
// usen sin importar el paquete raíz del módulo; errors.go los re-exporta como
// API pública.
var (
	ErrInvalidCredentials = apperror.Unauthenticated("INVALID_CREDENTIALS", "Usuario o contraseña incorrectos")
	ErrAccountLocked      = apperror.Forbidden("ACCOUNT_LOCKED",
		"La cuenta está bloqueada por varios intentos fallidos; intenta más tarde")
	ErrUserInactive       = apperror.Forbidden("USER_INACTIVE", "El usuario está desactivado")
	ErrSessionExpired     = apperror.Unauthenticated("SESSION_EXPIRED", "La sesión terminó; vuelve a iniciar sesión")
	ErrRefreshTokenReused = apperror.Unauthenticated("REFRESH_TOKEN_REUSED",
		"La sesión se cerró por seguridad; vuelve a iniciar sesión")
	ErrInvalidCurrentPassword = apperror.BusinessRule("INVALID_CURRENT_PASSWORD", "La contraseña actual no es correcta")

	ErrUserNotFound      = apperror.NotFound("USER_NOT_FOUND", "El usuario no existe")
	ErrUsernameExists    = apperror.Conflict("USERNAME_ALREADY_EXISTS", "Ya existe un usuario con ese nombre de usuario")
	ErrEmailExists       = apperror.Conflict("EMAIL_ALREADY_EXISTS", "Ya existe un usuario con ese correo")
	ErrLastAdministrator = apperror.BusinessRule("LAST_ADMINISTRATOR",
		"Es el último administrador activo: asigna otro antes de quitarle el rol o desactivarlo")
	ErrSelfDeactivation = apperror.BusinessRule("SELF_DEACTIVATION", "No puedes desactivar tu propio usuario")

	ErrRoleNotFound       = apperror.NotFound("ROLE_NOT_FOUND", "El rol no existe")
	ErrRoleNameExists     = apperror.Conflict("ROLE_NAME_ALREADY_EXISTS", "Ya existe un rol con ese nombre")
	ErrRoleInactive       = apperror.BusinessRule("ROLE_INACTIVE", "El rol está inactivo")
	ErrRoleInUse          = apperror.BusinessRule("ROLE_IN_USE", "El rol tiene usuarios activos: reasígnalos antes de desactivarlo")
	ErrSystemRoleReadOnly = apperror.BusinessRule("SYSTEM_ROLE_READ_ONLY", "El rol Administrador no se puede modificar")
)
