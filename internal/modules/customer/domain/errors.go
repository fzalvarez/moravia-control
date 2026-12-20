package domain

import "moravia-control/pkg/apperror"

// Errores centinela de customer. Se declaran aquí para que los casos de uso
// los usen sin importar el paquete raíz del módulo; errors.go los re-exporta
// como API pública.
var (
	ErrCustomerNotFound    = apperror.NotFound("CUSTOMER_NOT_FOUND", "El cliente no existe")
	ErrCustomerTaxIDExists = apperror.Conflict("CUSTOMER_TAX_ID_ALREADY_EXISTS", "Ya existe un cliente con ese RUC")
	ErrCustomerInactive    = apperror.BusinessRule("CUSTOMER_INACTIVE", "El cliente está desactivado")
)
