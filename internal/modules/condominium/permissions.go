package condominium

import (
	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/platform/security"
)

// Permissions son los permisos de condominium, para el catálogo.
var Permissions = []security.Permission{
	{Code: domain.PermissionCondominiumsView, Description: "Ver condominios, su estado y su historial, y verificar sus dominios"},
	{Code: domain.PermissionCondominiumsManage, Description: "Dar de alta condominios, cambiar su plan, suspenderlos o reactivarlos y renovar el acceso de su administrador"},
}
