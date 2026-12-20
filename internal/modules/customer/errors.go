package customer

import "moravia-control/internal/modules/customer/domain"

// Errores centinela del módulo: otros módulos los comparan con errors.Is. Se
// declaran en domain y aquí se re-exportan como API pública.
var (
	ErrCustomerNotFound    = domain.ErrCustomerNotFound
	ErrCustomerTaxIDExists = domain.ErrCustomerTaxIDExists
	ErrCustomerInactive    = domain.ErrCustomerInactive
)
