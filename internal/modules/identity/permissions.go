package identity

import (
	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/security"
)

// Permissions son los permisos de identity, para el catálogo.
var Permissions = []security.Permission{
	{Code: domain.PermissionUsersView, Description: "Ver usuarios y su historial"},
	{Code: domain.PermissionUsersManage, Description: "Editar usuarios, activarlos o desactivarlos y resetear su contraseña; crearlos y asignarles rol pide además ver roles"},
	{Code: domain.PermissionRolesView, Description: "Ver roles, su historial y el catálogo de permisos"},
	{Code: domain.PermissionRolesManage, Description: "Crear y editar roles, y activarlos o desactivarlos"},
}
