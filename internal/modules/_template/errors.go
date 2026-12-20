package template

import "moravia-control/internal/modules/_template/domain"

// Errores centinela del módulo: otros módulos los comparan con errors.Is. Se
// declaran en domain y aquí se re-exportan como API pública.
var (
	ErrExampleNotFound = domain.ErrExampleNotFound
)
