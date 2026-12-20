package api

import (
	"time"

	"moravia-control/internal/modules/identity/application"
	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/security"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// Peticiones. Validan el formato; las reglas de negocio (formato del username,
// política de contraseñas, permisos del catálogo) las aplica el caso de uso.

type loginRequest struct {
	Username string `json:"username" binding:"required,max=50"`
	Password string `json:"password" binding:"required,max=72"`
}

type changePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required,max=72"`
	NewPassword     string `json:"new_password" binding:"required,min=8,max=72"`
}

type createRoleRequest struct {
	Name        string   `json:"name" binding:"required,max=100"`
	Description string   `json:"description" binding:"max=300"`
	Permissions []string `json:"permissions" binding:"required,min=1,dive,required,max=100"`
}

// updateRoleRequest es un PATCH: solo cambia lo que se envía. permissions, si
// viene, reemplaza la lista completa.
type updateRoleRequest struct {
	Name        *string  `json:"name" binding:"omitnil,min=1,max=100"`
	Description *string  `json:"description" binding:"omitnil,max=300"`
	Permissions []string `json:"permissions" binding:"omitnil,min=1,dive,required,max=100"`
}

type changeStatusRequest struct {
	IsActive *bool `json:"is_active" binding:"required"`
}

// listRolesRequest son los parámetros del listado: ?page=1&limit=20&sort=name&is_active=true
type listRolesRequest struct {
	pagination.Request
	IsActive *bool `form:"is_active"`
}

type createUserRequest struct {
	FirstName string `json:"first_name" binding:"required,max=100"`
	LastName  string `json:"last_name" binding:"required,max=100"`
	Username  string `json:"username" binding:"required,min=3,max=50"`
	Email     string `json:"email" binding:"omitempty,email,max=254"`
	Phone     string `json:"phone" binding:"omitempty,e164"`
	Password  string `json:"password" binding:"required,min=8,max=72"`
	RoleID    string `json:"role_id" binding:"required,uuid"`
}

// updateUserRequest es un PATCH: solo cambia lo que se envía. email y phone
// aceptan "" para quitarlos.
type updateUserRequest struct {
	FirstName *string `json:"first_name" binding:"omitnil,min=1,max=100"`
	LastName  *string `json:"last_name" binding:"omitnil,min=1,max=100"`
	Username  *string `json:"username" binding:"omitnil,min=3,max=50"`
	Email     *string `json:"email" binding:"omitnil,email_or_empty,max=254"`
	Phone     *string `json:"phone" binding:"omitnil,e164_or_empty"`
	RoleID    *string `json:"role_id" binding:"omitnil,uuid"`
}

type resetPasswordRequest struct {
	Password string `json:"password" binding:"required,min=8,max=72"`
}

// listUsersRequest son los parámetros del listado:
// ?page=1&limit=20&sort=username&role_id=…&is_active=true&q=perez
type listUsersRequest struct {
	pagination.Request
	RoleID   string `form:"role_id" binding:"omitempty,uuid"`
	IsActive *bool  `form:"is_active"`
	Q        string `form:"q" binding:"max=100"`
}

func (r loginRequest) toInput() application.LoginInput {
	return application.LoginInput{Username: r.Username, Password: r.Password}
}

func (r createRoleRequest) toInput() application.RoleInput {
	return application.RoleInput{Name: r.Name, Description: r.Description, Permissions: r.Permissions}
}

func (r updateRoleRequest) toInput() application.RoleChanges {
	return application.RoleChanges{Name: r.Name, Description: r.Description, Permissions: r.Permissions}
}

func (r createUserRequest) toInput() application.UserInput {
	return application.UserInput{
		FirstName: r.FirstName,
		LastName:  r.LastName,
		Username:  r.Username,
		Email:     r.Email,
		Phone:     r.Phone,
		Password:  r.Password,
		RoleID:    uuid.MustParse(r.RoleID),
	}
}

func (r updateUserRequest) toInput() application.UserChanges {
	in := application.UserChanges{
		FirstName: r.FirstName,
		LastName:  r.LastName,
		Username:  r.Username,
		Email:     r.Email,
		Phone:     r.Phone,
	}
	if r.RoleID != nil {
		id := uuid.MustParse(*r.RoleID)
		in.RoleID = &id
	}
	return in
}

func (r listUsersRequest) filter() domain.UserFilter {
	f := domain.UserFilter{IsActive: r.IsActive, Query: r.Q}
	if r.RoleID != "" {
		f.RoleID = uuid.MustParse(r.RoleID)
	}
	return f
}

// Respuestas.

// loginResponse es todo lo que devuelve el login: el refresh token viaja en la
// cookie y el perfil se pide a /me. El vencimiento del access token está en
// su claim exp.
type loginResponse struct {
	AccessToken        string `json:"access_token"`
	MustChangePassword bool   `json:"must_change_password"`
}

// accessTokenResponse es la respuesta de /auth/refresh.
type accessTokenResponse struct {
	AccessToken string `json:"access_token"`
}

// profileResponse es el usuario autenticado: lo que el front necesita para
// mostrar quién entró y armar el menú.
type profileResponse struct {
	User               profileUser `json:"user"`
	Role               profileRole `json:"role"`
	Permissions        []string    `json:"permissions"`
	MustChangePassword bool        `json:"must_change_password"`
}

type profileUser struct {
	ID        string `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type profileRole struct {
	Name string `json:"name"`
}

type userResponse struct {
	ID                 string     `json:"id"`
	RoleID             string     `json:"role_id"`
	FirstName          string     `json:"first_name"`
	LastName           string     `json:"last_name"`
	Username           string     `json:"username"`
	Email              string     `json:"email"`
	Phone              string     `json:"phone"`
	MustChangePassword bool       `json:"must_change_password"`
	LockedUntil        *time.Time `json:"locked_until"`
	LastLoginAt        *time.Time `json:"last_login_at"`
	IsActive           bool       `json:"is_active"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

type roleResponse struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	Permissions []string  `json:"permissions"` // vacío en el rol de sistema: tiene todos
	IsSystem    bool      `json:"is_system"`
	IsActive    bool      `json:"is_active"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type permissionResponse struct {
	Code        string `json:"code"`
	Description string `json:"description"`
}

func toProfileResponse(p application.Profile) profileResponse {
	return profileResponse{
		User: profileUser{
			ID: p.User.ID.String(), FirstName: p.User.FirstName, LastName: p.User.LastName, Username: p.User.Username,
		},
		Role:               profileRole{Name: p.Role.Name},
		Permissions:        p.Permissions,
		MustChangePassword: p.User.MustChangePassword,
	}
}

func toUserResponse(u domain.User) userResponse {
	return userResponse{
		ID:                 u.ID.String(),
		RoleID:             u.RoleID.String(),
		FirstName:          u.FirstName,
		LastName:           u.LastName,
		Username:           u.Username,
		Email:              u.Email,
		Phone:              u.Phone,
		MustChangePassword: u.MustChangePassword,
		LockedUntil:        u.LockedUntil,
		LastLoginAt:        u.LastLoginAt,
		IsActive:           u.IsActive,
		CreatedAt:          u.CreatedAt,
		UpdatedAt:          u.UpdatedAt,
	}
}

func toRoleResponse(r domain.Role) roleResponse {
	return roleResponse{
		ID:          r.ID.String(),
		Name:        r.Name,
		Description: r.Description,
		Permissions: r.Permissions,
		IsSystem:    r.IsSystem,
		IsActive:    r.IsActive,
		CreatedAt:   r.CreatedAt,
		UpdatedAt:   r.UpdatedAt,
	}
}

func toPermissionResponse(p security.Permission) permissionResponse {
	return permissionResponse{Code: p.Code, Description: p.Description}
}
