package identity

import "moravia-control/internal/modules/identity/domain"

// Errores centinela del módulo: otros módulos los comparan con errors.Is. Se
// declaran en domain y aquí se re-exportan como API pública.
var (
	ErrInvalidCredentials     = domain.ErrInvalidCredentials
	ErrAccountLocked          = domain.ErrAccountLocked
	ErrUserInactive           = domain.ErrUserInactive
	ErrSessionExpired         = domain.ErrSessionExpired
	ErrRefreshTokenReused     = domain.ErrRefreshTokenReused
	ErrInvalidCurrentPassword = domain.ErrInvalidCurrentPassword
	ErrUserNotFound           = domain.ErrUserNotFound
	ErrUsernameExists         = domain.ErrUsernameExists
	ErrEmailExists            = domain.ErrEmailExists
	ErrLastAdministrator      = domain.ErrLastAdministrator
	ErrSelfDeactivation       = domain.ErrSelfDeactivation
	ErrRoleNotFound           = domain.ErrRoleNotFound
	ErrRoleNameExists         = domain.ErrRoleNameExists
	ErrRoleInactive           = domain.ErrRoleInactive
	ErrRoleInUse              = domain.ErrRoleInUse
	ErrSystemRoleReadOnly     = domain.ErrSystemRoleReadOnly
)
