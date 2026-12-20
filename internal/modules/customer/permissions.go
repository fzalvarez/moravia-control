package customer

import (
	"moravia-control/internal/modules/customer/domain"
	"moravia-control/internal/platform/security"
)

// Permissions son los permisos de customer, para el catálogo.
var Permissions = []security.Permission{
	{Code: domain.PermissionCustomersView, Description: "Ver clientes y su historial"},
	{Code: domain.PermissionCustomersManage, Description: "Crear y editar clientes, y activarlos o desactivarlos"},
}
