package template

import (
	"moravia-control/internal/modules/_template/domain"
	"moravia-control/internal/platform/security"
)

// Permissions son los permisos del módulo, para el catálogo con el que se
// arman los roles. app los reúne con los de los demás módulos
// (identity.Dependencies.Catalog). La descripción, en español, se muestra al
// armar un rol.
var Permissions = []security.Permission{
	{Code: domain.PermissionExamplesView, Description: "Ver los ejemplos y su historial"},
	{Code: domain.PermissionExamplesManage, Description: "Crear y editar ejemplos, y activarlos o desactivarlos"},
}
