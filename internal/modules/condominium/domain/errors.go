package domain

import "moravia-control/pkg/apperror"

// Errores centinela de condominium; errors.go los re-exporta.
var (
	ErrCondominiumNotFound   = apperror.NotFound("CONDOMINIUM_NOT_FOUND", "El condominio no existe")
	ErrCondominiumSlugExists = apperror.Conflict("CONDOMINIUM_SLUG_ALREADY_EXISTS", "Ya existe un condominio con esa dirección")
	ErrCondominiumLinked     = apperror.Conflict("CONDOMINIUM_ALREADY_LINKED", "El condominio ya está vinculado a un cliente")
	ErrMoraviaUnavailable    = apperror.Unavailable("MORAVIA_UNAVAILABLE", "No se pudo contactar con Moravia; intente de nuevo")
	ErrMoraviaNotConfigured  = apperror.Unavailable("MORAVIA_NOT_CONFIGURED", "La conexión con Moravia no está configurada")
)
