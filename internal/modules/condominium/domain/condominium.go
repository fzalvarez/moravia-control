// Package domain contiene los datos de condominium: los condominios de
// Moravia, su vínculo con un cliente y lo que se sabe de ellos en Moravia.
package domain

import (
	"regexp"
	"time"

	"github.com/google/uuid"
)

// Plan del condominio (Free, Pro o Max). Todavía no limita nada (spec 019).
type Plan string

const (
	PlanFree Plan = "free"
	PlanPro  Plan = "pro"
	PlanMax  Plan = "max"
)

// Plans son los planes válidos.
var Plans = []Plan{PlanFree, PlanPro, PlanMax}

// SlugMaxLength: <slug>-portal debe caber en una etiqueta DNS (63).
const SlugMaxLength = 56

// SlugPattern es la forma de una dirección: minúsculas, números y guiones,
// sin guion al inicio ni al final. Moravia aplica además las reservadas.
var SlugPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)

// Condominium es el vínculo comercial de un condominio de Moravia con su
// cliente (D-141). Su base y su estado viven en moravia-backend.
type Condominium struct {
	ID            uuid.UUID
	CustomerID    uuid.UUID
	Slug          string
	Name          string
	Plan          Plan
	AdminUsername string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Estados en Moravia.
const (
	StatusActive    = "activo"
	StatusSuspended = "suspendido"
)

// Remote es lo que Moravia informa de un condominio.
type Remote struct {
	Slug              string
	Name              string
	Status            string // activo | suspendido
	Departments       *int   // nil si no se pudo leer su base
	DatabaseAvailable bool
	Suspension        *Suspension
	CreatedAt         time.Time
}

// Suspension es la suspensión vigente.
type Suspension struct {
	Reason    string
	ActorName string
	Since     time.Time
}

// StateChange es un cambio de estado en Moravia (suspender o reactivar).
type StateChange struct {
	Action    string
	Reason    string
	ActorName string
	At        time.Time
}

// Addresses son las direcciones del condominio (D-142).
type Addresses struct {
	Admin  string // <slug>.<dominio>
	Portal string // <slug>-portal.<dominio>
	API    string // <slug>-api.<dominio>
}

// AddressesFor arma las direcciones de un slug.
func AddressesFor(slug, domainBase string) Addresses {
	return Addresses{
		Admin:  slug + "." + domainBase,
		Portal: slug + "-portal." + domainBase,
		API:    slug + "-api." + domainBase,
	}
}

// AdminAccess es el código de activación del administrador del condominio.
// Se muestra una sola vez.
type AdminAccess struct {
	Username       string
	ActivationCode string
	ExpiresAt      time.Time
}

// Actor es quien actúa en moravia-control, para el historial de Moravia.
type Actor struct {
	ID   string
	Name string
}

// Check es el resultado de verificar una dirección.
type Check struct {
	Key     string // admin | portal | api
	Address string
	OK      bool
	Detail  string
}

// Setup son los datos que necesita quien configura los dominios.
type Setup struct {
	DomainBase    string
	ServerIP      string
	VercelCNAME   string
	AdminProject  string
	PortalProject string
}
