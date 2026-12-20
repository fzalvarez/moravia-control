package application

import (
	"context"
	"errors"
	"strings"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/security"
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// UserInput son los datos del alta de un usuario. Password es una contraseña
// temporal: el usuario debe cambiarla al entrar.
type UserInput struct {
	FirstName string
	LastName  string
	Username  string
	Email     string
	Phone     string // formato internacional; lo valida el DTO
	Password  string
	RoleID    uuid.UUID
}

// CreateUser da de alta un usuario activo con una contraseña temporal. Su rol
// debe estar activo.
func (s *Service) CreateUser(ctx context.Context, in UserInput) (domain.User, error) {
	u, err := s.newUser(in, true)
	if err != nil {
		return domain.User{}, err
	}
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.users.Lock(ctx); err != nil {
			return err
		}
		role, err := s.roles.Get(ctx, in.RoleID)
		if err != nil {
			return err
		}
		if !role.IsActive {
			return domain.ErrRoleInactive.WithData("role_id", role.ID)
		}
		u.RoleID = role.ID
		return s.createUser(ctx, u)
	})
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// AdministratorInput son los datos de un administrador creado fuera de la API:
// por el comando cmd/admin o, el primero, al arrancar (ADMIN_*).
type AdministratorInput struct {
	FirstName string
	LastName  string
	Username  string
	Email     string
	Password  string
}

// CreateAdministrator da de alta un usuario con el rol de sistema
// (Administrador), y crea ese rol si aún no existe. Lo usa el comando
// cmd/admin para crear otro administrador, o para recuperar el acceso si no
// queda ninguno. Como quien lo ejecuta elige la contraseña, no queda como
// temporal.
func (s *Service) CreateAdministrator(ctx context.Context, in AdministratorInput) (domain.User, error) {
	u, err := s.newUser(in.userInput(), false)
	if err != nil {
		return domain.User{}, err
	}
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.users.Lock(ctx); err != nil {
			return err
		}
		return s.createAdministrator(ctx, &u)
	})
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// HasUsers dice si ya existe algún usuario.
func (s *Service) HasUsers(ctx context.Context) (bool, error) {
	return s.users.Exists(ctx)
}

// CreateInitialAdministrator crea el primer administrador si todavía no hay
// ningún usuario, y devuelve si lo creó. Si ya hay usuarios no hace nada, ni
// valida los datos. Lo usa el arranque con ADMIN_*. La contraseña queda
// temporal: la conoce quien configuró el servidor, así que el primer login
// obliga a cambiarla.
func (s *Service) CreateInitialAdministrator(ctx context.Context, in AdministratorInput) (bool, error) {
	if exists, err := s.users.Exists(ctx); err != nil || exists {
		return false, err
	}
	u, err := s.newUser(in.userInput(), true)
	if err != nil {
		return false, err
	}
	created := false
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.users.Lock(ctx); err != nil {
			return err
		}
		// Otra instancia que arrancó a la vez pudo crearlo primero.
		exists, err := s.users.Exists(ctx)
		if err != nil || exists {
			return err
		}
		if err := s.createAdministrator(ctx, &u); err != nil {
			return err
		}
		created = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return created, nil
}

// createAdministrator le da al usuario el rol de sistema, que crea si aún no
// existe, y lo guarda. Va dentro de Lock.
func (s *Service) createAdministrator(ctx context.Context, u *domain.User) error {
	role, err := s.roles.GetSystem(ctx)
	if errors.Is(err, domain.ErrRoleNotFound) {
		role, err = s.createSystemRole(ctx)
	}
	if err != nil {
		return err
	}
	u.RoleID = role.ID
	return s.createUser(ctx, *u)
}

func (in AdministratorInput) userInput() UserInput {
	return UserInput{FirstName: in.FirstName, LastName: in.LastName, Username: in.Username, Email: in.Email, Password: in.Password}
}

// UserChanges son los datos de un usuario que cambian; los nil quedan igual.
type UserChanges struct {
	FirstName *string
	LastName  *string
	Username  *string
	Email     *string // "" lo quita
	Phone     *string // "" lo quita
	RoleID    *uuid.UUID
}

// UpdateUser cambia los datos enviados, con las mismas reglas del alta. El
// nuevo rol debe estar activo, y el último administrador activo no cambia de
// rol. Un cambio de rol aplica desde la petición siguiente del usuario.
func (s *Service) UpdateUser(ctx context.Context, id uuid.UUID, in UserChanges) (domain.User, error) {
	var firstName, lastName, username string
	var err error
	if in.FirstName != nil {
		if firstName, err = requiredText("first_name", *in.FirstName); err != nil {
			return domain.User{}, err
		}
	}
	if in.LastName != nil {
		if lastName, err = requiredText("last_name", *in.LastName); err != nil {
			return domain.User{}, err
		}
	}
	if in.Username != nil {
		if username, err = normalizeUsername(*in.Username); err != nil {
			return domain.User{}, err
		}
	}

	var u domain.User
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if in.RoleID != nil {
			if err := s.users.Lock(ctx); err != nil {
				return err
			}
		}
		if u, err = s.users.GetForUpdate(ctx, id); err != nil {
			return err
		}
		before := userFields(u)
		if in.FirstName != nil {
			u.FirstName = firstName
		}
		if in.LastName != nil {
			u.LastName = lastName
		}
		if in.Username != nil {
			u.Username = username
		}
		if in.Email != nil {
			u.Email = strings.TrimSpace(*in.Email)
		}
		if in.Phone != nil {
			u.Phone = *in.Phone
		}
		changes := audit.Diff(before, userFields(u))
		roleChanged := in.RoleID != nil && *in.RoleID != u.RoleID
		if len(changes) == 0 && !roleChanged {
			return nil
		}
		previousRole := u.RoleID
		if roleChanged {
			if err := s.changeRole(ctx, &u, *in.RoleID); err != nil {
				return err
			}
		}
		u.UpdatedAt = database.Now()
		if err := s.users.Update(ctx, u); err != nil {
			return err
		}
		if len(changes) > 0 {
			err := s.audit.Record(ctx, audit.Entry{
				Entity: entityUser, EntityID: u.ID.String(), Action: actionUpdate, Changes: changes,
			})
			if err != nil {
				return err
			}
		}
		if !roleChanged {
			return nil
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityUser, EntityID: u.ID.String(), Action: actionRoleChange,
			Changes: map[string]audit.Change{"role_id": {From: previousRole, To: u.RoleID}},
		})
	})
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// ChangeUserStatus activa o desactiva un usuario. Nadie se desactiva a sí
// mismo, el último administrador activo no se desactiva, y desactivar cierra
// sus sesiones. Para activarlo, su rol debe estar activo. Si ya está en ese
// estado, no cambia nada.
func (s *Service) ChangeUserStatus(ctx context.Context, id uuid.UUID, active bool) (domain.User, error) {
	if p, ok := security.PrincipalFrom(ctx); ok && p.UserID == id && !active {
		return domain.User{}, domain.ErrSelfDeactivation
	}
	var u domain.User
	err := s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.users.Lock(ctx); err != nil {
			return err
		}
		var err error
		if u, err = s.users.GetForUpdate(ctx, id); err != nil {
			return err
		}
		if u.IsActive == active {
			return nil
		}
		at := database.Now()
		if active {
			role, err := s.roles.Get(ctx, u.RoleID)
			if err != nil {
				return err
			}
			if !role.IsActive {
				return domain.ErrRoleInactive.WithData("role_id", role.ID)
			}
		} else {
			if err := s.requireOtherAdministrator(ctx, u); err != nil {
				return err
			}
			if err := s.sessions.RevokeUserSessions(ctx, id, uuid.Nil, at); err != nil {
				return err
			}
		}
		u.IsActive, u.UpdatedAt = active, at
		if err := s.users.Update(ctx, u); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityUser, EntityID: u.ID.String(), Action: actionStatusChange,
			Changes: map[string]audit.Change{"is_active": {From: !active, To: active}},
		})
	})
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// ResetPassword deja una contraseña temporal elegida por el administrador: el
// usuario debe cambiarla al entrar. Desbloquea la cuenta y cierra sus
// sesiones.
func (s *Service) ResetPassword(ctx context.Context, id uuid.UUID, password string) (domain.User, error) {
	hash, err := s.hashPassword("password", password)
	if err != nil {
		return domain.User{}, err
	}
	var u domain.User
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if u, err = s.users.GetForUpdate(ctx, id); err != nil {
			return err
		}
		at := database.Now()
		u.PasswordHash, u.MustChangePassword = hash, true
		u.FailedLogins, u.LockedUntil = 0, nil
		u.UpdatedAt = at
		if err := s.users.Update(ctx, u); err != nil {
			return err
		}
		if err := s.sessions.RevokeUserSessions(ctx, id, uuid.Nil, at); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityUser, EntityID: u.ID.String(), Action: actionPasswordReset,
		})
	})
	if err != nil {
		return domain.User{}, err
	}
	return u, nil
}

// ListUsers devuelve una página de los usuarios.
func (s *Service) ListUsers(ctx context.Context, filter domain.UserFilter, req pagination.Request) (pagination.Page[domain.User], error) {
	filter.Query = strings.TrimSpace(filter.Query)
	return s.users.List(ctx, filter, req)
}

// GetUser devuelve un usuario.
func (s *Service) GetUser(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return s.users.Get(ctx, id)
}

// UserHistory devuelve una página del historial del usuario, de lo más nuevo a
// lo más viejo: sus cambios y sus inicios y cierres de sesión.
func (s *Service) UserHistory(ctx context.Context, id uuid.UUID, req pagination.Request) (pagination.Page[audit.Record], error) {
	if _, err := s.GetUser(ctx, id); err != nil {
		return pagination.Page[audit.Record]{}, err
	}
	return s.audit.History(ctx, entityUser, id.String(), req)
}

// newUser valida los datos del alta y arma el usuario activo. temporary indica
// si la contraseña es temporal (la puso otra persona). El rol lo pone quien
// llama.
func (s *Service) newUser(in UserInput, temporary bool) (domain.User, error) {
	u := domain.User{
		Email:              strings.TrimSpace(in.Email),
		Phone:              in.Phone,
		MustChangePassword: temporary,
		IsActive:           true,
	}
	var err error
	if u.FirstName, err = requiredText("first_name", in.FirstName); err != nil {
		return domain.User{}, err
	}
	if u.LastName, err = requiredText("last_name", in.LastName); err != nil {
		return domain.User{}, err
	}
	if u.Username, err = normalizeUsername(in.Username); err != nil {
		return domain.User{}, err
	}
	if u.PasswordHash, err = s.hashPassword("password", in.Password); err != nil {
		return domain.User{}, err
	}
	if u.ID, err = uuid.NewV7(); err != nil {
		return domain.User{}, apperror.Internal("generate user id", err)
	}
	u.CreatedAt = database.Now()
	u.UpdatedAt = u.CreatedAt
	return u, nil
}

// createUser guarda el usuario y registra el alta en el historial.
func (s *Service) createUser(ctx context.Context, u domain.User) error {
	if err := s.users.Create(ctx, u); err != nil {
		return err
	}
	changes := userFields(u)
	changes["role_id"] = u.RoleID
	return s.audit.Record(ctx, audit.Entry{
		Entity: entityUser, EntityID: u.ID.String(), Action: actionCreate, Changes: changes,
	})
}

// changeRole asigna al usuario un rol activo. Si el usuario es un
// administrador activo, exige que quede otro. Va dentro de Lock.
func (s *Service) changeRole(ctx context.Context, u *domain.User, roleID uuid.UUID) error {
	role, err := s.roles.Get(ctx, roleID)
	if err != nil {
		return err
	}
	if !role.IsActive {
		return domain.ErrRoleInactive.WithData("role_id", role.ID)
	}
	if u.IsActive {
		if err := s.requireOtherAdministrator(ctx, *u); err != nil {
			return err
		}
	}
	u.RoleID = role.ID
	return nil
}

// requireOtherAdministrator exige, si u es administrador, que haya otro
// administrador activo: moravia-control no puede quedarse sin acceso. Va dentro de
// Lock.
func (s *Service) requireOtherAdministrator(ctx context.Context, u domain.User) error {
	system, err := s.roles.GetSystem(ctx)
	if errors.Is(err, domain.ErrRoleNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if u.RoleID != system.ID {
		return nil
	}
	admins, err := s.users.CountActiveInRole(ctx, system.ID)
	if err != nil {
		return err
	}
	if admins <= 1 {
		return domain.ErrLastAdministrator.WithData("user_id", u.ID)
	}
	return nil
}

// userFields son los datos del usuario que se comparan en el historial. La
// contraseña nunca entra.
func userFields(u domain.User) map[string]any {
	return map[string]any{
		"first_name": u.FirstName,
		"last_name":  u.LastName,
		"username":   u.Username,
		"email":      u.Email,
		"phone":      u.Phone,
	}
}
