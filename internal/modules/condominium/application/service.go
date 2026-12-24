// Package application contiene los casos de uso de condominium: el alta
// automática en Moravia, el plan, la suspensión, el acceso del administrador
// y la verificación de los dominios (spec 019).
package application

import (
	"context"
	"slices"
	"strings"

	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/condominium/ports"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/security"
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// Entidad y acciones del historial (condominium_audit).
const (
	entityCondominium = "condominium"

	actionCreate      = "create"
	actionLink        = "link"
	actionPlanChange  = "plan_change"
	actionSuspend     = "suspend"
	actionReactivate  = "reactivate"
	actionAdminAccess = "admin_access_reset"
)

// Service reúne los casos de uso de condominium.
type Service struct {
	repo      ports.Repository
	tx        ports.Transactor
	audit     ports.AuditLog
	customers ports.Customers
	moravia   ports.Moravia // nil: conexión con Moravia sin configurar
	verifier  ports.Verifier
	setup     domain.Setup
}

func NewService(repo ports.Repository, tx ports.Transactor, auditLog ports.AuditLog, customers ports.Customers,
	moravia ports.Moravia, verifier ports.Verifier, setup domain.Setup) *Service {
	return &Service{repo: repo, tx: tx, audit: auditLog, customers: customers, moravia: moravia, verifier: verifier, setup: setup}
}

// Setup son los datos para configurar los dominios.
func (s *Service) Setup() domain.Setup { return s.setup }

// Addresses son las direcciones de un condominio.
func (s *Service) Addresses(slug string) domain.Addresses {
	return domain.AddressesFor(slug, s.setup.DomainBase)
}

// CreateInput son los datos del alta.
type CreateInput struct {
	CustomerID      uuid.UUID
	Slug            string
	Name            string
	Plan            string
	AdminUsername   string
	AdminFirstNames string
	AdminLastNames  string
	DatosPeruAPIKey string
	DeepSeekAPIKey  string
}

// Created es el resultado del alta: el código de activación se muestra una
// sola vez.
type Created struct {
	Condominium domain.Condominium
	Remote      domain.Remote
	Addresses   domain.Addresses
	AdminAccess domain.AdminAccess
}

// View es un condominio con lo que informa Moravia. Remote es nil si Moravia
// no respondió; Condominium.ID es uuid.Nil si existe en Moravia sin vínculo
// con un cliente (dado de alta por comando).
type View struct {
	Condominium domain.Condominium
	Remote      *domain.Remote
	Addresses   domain.Addresses
}

// Create da de alta el condominio en Moravia (base, registro, migración y
// administrador) y lo vincula al cliente. Primero valida todo localmente para
// no crear nada en Moravia si el alta no puede terminar aquí.
func (s *Service) Create(ctx context.Context, in CreateInput) (Created, error) {
	moravia, err := s.requireMoravia()
	if err != nil {
		return Created{}, err
	}
	c := domain.Condominium{
		CustomerID:    in.CustomerID,
		Slug:          strings.ToLower(strings.TrimSpace(in.Slug)),
		Name:          strings.TrimSpace(in.Name),
		Plan:          domain.Plan(strings.TrimSpace(in.Plan)),
		AdminUsername: strings.ToLower(strings.TrimSpace(in.AdminUsername)),
	}
	invalid := check(c)
	for _, f := range []struct{ field, value string }{
		{"admin_username", c.AdminUsername}, {"admin_first_names", strings.TrimSpace(in.AdminFirstNames)},
		{"admin_last_names", strings.TrimSpace(in.AdminLastNames)},
	} {
		if f.value == "" {
			invalid = append(invalid, apperror.InvalidField{Field: f.field, Rule: "required"})
		}
	}
	if len(invalid) > 0 {
		return Created{}, apperror.Validation(invalid...)
	}
	if _, err := s.customers.RequireActive(ctx, c.CustomerID); err != nil {
		return Created{}, err
	}
	if exists, err := s.repo.ExistsSlug(ctx, c.Slug); err != nil {
		return Created{}, err
	} else if exists {
		return Created{}, domain.ErrCondominiumSlugExists.WithData("slug", c.Slug)
	}
	if c.ID, err = uuid.NewV7(); err != nil {
		return Created{}, apperror.Internal("generate condominium id", err)
	}

	result, err := moravia.Create(ctx, ports.CreateRequest{
		Slug: c.Slug, Name: c.Name, AdminUsername: c.AdminUsername,
		AdminFirstNames: strings.TrimSpace(in.AdminFirstNames), AdminLastNames: strings.TrimSpace(in.AdminLastNames),
		DatosPeruAPIKey: strings.TrimSpace(in.DatosPeruAPIKey), DeepSeekAPIKey: strings.TrimSpace(in.DeepSeekAPIKey),
		Actor: actor(ctx),
	})
	if err != nil {
		return Created{}, err
	}
	c.AdminUsername = result.AdminAccess.Username
	c.CreatedAt = database.Now()
	c.UpdatedAt = c.CreatedAt
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, c); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityCondominium, EntityID: c.ID.String(), Action: actionCreate, Changes: fields(c),
		})
	})
	if err != nil {
		// Ya existe en Moravia: queda como «sin vincular» y se puede vincular.
		return Created{}, apperror.Internal("save condominium after creating it in Moravia: link it from the list", err)
	}
	return Created{Condominium: c, Remote: result.Remote, Addresses: s.Addresses(c.Slug), AdminAccess: result.AdminAccess}, nil
}

// LinkInput vincula a un cliente un condominio que existe en Moravia sin
// vínculo (dado de alta por comando).
type LinkInput struct {
	CustomerID uuid.UUID
	Slug       string
	Plan       string
}

// Link vincula un condominio existente en Moravia con un cliente.
func (s *Service) Link(ctx context.Context, in LinkInput) (View, error) {
	moravia, err := s.requireMoravia()
	if err != nil {
		return View{}, err
	}
	slug := strings.ToLower(strings.TrimSpace(in.Slug))
	remote, err := moravia.Get(ctx, slug)
	if err != nil {
		return View{}, err
	}
	c := domain.Condominium{CustomerID: in.CustomerID, Slug: slug, Name: remote.Name, Plan: domain.Plan(in.Plan)}
	if c.Name == "" {
		c.Name = slug
	}
	if invalid := check(c); len(invalid) > 0 {
		return View{}, apperror.Validation(invalid...)
	}
	if _, err := s.customers.RequireActive(ctx, c.CustomerID); err != nil {
		return View{}, err
	}
	if exists, err := s.repo.ExistsSlug(ctx, slug); err != nil {
		return View{}, err
	} else if exists {
		return View{}, domain.ErrCondominiumLinked.WithData("slug", slug)
	}
	if c.ID, err = uuid.NewV7(); err != nil {
		return View{}, apperror.Internal("generate condominium id", err)
	}
	c.CreatedAt = database.Now()
	c.UpdatedAt = c.CreatedAt
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.repo.Create(ctx, c); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityCondominium, EntityID: c.ID.String(), Action: actionLink, Changes: fields(c),
		})
	})
	if err != nil {
		return View{}, err
	}
	return View{Condominium: c, Remote: &remote, Addresses: s.Addresses(slug)}, nil
}

// List devuelve los condominios con su estado en Moravia. Sin filtro de
// cliente incluye los que existen en Moravia sin vínculo. Si Moravia no
// responde, devuelve los locales sin estado.
func (s *Service) List(ctx context.Context, customerID *uuid.UUID) ([]View, error) {
	local, err := s.repo.List(ctx, customerID)
	if err != nil {
		return nil, err
	}
	remotes := map[string]domain.Remote{}
	var remoteOrder []string
	if s.moravia != nil {
		if list, err := s.moravia.List(ctx); err == nil {
			for _, r := range list {
				remotes[r.Slug] = r
				remoteOrder = append(remoteOrder, r.Slug)
			}
		}
	}
	views := make([]View, 0, len(local))
	linked := map[string]bool{}
	for _, c := range local {
		v := View{Condominium: c, Addresses: s.Addresses(c.Slug)}
		if r, ok := remotes[c.Slug]; ok {
			v.Remote = &r
		}
		linked[c.Slug] = true
		views = append(views, v)
	}
	if customerID == nil {
		for _, slug := range remoteOrder {
			if linked[slug] {
				continue
			}
			r := remotes[slug]
			views = append(views, View{
				Condominium: domain.Condominium{Slug: slug, Name: r.Name, CreatedAt: r.CreatedAt},
				Remote:      &r, Addresses: s.Addresses(slug),
			})
		}
	}
	return views, nil
}

// Get devuelve un condominio con su estado en Moravia (Remote nil si Moravia
// no respondió).
func (s *Service) Get(ctx context.Context, id uuid.UUID) (View, error) {
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	v := View{Condominium: c, Addresses: s.Addresses(c.Slug)}
	if s.moravia != nil {
		if r, err := s.moravia.Get(ctx, c.Slug); err == nil {
			v.Remote = &r
		}
	}
	return v, nil
}

// ChangePlan cambia el plan del condominio.
func (s *Service) ChangePlan(ctx context.Context, id uuid.UUID, plan string) (View, error) {
	var c domain.Condominium
	err := s.tx.InTransaction(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.repo.GetForUpdate(ctx, id); err != nil {
			return err
		}
		before := c.Plan
		c.Plan = domain.Plan(strings.TrimSpace(plan))
		if invalid := check(c); len(invalid) > 0 {
			return apperror.Validation(invalid...)
		}
		if c.Plan == before {
			return nil
		}
		c.UpdatedAt = database.Now()
		if err := s.repo.Update(ctx, c); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityCondominium, EntityID: c.ID.String(), Action: actionPlanChange,
			Changes: map[string]audit.Change{"plan": {From: before, To: c.Plan}},
		})
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, c.ID)
}

// Suspend deja el condominio en solo lectura en Moravia (D-117).
func (s *Service) Suspend(ctx context.Context, id uuid.UUID, reason string) (View, error) {
	return s.changeState(ctx, id, reason, actionSuspend)
}

// Reactivate devuelve el condominio a la operación normal.
func (s *Service) Reactivate(ctx context.Context, id uuid.UUID, reason string) (View, error) {
	return s.changeState(ctx, id, reason, actionReactivate)
}

func (s *Service) changeState(ctx context.Context, id uuid.UUID, reason, action string) (View, error) {
	moravia, err := s.requireMoravia()
	if err != nil {
		return View{}, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return View{}, apperror.Validation(apperror.InvalidField{Field: "reason", Rule: "required"})
	}
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	change := moravia.Suspend
	if action == actionReactivate {
		change = moravia.Reactivate
	}
	remote, err := change(ctx, c.Slug, reason, actor(ctx))
	if err != nil {
		return View{}, err
	}
	if err := s.audit.Record(ctx, audit.Entry{
		Entity: entityCondominium, EntityID: c.ID.String(), Action: action,
		Changes: map[string]audit.Change{"reason": {To: reason}},
	}); err != nil {
		return View{}, err
	}
	return View{Condominium: c, Remote: &remote, Addresses: s.Addresses(c.Slug)}, nil
}

// History devuelve el historial del condominio en moravia-control.
func (s *Service) History(ctx context.Context, id uuid.UUID, req pagination.Request) (pagination.Page[audit.Record], error) {
	if _, err := s.repo.Get(ctx, id); err != nil {
		return pagination.Page[audit.Record]{}, err
	}
	return s.audit.History(ctx, entityCondominium, id.String(), req)
}

// StateHistory devuelve las suspensiones y reactivaciones que registra Moravia.
func (s *Service) StateHistory(ctx context.Context, id uuid.UUID) ([]domain.StateChange, error) {
	moravia, err := s.requireMoravia()
	if err != nil {
		return nil, err
	}
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return moravia.History(ctx, c.Slug)
}

// ResetAdminAccess genera un código de activación nuevo para el
// administrador: anula su contraseña y sus sesiones. Sin username, el primer
// administrador del alta.
func (s *Service) ResetAdminAccess(ctx context.Context, id uuid.UUID, username string) (domain.AdminAccess, error) {
	moravia, err := s.requireMoravia()
	if err != nil {
		return domain.AdminAccess{}, err
	}
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		return domain.AdminAccess{}, err
	}
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		username = c.AdminUsername
	}
	if username == "" {
		return domain.AdminAccess{}, apperror.Validation(apperror.InvalidField{Field: "username", Rule: "required"})
	}
	access, err := moravia.ResetAdminAccess(ctx, c.Slug, username, actor(ctx))
	if err != nil {
		return domain.AdminAccess{}, err
	}
	// El código nunca va al historial.
	if err := s.audit.Record(ctx, audit.Entry{
		Entity: entityCondominium, EntityID: c.ID.String(), Action: actionAdminAccess,
		Changes: map[string]audit.Change{"username": {To: access.Username}},
	}); err != nil {
		return domain.AdminAccess{}, err
	}
	return access, nil
}

// Verify comprueba que la administración, el portal y la API del condominio
// respondan con la app correcta.
func (s *Service) Verify(ctx context.Context, id uuid.UUID) ([]domain.Check, error) {
	c, err := s.repo.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	return s.verifier.Verify(ctx, c.Slug, s.Addresses(c.Slug)), nil
}

// CustomerNames devuelve la razón social de los clientes pedidos.
func (s *Service) CustomerNames(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	names := map[uuid.UUID]string{}
	if len(ids) == 0 {
		return names, nil
	}
	customers, err := s.customers.FindByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, c := range customers {
		names[c.ID] = c.LegalName
	}
	return names, nil
}

func (s *Service) requireMoravia() (ports.Moravia, error) {
	if s.moravia == nil {
		return nil, domain.ErrMoraviaNotConfigured
	}
	return s.moravia, nil
}

// actor es el usuario de la sesión, para el historial de Moravia.
func actor(ctx context.Context) domain.Actor {
	if p, ok := security.PrincipalFrom(ctx); ok {
		return domain.Actor{ID: p.UserID.String(), Name: p.Username}
	}
	return domain.Actor{ID: "system", Name: "moravia-control"}
}

// check revisa los datos propios del condominio.
func check(c domain.Condominium) []apperror.InvalidField {
	var invalid []apperror.InvalidField
	if c.CustomerID == uuid.Nil {
		invalid = append(invalid, apperror.InvalidField{Field: "customer_id", Rule: "required"})
	}
	if len(c.Slug) > domain.SlugMaxLength || !domain.SlugPattern.MatchString(c.Slug) ||
		strings.HasSuffix(c.Slug, "-api") || strings.HasSuffix(c.Slug, "-portal") {
		invalid = append(invalid, apperror.InvalidField{Field: "slug", Rule: "slug"})
	}
	if c.Name == "" || len(c.Name) > 120 {
		invalid = append(invalid, apperror.InvalidField{Field: "name", Rule: "required"})
	}
	if !slices.Contains(domain.Plans, c.Plan) {
		invalid = append(invalid, apperror.InvalidField{Field: "plan", Rule: "oneof"})
	}
	return invalid
}

// fields son los datos que se guardan en el historial.
func fields(c domain.Condominium) map[string]any {
	return map[string]any{
		"customer_id": c.CustomerID.String(), "slug": c.Slug, "name": c.Name, "plan": string(c.Plan),
		"admin_username": c.AdminUsername,
	}
}
