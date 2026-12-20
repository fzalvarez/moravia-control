// Package domain contiene los datos de customer: los clientes de la empresa.
package domain

import (
	"time"

	"github.com/google/uuid"
)

// CountryPeru es el único país de los clientes en v1: su tax_id es un RUC.
const CountryPeru = "PE"

// Customer es quien firma y paga. Tiene como máximo una instancia viva por
// producto. No se borra: se desactiva.
type Customer struct {
	ID           uuid.UUID
	CountryCode  string
	TaxID        string // RUC: único por país
	LegalName    string // razón social
	TradeName    string
	ContactName  string // contacto comercial
	ContactEmail string
	ContactPhone string // formato internacional: +51987654321
	Notes        string
	IsActive     bool // inactivo: no se le crean instancias ni contratos nuevos
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// Filter son los filtros del listado de clientes.
type Filter struct {
	IsActive *bool
	Query    string // parte del RUC, la razón social o el nombre comercial
}
