// Package application contiene los casos de uso de identity, con sus reglas
// de negocio: el inicio de sesión y las sesiones (auth.go), los usuarios
// (users.go) y los roles (roles.go).
package application

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/modules/identity/ports"
	"moravia-control/internal/platform/security"
	"moravia-control/pkg/apperror"

	"golang.org/x/crypto/bcrypt"
)

// Entidades y acciones del historial (identity_audit). Los eventos de sesión
// se guardan en el historial del usuario, para verlos junto a sus cambios.
const (
	entityUser = "user"
	entityRole = "role"

	actionCreate         = "create"
	actionUpdate         = "update"
	actionStatusChange   = "status_change"
	actionRoleChange     = "role_change"
	actionPasswordReset  = "password_reset"
	actionPasswordChange = "password_change"
	actionLogin          = "login"
	actionLoginFailed    = "login_failed"
	actionLogout         = "logout"
	actionRefreshReused  = "refresh_reused"
)

// Dependencies es lo que necesita el servicio.
type Dependencies struct {
	Roles    ports.RoleRepository
	Users    ports.UserRepository
	Sessions ports.SessionRepository
	Audit    ports.AuditLog
	Tx       ports.Transactor
	Tokens   *security.Tokens
	Auth     security.Config
	// Catalog son los permisos de todos los módulos.
	Catalog []security.Permission
	// PasswordCost es el costo de bcrypt; 0 usa bcrypt.DefaultCost. Las
	// pruebas usan bcrypt.MinCost.
	PasswordCost int
}

// Service reúne los casos de uso de identity. Cada cambio se registra en el
// historial dentro de la misma transacción.
type Service struct {
	roles        ports.RoleRepository
	users        ports.UserRepository
	sessions     ports.SessionRepository
	audit        ports.AuditLog
	tx           ports.Transactor
	tokens       *security.Tokens
	auth         security.Config
	catalog      []security.Permission
	codes        []string // códigos del catálogo, ordenados
	passwordCost int
	dummyHash    func() []byte
}

func NewService(d Dependencies) *Service {
	cost := d.PasswordCost
	if cost == 0 {
		cost = bcrypt.DefaultCost
	}
	codes := make([]string, len(d.Catalog))
	for i, p := range d.Catalog {
		codes[i] = p.Code
	}
	slices.Sort(codes)
	return &Service{
		roles:        d.Roles,
		users:        d.Users,
		sessions:     d.Sessions,
		audit:        d.Audit,
		tx:           d.Tx,
		tokens:       d.Tokens,
		auth:         d.Auth.WithDefaults(),
		catalog:      d.Catalog,
		codes:        codes,
		passwordCost: cost,
		// Se calcula una vez, en el primer login de un usuario inexistente.
		dummyHash: sync.OnceValue(func() []byte {
			hash, _ := bcrypt.GenerateFromPassword([]byte("moravia-control"), cost)
			return hash
		}),
	}
}

// Permissions devuelve el catálogo de permisos de todos los módulos, para
// armar roles.
func (s *Service) Permissions() []security.Permission {
	return s.catalog
}

// effectivePermissions devuelve los permisos que da el rol: todo el catálogo
// si es el de sistema y ninguno si está inactivo.
func (s *Service) effectivePermissions(r domain.Role) []string {
	switch {
	case r.IsSystem:
		return slices.Clone(s.codes)
	case !r.IsActive:
		return []string{}
	}
	return r.Permissions
}

// rolePermissions valida que los permisos sean del catálogo y los devuelve sin
// repetir y ordenados. Un rol tiene al menos uno.
func (s *Service) rolePermissions(values []string) ([]string, error) {
	permissions := make([]string, 0, len(values))
	var invalid []apperror.InvalidField
	for i, v := range values {
		v = strings.TrimSpace(v)
		if _, found := slices.BinarySearch(s.codes, v); !found {
			invalid = append(invalid, apperror.InvalidField{Field: fmt.Sprintf("permissions[%d]", i), Rule: "permission"})
			continue
		}
		permissions = append(permissions, v)
	}
	if len(invalid) > 0 {
		return nil, apperror.Validation(invalid...)
	}
	if len(permissions) == 0 {
		return nil, apperror.Validation(apperror.InvalidField{Field: "permissions", Rule: "required"})
	}
	slices.Sort(permissions)
	return slices.Compact(permissions), nil
}

// hashPassword aplica la política de contraseñas y devuelve el hash bcrypt.
func (s *Service) hashPassword(field, password string) (string, error) {
	if err := CheckPassword(field, password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.passwordCost)
	if err != nil {
		return "", apperror.Internal("hash password", err)
	}
	return string(hash), nil
}

// Límites de la contraseña: bcrypt solo usa los primeros 72 bytes.
const (
	minPasswordLength = 8
	maxPasswordLength = 72
)

// CheckPassword exige de 8 a 72 bytes, con al menos una letra y un dígito.
func CheckPassword(field, password string) error {
	var letter, digit bool
	for _, r := range password {
		letter = letter || unicode.IsLetter(r)
		digit = digit || unicode.IsDigit(r)
	}
	if len(password) < minPasswordLength || len(password) > maxPasswordLength || !letter || !digit {
		return apperror.Validation(apperror.InvalidField{Field: field, Rule: "password"})
	}
	return nil
}

// usernamePattern es el formato del username: de 3 a 50 letras minúsculas,
// dígitos, puntos, guiones y guiones bajos.
var usernamePattern = regexp.MustCompile(`^[a-z0-9._-]{3,50}$`)

// normalizeUsername pasa el username a minúsculas y exige su formato.
func normalizeUsername(username string) (string, error) {
	username = strings.ToLower(strings.TrimSpace(username))
	if !usernamePattern.MatchString(username) {
		return "", apperror.Validation(apperror.InvalidField{Field: "username", Rule: "username"})
	}
	return username, nil
}

// requiredText quita los espacios de los extremos y exige que quede texto.
func requiredText(field, value string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", apperror.Validation(apperror.InvalidField{Field: field, Rule: "required"})
	}
	return value, nil
}
