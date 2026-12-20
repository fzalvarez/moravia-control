// Package persistence guarda los roles, los usuarios y las sesiones en las
// tablas role, app_user y user_session.
package persistence

import (
	"context"
	"errors"
	"strings"
	"time"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/modules/identity/ports"
	"moravia-control/internal/platform/database"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	_ ports.RoleRepository    = (*RoleRepository)(nil)
	_ ports.UserRepository    = (*UserRepository)(nil)
	_ ports.SessionRepository = (*SessionRepository)(nil)
)

// roleSort son los campos por los que se puede ordenar el listado de roles.
var roleSort = database.Sortable{
	Columns: map[string]string{
		"name":       "name",
		"is_active":  "is_active",
		"created_at": "created_at",
	},
	Default: "id",
}

// userSort son los campos por los que se puede ordenar el listado de usuarios.
var userSort = database.Sortable{
	Columns: map[string]string{
		"username":      "username",
		"first_name":    "first_name",
		"last_name":     "last_name",
		"is_active":     "is_active",
		"last_login_at": "last_login_at",
		"created_at":    "created_at",
	},
	Default: "id",
}

// likeEscaper escapa los comodines de LIKE en el texto que busca el usuario.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// RoleRepository guarda los roles.
type RoleRepository struct {
	db *gorm.DB
}

func NewRoleRepository(db *gorm.DB) *RoleRepository {
	return &RoleRepository{db: db}
}

func (r *RoleRepository) Create(ctx context.Context, role domain.Role) error {
	m := toRoleModel(role)
	if err := database.Conn(ctx, r.db).Create(&m).Error; err != nil {
		return translateRoleError(err, "create role")
	}
	return nil
}

func (r *RoleRepository) Get(ctx context.Context, id uuid.UUID) (domain.Role, error) {
	return r.find(ctx, false, "id = ?", id)
}

func (r *RoleRepository) GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Role, error) {
	return r.find(ctx, true, "id = ?", id)
}

func (r *RoleRepository) GetSystem(ctx context.Context) (domain.Role, error) {
	return r.find(ctx, false, "is_system")
}

// Update guarda los campos que pueden cambiar: no toca id, is_system ni
// created_at.
func (r *RoleRepository) Update(ctx context.Context, role domain.Role) error {
	m := toRoleModel(role)
	result := database.Conn(ctx, r.db).
		Select("*").Omit("id", "is_system", "created_at").
		Updates(&m)
	if result.Error != nil {
		return translateRoleError(result.Error, "update role")
	}
	if result.RowsAffected == 0 {
		return domain.ErrRoleNotFound.WithData("role_id", role.ID)
	}
	return nil
}

func (r *RoleRepository) List(ctx context.Context, filter domain.RoleFilter, req pagination.Request) (pagination.Page[domain.Role], error) {
	query := database.Conn(ctx, r.db).Model(&roleModel{})
	if filter.IsActive != nil {
		query = query.Where("is_active = ?", *filter.IsActive)
	}
	page, err := database.FindPage[roleModel](query, req, roleSort)
	if err != nil {
		return pagination.Page[domain.Role]{}, err
	}
	return pagination.Map(page, roleModel.toDomain), nil
}

func (r *RoleRepository) find(ctx context.Context, lock bool, condition string, args ...any) (domain.Role, error) {
	query := database.Conn(ctx, r.db).Where(condition, args...)
	if lock {
		query = query.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate})
	}
	var m roleModel
	err := query.Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Role{}, domain.ErrRoleNotFound.WithData("condition", condition).WithData("args", args)
	}
	if err != nil {
		return domain.Role{}, database.TranslateError(err, "find role")
	}
	return m.toDomain(), nil
}

// translateRoleError convierte el nombre repetido en un error del módulo. El
// índice del rol de sistema choca solo si dos altas del primer administrador
// llegan juntas: también es un rol que ya existe.
func translateRoleError(err error, operation string) error {
	switch database.ViolatedConstraint(err) {
	case "uq_role_name", "uq_role_system":
		return domain.ErrRoleNameExists.Wrap(err)
	}
	return database.TranslateError(err, operation)
}

// UserRepository guarda los usuarios.
type UserRepository struct {
	db *gorm.DB
}

func NewUserRepository(db *gorm.DB) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) Create(ctx context.Context, u domain.User) error {
	m := toUserModel(u)
	if err := database.Conn(ctx, r.db).Create(&m).Error; err != nil {
		return translateUserError(err, "create user")
	}
	return nil
}

func (r *UserRepository) Get(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return r.find(ctx, false, "id = ?", id)
}

func (r *UserRepository) GetForUpdate(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return r.find(ctx, true, "id = ?", id)
}

func (r *UserRepository) GetByUsernameForUpdate(ctx context.Context, username string) (domain.User, error) {
	return r.find(ctx, true, "username = ?", username)
}

// Update guarda los campos que pueden cambiar: no toca id ni created_at.
func (r *UserRepository) Update(ctx context.Context, u domain.User) error {
	m := toUserModel(u)
	result := database.Conn(ctx, r.db).
		Select("*").Omit("id", "created_at").
		Updates(&m)
	if result.Error != nil {
		return translateUserError(result.Error, "update user")
	}
	if result.RowsAffected == 0 {
		return domain.ErrUserNotFound.WithData("user_id", u.ID)
	}
	return nil
}

func (r *UserRepository) List(ctx context.Context, filter domain.UserFilter, req pagination.Request) (pagination.Page[domain.User], error) {
	query := database.Conn(ctx, r.db).Model(&userModel{})
	if filter.RoleID != uuid.Nil {
		query = query.Where("role_id = ?", filter.RoleID)
	}
	if filter.IsActive != nil {
		query = query.Where("is_active = ?", *filter.IsActive)
	}
	if filter.Query != "" {
		pattern := "%" + likeEscaper.Replace(filter.Query) + "%"
		query = query.Where("(username ILIKE ? OR first_name ILIKE ? OR last_name ILIKE ?)", pattern, pattern, pattern)
	}
	page, err := database.FindPage[userModel](query, req, userSort)
	if err != nil {
		return pagination.Page[domain.User]{}, err
	}
	return pagination.Map(page, userModel.toDomain), nil
}

func (r *UserRepository) CountActiveInRole(ctx context.Context, roleID uuid.UUID) (int, error) {
	var count int64
	err := database.Conn(ctx, r.db).
		Model(&userModel{}).
		Where("role_id = ? AND is_active", roleID).
		Count(&count).Error
	if err != nil {
		return 0, database.TranslateError(err, "count active users in role")
	}
	return int(count), nil
}

func (r *UserRepository) Exists(ctx context.Context) (bool, error) {
	var exists bool
	if err := database.Conn(ctx, r.db).Raw(`SELECT EXISTS (SELECT 1 FROM app_user)`).Scan(&exists).Error; err != nil {
		return false, database.TranslateError(err, "check if there are users")
	}
	return exists, nil
}

// Lock toma un bloqueo de PostgreSQL que se libera al terminar la transacción.
func (r *UserRepository) Lock(ctx context.Context) error {
	err := database.Conn(ctx, r.db).
		Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "identity").Error
	if err != nil {
		return database.TranslateError(err, "lock identity")
	}
	return nil
}

func (r *UserRepository) find(ctx context.Context, lock bool, condition string, value any) (domain.User, error) {
	query := database.Conn(ctx, r.db).Where(condition, value)
	if lock {
		query = query.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate})
	}
	var m userModel
	err := query.Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.User{}, domain.ErrUserNotFound.WithData("condition", condition).WithData("value", value)
	}
	if err != nil {
		return domain.User{}, database.TranslateError(err, "find user")
	}
	return m.toDomain(), nil
}

// translateUserError convierte el username o el correo repetidos y el rol
// inexistente en errores del módulo.
func translateUserError(err error, operation string) error {
	switch database.ViolatedConstraint(err) {
	case "uq_app_user_username":
		return domain.ErrUsernameExists.Wrap(err)
	case "uq_app_user_email":
		return domain.ErrEmailExists.Wrap(err)
	case "fk_app_user_role":
		return domain.ErrRoleNotFound.Wrap(err)
	}
	return database.TranslateError(err, operation)
}

// SessionRepository guarda las sesiones.
type SessionRepository struct {
	db *gorm.DB
}

func NewSessionRepository(db *gorm.DB) *SessionRepository {
	return &SessionRepository{db: db}
}

func (r *SessionRepository) Create(ctx context.Context, s domain.Session) error {
	m := toSessionModel(s)
	if err := database.Conn(ctx, r.db).Create(&m).Error; err != nil {
		return database.TranslateError(err, "create session")
	}
	return nil
}

// GetForUpdate bloquea la sesión. Una sesión que no existe falla como
// terminada: para el cliente, debe volver a iniciar sesión.
func (r *SessionRepository) GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Session, error) {
	var m sessionModel
	err := database.Conn(ctx, r.db).
		Where("id = ?", id).
		Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate}).
		Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Session{}, domain.ErrSessionExpired.WithData("session_id", id).WithData("reason", "not found")
	}
	if err != nil {
		return domain.Session{}, database.TranslateError(err, "find session")
	}
	return m.toDomain(), nil
}

// Update guarda los campos que pueden cambiar: no toca id, user_id ni
// created_at.
func (r *SessionRepository) Update(ctx context.Context, s domain.Session) error {
	m := toSessionModel(s)
	result := database.Conn(ctx, r.db).
		Select("*").Omit("id", "user_id", "created_at").
		Updates(&m)
	if result.Error != nil {
		return database.TranslateError(result.Error, "update session")
	}
	if result.RowsAffected == 0 {
		return domain.ErrSessionExpired.WithData("session_id", s.ID).WithData("reason", "not found")
	}
	return nil
}

// Access lee la sesión con su usuario y el rol del usuario en una consulta.
func (r *SessionRepository) Access(ctx context.Context, sessionID uuid.UUID) (domain.Access, error) {
	var row accessRow
	err := database.Conn(ctx, r.db).
		Table("user_session AS s").
		Select(`s.id AS session_id, s.user_id, s.expires_at, s.revoked_at,
			u.username, u.is_active AS user_is_active, u.must_change_password,
			r.id AS role_id, r.is_system AS role_is_system, r.is_active AS role_is_active, r.permissions`).
		Joins("JOIN app_user u ON u.id = s.user_id").
		Joins("JOIN role r ON r.id = u.role_id").
		Where("s.id = ?", sessionID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Access{}, domain.ErrSessionExpired.WithData("session_id", sessionID).WithData("reason", "not found")
	}
	if err != nil {
		return domain.Access{}, database.TranslateError(err, "find session access")
	}
	return row.toDomain(), nil
}

func (r *SessionRepository) RevokeUserSessions(ctx context.Context, userID, except uuid.UUID, at time.Time) error {
	query := database.Conn(ctx, r.db).
		Model(&sessionModel{}).
		Where("user_id = ? AND revoked_at IS NULL", userID)
	if except != uuid.Nil {
		query = query.Where("id <> ?", except)
	}
	if err := query.Update("revoked_at", at).Error; err != nil {
		return database.TranslateError(err, "revoke user sessions")
	}
	return nil
}

func (r *SessionRepository) DeleteClosed(ctx context.Context, before time.Time) (int64, error) {
	result := database.Conn(ctx, r.db).
		Where("expires_at < ? OR revoked_at < ?", before, before).
		Delete(&sessionModel{})
	if result.Error != nil {
		return 0, database.TranslateError(result.Error, "delete closed sessions")
	}
	return result.RowsAffected, nil
}
