package persistence

import (
	"time"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/database"

	"github.com/google/uuid"
)

type roleModel struct {
	ID          uuid.UUID `gorm:"primaryKey"`
	Name        string
	Description string
	Permissions database.TextArray `gorm:"type:text[]"`
	IsSystem    bool
	IsActive    bool
	CreatedAt   time.Time `gorm:"autoCreateTime:false"` // las fechas las pone el caso de uso
	UpdatedAt   time.Time `gorm:"autoUpdateTime:false"`
}

func (roleModel) TableName() string { return "role" }

func toRoleModel(r domain.Role) roleModel {
	return roleModel{
		ID:          r.ID,
		Name:        r.Name,
		Description: r.Description,
		Permissions: database.TextArray(r.Permissions),
		IsSystem:    r.IsSystem,
		IsActive:    r.IsActive,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

func (m roleModel) toDomain() domain.Role {
	permissions := []string(m.Permissions)
	if permissions == nil {
		permissions = []string{}
	}
	return domain.Role{
		ID:          m.ID,
		Name:        m.Name,
		Description: m.Description,
		Permissions: permissions,
		IsSystem:    m.IsSystem,
		IsActive:    m.IsActive,
		CreatedAt:   m.CreatedAt,
		UpdatedAt:   m.UpdatedAt,
	}
}

type userModel struct {
	ID                 uuid.UUID `gorm:"primaryKey"`
	RoleID             uuid.UUID
	FirstName          string
	LastName           string
	Username           string
	Email              string
	Phone              string
	PasswordHash       string
	MustChangePassword bool
	FailedLogins       int
	LockedUntil        *time.Time
	LastLoginAt        *time.Time
	IsActive           bool
	CreatedAt          time.Time `gorm:"autoCreateTime:false"`
	UpdatedAt          time.Time `gorm:"autoUpdateTime:false"`
}

func (userModel) TableName() string { return "app_user" }

func toUserModel(u domain.User) userModel {
	return userModel{
		ID:                 u.ID,
		RoleID:             u.RoleID,
		FirstName:          u.FirstName,
		LastName:           u.LastName,
		Username:           u.Username,
		Email:              u.Email,
		Phone:              u.Phone,
		PasswordHash:       u.PasswordHash,
		MustChangePassword: u.MustChangePassword,
		FailedLogins:       u.FailedLogins,
		LockedUntil:        u.LockedUntil,
		LastLoginAt:        u.LastLoginAt,
		IsActive:           u.IsActive,
		CreatedAt:          u.CreatedAt,
		UpdatedAt:          u.UpdatedAt,
	}
}

func (m userModel) toDomain() domain.User {
	return domain.User{
		ID:                 m.ID,
		RoleID:             m.RoleID,
		FirstName:          m.FirstName,
		LastName:           m.LastName,
		Username:           m.Username,
		Email:              m.Email,
		Phone:              m.Phone,
		PasswordHash:       m.PasswordHash,
		MustChangePassword: m.MustChangePassword,
		FailedLogins:       m.FailedLogins,
		LockedUntil:        m.LockedUntil,
		LastLoginAt:        m.LastLoginAt,
		IsActive:           m.IsActive,
		CreatedAt:          m.CreatedAt,
		UpdatedAt:          m.UpdatedAt,
	}
}

type sessionModel struct {
	ID                       uuid.UUID `gorm:"primaryKey"`
	UserID                   uuid.UUID
	RefreshTokenHash         string
	PreviousRefreshTokenHash *string
	IP                       string
	UserAgent                string
	CreatedAt                time.Time `gorm:"autoCreateTime:false"`
	LastUsedAt               time.Time
	ExpiresAt                time.Time
	RevokedAt                *time.Time
}

func (sessionModel) TableName() string { return "user_session" }

func toSessionModel(s domain.Session) sessionModel {
	m := sessionModel{
		ID:               s.ID,
		UserID:           s.UserID,
		RefreshTokenHash: s.RefreshTokenHash,
		IP:               s.IP,
		UserAgent:        s.UserAgent,
		CreatedAt:        s.CreatedAt,
		LastUsedAt:       s.LastUsedAt,
		ExpiresAt:        s.ExpiresAt,
		RevokedAt:        s.RevokedAt,
	}
	if s.PreviousRefreshTokenHash != "" {
		m.PreviousRefreshTokenHash = &s.PreviousRefreshTokenHash
	}
	return m
}

func (m sessionModel) toDomain() domain.Session {
	s := domain.Session{
		ID:               m.ID,
		UserID:           m.UserID,
		RefreshTokenHash: m.RefreshTokenHash,
		IP:               m.IP,
		UserAgent:        m.UserAgent,
		CreatedAt:        m.CreatedAt,
		LastUsedAt:       m.LastUsedAt,
		ExpiresAt:        m.ExpiresAt,
		RevokedAt:        m.RevokedAt,
	}
	if m.PreviousRefreshTokenHash != nil {
		s.PreviousRefreshTokenHash = *m.PreviousRefreshTokenHash
	}
	return s
}

// accessRow es el resultado de la consulta de Access: sesión, usuario y rol.
type accessRow struct {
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
	Permissions        database.TextArray
}

func (r accessRow) toDomain() domain.Access {
	return domain.Access{
		SessionID:          r.SessionID,
		UserID:             r.UserID,
		ExpiresAt:          r.ExpiresAt,
		RevokedAt:          r.RevokedAt,
		Username:           r.Username,
		UserIsActive:       r.UserIsActive,
		MustChangePassword: r.MustChangePassword,
		RoleID:             r.RoleID,
		RoleIsSystem:       r.RoleIsSystem,
		RoleIsActive:       r.RoleIsActive,
		Permissions:        r.Permissions,
	}
}
