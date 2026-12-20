package domain

import "moravia-control/pkg/apperror"

// Errores centinela del módulo. Se declaran aquí para que los casos de uso los
// usen sin importar el paquete raíz (que importa a application: sería un
// ciclo). errors.go los re-exporta como API pública. Los códigos son únicos en
// toda la aplicación y no cambian una vez publicados; llevan el nombre de la
// entidad (EXAMPLE_NOT_FOUND) cuando sin él serían ambiguos.
var (
	ErrExampleNotFound = apperror.NotFound("EXAMPLE_NOT_FOUND", "El ejemplo no existe")
)
