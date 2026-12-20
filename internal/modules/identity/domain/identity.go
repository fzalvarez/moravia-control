// Package domain contiene los datos de identity: roles, usuarios del personal
// interno y sus sesiones.
package domain

import (
	"time"

	"github.com/google/uuid"
)

// SystemRoleName es el nombre del rol de sistema.
const SystemRoleName = "Administrador"

// Role agrupa permisos. Cada usuario tiene uno.
type Role struct {
	ID          uuid.UUID
	Name        string
	Description string
	Permissions []string // códigos del catálogo, ordenados; vacío en el rol de sistema
	IsSystem    bool     // Administrador: tiene todos los permisos; no se edita ni se desactiva
	IsActive    bool
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// User es una persona del personal interno que usa moravia-control.
type User struct {
	ID                 uuid.UUID
	RoleID             uuid.UUID
	FirstName          string
	LastName           string
	Username           string // en minúsculas; único
	Email              string // opcional; único
	Phone              string // opcional; formato internacional
	PasswordHash       string // bcrypt
	MustChangePassword bool   // contraseña temporal: debe cambiarla antes de operar
	FailedLogins       int
	LockedUntil        *time.Time
	LastLoginAt        *time.Time
	IsActive           bool
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// Session es un inicio de sesión. Guarda el hash del refresh token, nunca el
// token.
type Session struct {
	ID                       uuid.UUID
	UserID                   uuid.UUID
	RefreshTokenHash         string
	PreviousRefreshTokenHash string // el de la rotación anterior: detecta reuso
	IP                       string
	UserAgent                string
	CreatedAt                time.Time
	LastUsedAt               time.Time
	ExpiresAt                time.Time
	RevokedAt                *time.Time
}

// Access es lo que autoriza cada petición autenticada: la sesión, el estado de
// su usuario y el rol con sus permisos. Se lee en una sola consulta.
type Access struct {
	SessionID          uuid.UUID
	UserID             uuid.UUID
	ExpiresAt          time.Time
	RevokedAt          *time.Time
	Username           string
	UserIsActive       bool
	MustChangePassword bool
	RoleID             uuid.UUID
	RoleIsSystem       bool
	RoleIsActive       bool
	Permissions        []string
}

// RoleFilter son los filtros del listado de roles.
type RoleFilter struct {
	IsActive *bool
}

// UserFilter son los filtros del listado de usuarios.
type UserFilter struct {
	RoleID   uuid.UUID // uuid.Nil: cualquiera
	IsActive *bool
	Query    string // parte del username, nombre o apellido
}
