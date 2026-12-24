package condominium

import "moravia-control/internal/modules/condominium/domain"

// Errores centinela del módulo, para errors.Is desde otros módulos.
var (
	ErrCondominiumNotFound   = domain.ErrCondominiumNotFound
	ErrCondominiumSlugExists = domain.ErrCondominiumSlugExists
	ErrMoraviaUnavailable    = domain.ErrMoraviaUnavailable
)
