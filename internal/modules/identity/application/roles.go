package application

import (
	"context"
	"strings"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/database"
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// RoleInput son los datos del alta de un rol.
type RoleInput struct {
	Name        string
	Description string
	Permissions []string
}

// CreateRole da de alta un rol activo. El nombre no se repite (sin distinguir
// mayúsculas) y los permisos deben ser del catálogo.
func (s *Service) CreateRole(ctx context.Context, in RoleInput) (domain.Role, error) {
	r := domain.Role{Description: strings.TrimSpace(in.Description), IsActive: true}
	var err error
	if r.Name, err = requiredText("name", in.Name); err != nil {
		return domain.Role{}, err
	}
	if r.Permissions, err = s.rolePermissions(in.Permissions); err != nil {
		return domain.Role{}, err
	}
	if r.ID, err = uuid.NewV7(); err != nil {
		return domain.Role{}, apperror.Internal("generate role id", err)
	}
	r.CreatedAt = database.Now()
	r.UpdatedAt = r.CreatedAt

	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.roles.Create(ctx, r); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityRole, EntityID: r.ID.String(), Action: actionCreate, Changes: roleFields(r),
		})
	})
	if err != nil {
		return domain.Role{}, err
	}
	return r, nil
}

// RoleChanges son los datos de un rol que cambian; los nil quedan igual.
type RoleChanges struct {
	Name        *string
	Description *string
	Permissions []string // nil: no cambian; si vienen, reemplazan la lista
}

// UpdateRole cambia los datos enviados, con las mismas reglas del alta. El rol
// de sistema no se modifica. Los permisos nuevos aplican a sus usuarios desde
// la petición siguiente.
func (s *Service) UpdateRole(ctx context.Context, id uuid.UUID, in RoleChanges) (domain.Role, error) {
	var name string
	var permissions []string
	var err error
	if in.Name != nil {
		if name, err = requiredText("name", *in.Name); err != nil {
			return domain.Role{}, err
		}
	}
	if in.Permissions != nil {
		if permissions, err = s.rolePermissions(in.Permissions); err != nil {
			return domain.Role{}, err
		}
	}

	var r domain.Role
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if r, err = s.roles.GetForUpdate(ctx, id); err != nil {
			return err
		}
		if r.IsSystem {
			return domain.ErrSystemRoleReadOnly.WithData("role_id", id)
		}
		before := roleFields(r)
		if in.Name != nil {
			r.Name = name
		}
		if in.Description != nil {
			r.Description = strings.TrimSpace(*in.Description)
		}
		if in.Permissions != nil {
			r.Permissions = permissions
		}
		changes := audit.Diff(before, roleFields(r))
		if len(changes) == 0 {
			return nil
		}
		r.UpdatedAt = database.Now()
		if err := s.roles.Update(ctx, r); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityRole, EntityID: r.ID.String(), Action: actionUpdate, Changes: changes,
		})
	})
	if err != nil {
		return domain.Role{}, err
	}
	return r, nil
}

// ChangeRoleStatus activa o desactiva un rol. Solo se desactiva si no tiene
// usuarios activos, y el rol de sistema no se desactiva. Si ya está en ese
// estado, no cambia nada.
func (s *Service) ChangeRoleStatus(ctx context.Context, id uuid.UUID, active bool) (domain.Role, error) {
	var r domain.Role
	err := s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.users.Lock(ctx); err != nil {
			return err
		}
		var err error
		if r, err = s.roles.GetForUpdate(ctx, id); err != nil {
			return err
		}
		if r.IsSystem {
			return domain.ErrSystemRoleReadOnly.WithData("role_id", id)
		}
		if r.IsActive == active {
			return nil
		}
		if !active {
			inUse, err := s.users.CountActiveInRole(ctx, id)
			if err != nil {
				return err
			}
			if inUse > 0 {
				return domain.ErrRoleInUse.WithDetails(map[string]int{"active_users": inUse})
			}
		}
		r.IsActive, r.UpdatedAt = active, database.Now()
		if err := s.roles.Update(ctx, r); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityRole, EntityID: r.ID.String(), Action: actionStatusChange,
			Changes: map[string]audit.Change{"is_active": {From: !active, To: active}},
		})
	})
	if err != nil {
		return domain.Role{}, err
	}
	return r, nil
}

// ListRoles devuelve una página de los roles.
func (s *Service) ListRoles(ctx context.Context, filter domain.RoleFilter, req pagination.Request) (pagination.Page[domain.Role], error) {
	return s.roles.List(ctx, filter, req)
}

// GetRole devuelve un rol.
func (s *Service) GetRole(ctx context.Context, id uuid.UUID) (domain.Role, error) {
	return s.roles.Get(ctx, id)
}

// RoleHistory devuelve una página del historial del rol, de lo más nuevo a lo
// más viejo.
func (s *Service) RoleHistory(ctx context.Context, id uuid.UUID, req pagination.Request) (pagination.Page[audit.Record], error) {
	if _, err := s.GetRole(ctx, id); err != nil {
		return pagination.Page[audit.Record]{}, err
	}
	return s.audit.History(ctx, entityRole, id.String(), req)
}

// createSystemRole crea el rol Administrador.
func (s *Service) createSystemRole(ctx context.Context) (domain.Role, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return domain.Role{}, apperror.Internal("generate role id", err)
	}
	at := database.Now()
	r := domain.Role{
		ID:          id,
		Name:        domain.SystemRoleName,
		Description: "Tiene todos los permisos",
		Permissions: []string{},
		IsSystem:    true,
		IsActive:    true,
		CreatedAt:   at,
		UpdatedAt:   at,
	}
	if err := s.roles.Create(ctx, r); err != nil {
		return domain.Role{}, err
	}
	err = s.audit.Record(ctx, audit.Entry{
		Entity: entityRole, EntityID: r.ID.String(), Action: actionCreate, Changes: roleFields(r),
	})
	return r, err
}

// roleFields son los datos del rol que se comparan en el historial.
func roleFields(r domain.Role) map[string]any {
	return map[string]any{
		"name":        r.Name,
		"description": r.Description,
		"permissions": r.Permissions,
	}
}
