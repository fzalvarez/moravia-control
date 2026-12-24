package application_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"moravia-control/internal/modules/condominium/application"
	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/condominium/ports"
	customerdomain "moravia-control/internal/modules/customer/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// --- Dobles -----------------------------------------------------------------

type repo struct {
	items map[uuid.UUID]domain.Condominium
}

func (r *repo) Create(_ context.Context, c domain.Condominium) error {
	r.items[c.ID] = c
	return nil
}
func (r *repo) Get(_ context.Context, id uuid.UUID) (domain.Condominium, error) {
	c, ok := r.items[id]
	if !ok {
		return domain.Condominium{}, domain.ErrCondominiumNotFound
	}
	return c, nil
}
func (r *repo) GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Condominium, error) {
	return r.Get(ctx, id)
}
func (r *repo) ExistsSlug(_ context.Context, slug string) (bool, error) {
	for _, c := range r.items {
		if c.Slug == slug {
			return true, nil
		}
	}
	return false, nil
}
func (r *repo) Update(_ context.Context, c domain.Condominium) error {
	r.items[c.ID] = c
	return nil
}
func (r *repo) List(_ context.Context, customerID *uuid.UUID) ([]domain.Condominium, error) {
	var out []domain.Condominium
	for _, c := range r.items {
		if customerID == nil || c.CustomerID == *customerID {
			out = append(out, c)
		}
	}
	return out, nil
}

type tx struct{}

func (tx) InTransaction(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }

type auditLog struct{ entries []audit.Entry }

func (a *auditLog) Record(_ context.Context, e audit.Entry) error {
	a.entries = append(a.entries, e)
	return nil
}
func (a *auditLog) History(context.Context, string, string, pagination.Request) (pagination.Page[audit.Record], error) {
	return pagination.Page[audit.Record]{}, nil
}

type customers struct{ active map[uuid.UUID]bool }

func (c customers) RequireActive(_ context.Context, id uuid.UUID) (customerdomain.Customer, error) {
	if !c.active[id] {
		return customerdomain.Customer{}, customerdomain.ErrCustomerInactive
	}
	return customerdomain.Customer{ID: id, LegalName: "Junta Los Olivos"}, nil
}
func (c customers) FindByIDs(_ context.Context, ids []uuid.UUID) ([]customerdomain.Customer, error) {
	var out []customerdomain.Customer
	for _, id := range ids {
		out = append(out, customerdomain.Customer{ID: id, LegalName: "Junta Los Olivos"})
	}
	return out, nil
}

type moravia struct {
	remotes  map[string]domain.Remote
	created  []ports.CreateRequest
	fail     error
	suspends []string
	resets   []string
}

func (m *moravia) List(context.Context) ([]domain.Remote, error) {
	if m.fail != nil {
		return nil, m.fail
	}
	var out []domain.Remote
	for _, r := range m.remotes {
		out = append(out, r)
	}
	return out, nil
}
func (m *moravia) Get(_ context.Context, slug string) (domain.Remote, error) {
	r, ok := m.remotes[slug]
	if !ok {
		return domain.Remote{}, apperror.NotFound("MORAVIA_NOT_FOUND", "no existe")
	}
	return r, nil
}
func (m *moravia) Create(_ context.Context, req ports.CreateRequest) (ports.CreateResult, error) {
	if m.fail != nil {
		return ports.CreateResult{}, m.fail
	}
	m.created = append(m.created, req)
	r := domain.Remote{Slug: req.Slug, Name: req.Name, Status: domain.StatusActive}
	m.remotes[req.Slug] = r
	return ports.CreateResult{Remote: r, AdminAccess: domain.AdminAccess{
		Username: req.AdminUsername, ActivationCode: "ABC-123", ExpiresAt: time.Now().Add(72 * time.Hour),
	}}, nil
}
func (m *moravia) Suspend(_ context.Context, slug, reason string, _ domain.Actor) (domain.Remote, error) {
	m.suspends = append(m.suspends, slug+":"+reason)
	r := m.remotes[slug]
	r.Status = domain.StatusSuspended
	return r, nil
}
func (m *moravia) Reactivate(_ context.Context, slug, _ string, _ domain.Actor) (domain.Remote, error) {
	r := m.remotes[slug]
	r.Status = domain.StatusActive
	return r, nil
}
func (m *moravia) History(context.Context, string) ([]domain.StateChange, error) { return nil, nil }
func (m *moravia) ResetAdminAccess(_ context.Context, slug, username string, _ domain.Actor) (domain.AdminAccess, error) {
	m.resets = append(m.resets, slug+":"+username)
	return domain.AdminAccess{Username: username, ActivationCode: "NEW-456"}, nil
}

type verifier struct{}

func (verifier) Verify(_ context.Context, _ string, a domain.Addresses) []domain.Check {
	return []domain.Check{{Key: "admin", Address: a.Admin, OK: true}, {Key: "api", Address: a.API, OK: false}}
}

type env struct {
	svc      *application.Service
	repo     *repo
	audit    *auditLog
	moravia  *moravia
	customer uuid.UUID
}

func newEnv(t *testing.T) env {
	t.Helper()
	customer := uuid.New()
	e := env{
		repo: &repo{items: map[uuid.UUID]domain.Condominium{}}, audit: &auditLog{},
		moravia: &moravia{remotes: map[string]domain.Remote{}}, customer: customer,
	}
	e.svc = application.NewService(e.repo, tx{}, e.audit, customers{active: map[uuid.UUID]bool{customer: true}},
		e.moravia, verifier{}, domain.Setup{DomainBase: "odyssoft.com"})
	return e
}

func (e env) input() application.CreateInput {
	return application.CreateInput{
		CustomerID: e.customer, Slug: " LosOlivos ", Name: "Residencial Los Olivos", Plan: "pro",
		AdminUsername: "Admin", AdminFirstNames: "Rosa", AdminLastNames: "Quispe",
	}
}

func fieldsOf(err error) string {
	var e *apperror.Error
	if !errors.As(err, &e) {
		return ""
	}
	var out []string
	if fs, ok := e.Details().([]apperror.InvalidField); ok {
		for _, f := range fs {
			out = append(out, f.Field)
		}
	}
	return strings.Join(out, ",")
}

// --- Pruebas ----------------------------------------------------------------

func TestCreateProvisionsInMoraviaAndLinksToCustomer(t *testing.T) {
	e := newEnv(t)
	created, err := e.svc.Create(context.Background(), e.input())
	if err != nil {
		t.Fatal(err)
	}
	if created.Condominium.Slug != "losolivos" || created.Condominium.Plan != domain.PlanPro {
		t.Errorf("condominium = %+v", created.Condominium)
	}
	if created.AdminAccess.ActivationCode != "ABC-123" || created.AdminAccess.Username != "admin" {
		t.Errorf("admin access = %+v", created.AdminAccess)
	}
	want := domain.Addresses{Admin: "losolivos.odyssoft.com", Portal: "losolivos-portal.odyssoft.com", API: "losolivos-api.odyssoft.com"}
	if created.Addresses != want {
		t.Errorf("addresses = %+v, want %+v", created.Addresses, want)
	}
	if len(e.moravia.created) != 1 || e.moravia.created[0].AdminFirstNames != "Rosa" {
		t.Errorf("moravia calls = %+v", e.moravia.created)
	}
	if len(e.repo.items) != 1 || len(e.audit.entries) != 1 || e.audit.entries[0].Action != "create" {
		t.Errorf("local = %d items, %d audit entries", len(e.repo.items), len(e.audit.entries))
	}
}

func TestCreateValidatesBeforeCallingMoravia(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*application.CreateInput)
		field  string
	}{
		"slug con espacios": {func(in *application.CreateInput) { in.Slug = "los olivos" }, "slug"},
		"slug -api":         {func(in *application.CreateInput) { in.Slug = "olivos-api" }, "slug"},
		"slug -portal":      {func(in *application.CreateInput) { in.Slug = "olivos-portal" }, "slug"},
		"slug largo":        {func(in *application.CreateInput) { in.Slug = strings.Repeat("a", 57) }, "slug"},
		"plan":              {func(in *application.CreateInput) { in.Plan = "gold" }, "plan"},
		"nombre":            {func(in *application.CreateInput) { in.Name = " " }, "name"},
		"administrador":     {func(in *application.CreateInput) { in.AdminLastNames = "" }, "admin_last_names"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			in := e.input()
			tc.change(&in)
			_, err := e.svc.Create(context.Background(), in)
			if !strings.Contains(fieldsOf(err), tc.field) {
				t.Fatalf("err = %v (fields %q), want %s", err, fieldsOf(err), tc.field)
			}
			if len(e.moravia.created) != 0 {
				t.Error("must not call Moravia")
			}
		})
	}
}

func TestCreateRequiresActiveCustomerAndFreeSlug(t *testing.T) {
	e := newEnv(t)
	in := e.input()
	in.CustomerID = uuid.New()
	if _, err := e.svc.Create(context.Background(), in); !errors.Is(err, customerdomain.ErrCustomerInactive) {
		t.Fatalf("inactive customer: err = %v", err)
	}
	if _, err := e.svc.Create(context.Background(), e.input()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Create(context.Background(), e.input()); !errors.Is(err, domain.ErrCondominiumSlugExists) {
		t.Fatalf("repeated slug: err = %v", err)
	}
	if len(e.moravia.created) != 1 {
		t.Errorf("moravia calls = %d, want 1", len(e.moravia.created))
	}
}

func TestCreateFailingInMoraviaSavesNothing(t *testing.T) {
	e := newEnv(t)
	e.moravia.fail = apperror.Conflict("MORAVIA_CONFLICT", "Ya existe la base")
	if _, err := e.svc.Create(context.Background(), e.input()); err == nil {
		t.Fatal("want error")
	}
	if len(e.repo.items) != 0 || len(e.audit.entries) != 0 {
		t.Error("must not save locally")
	}
}

func TestWithoutMoraviaConfiguredOperationsAreUnavailable(t *testing.T) {
	e := newEnv(t)
	svc := application.NewService(e.repo, tx{}, e.audit, customers{}, nil, verifier{}, domain.Setup{DomainBase: "odyssoft.com"})
	if _, err := svc.Create(context.Background(), e.input()); !errors.Is(err, domain.ErrMoraviaNotConfigured) {
		t.Fatalf("err = %v", err)
	}
}

func TestListMergesMoraviaStateAndUnlinked(t *testing.T) {
	e := newEnv(t)
	created, _ := e.svc.Create(context.Background(), e.input())
	e.moravia.remotes["cedros"] = domain.Remote{Slug: "cedros", Name: "Los Cedros", Status: domain.StatusSuspended}

	all, err := e.svc.List(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("len = %d, want 2", len(all))
	}
	byslug := map[string]application.View{}
	for _, v := range all {
		byslug[v.Condominium.Slug] = v
	}
	if v := byslug["losolivos"]; v.Remote == nil || v.Remote.Status != domain.StatusActive || v.Condominium.ID != created.Condominium.ID {
		t.Errorf("linked = %+v", v)
	}
	if v := byslug["cedros"]; v.Condominium.ID != uuid.Nil || v.Remote.Status != domain.StatusSuspended {
		t.Errorf("unlinked = %+v", v)
	}

	mine, _ := e.svc.List(context.Background(), &e.customer)
	if len(mine) != 1 {
		t.Errorf("by customer: len = %d, want 1 (sin los no vinculados)", len(mine))
	}

	e.moravia.fail = errors.New("caído")
	offline, err := e.svc.List(context.Background(), nil)
	if err != nil || len(offline) != 1 || offline[0].Remote != nil {
		t.Errorf("Moravia caído: %+v, %v", offline, err)
	}
}

func TestLinkUnlinkedCondominium(t *testing.T) {
	e := newEnv(t)
	e.moravia.remotes["cedros"] = domain.Remote{Slug: "cedros", Name: "Los Cedros", Status: domain.StatusActive}
	v, err := e.svc.Link(context.Background(), application.LinkInput{CustomerID: e.customer, Slug: "cedros", Plan: "free"})
	if err != nil {
		t.Fatal(err)
	}
	if v.Condominium.Name != "Los Cedros" || v.Condominium.Plan != domain.PlanFree {
		t.Errorf("linked = %+v", v.Condominium)
	}
	if _, err := e.svc.Link(context.Background(), application.LinkInput{CustomerID: e.customer, Slug: "cedros", Plan: "free"}); !errors.Is(err, domain.ErrCondominiumLinked) {
		t.Errorf("again: err = %v", err)
	}
	if _, err := e.svc.Link(context.Background(), application.LinkInput{CustomerID: e.customer, Slug: "nada", Plan: "free"}); err == nil {
		t.Error("unknown slug: want error")
	}
}

func TestPlanSuspendAndAccess(t *testing.T) {
	e := newEnv(t)
	created, _ := e.svc.Create(context.Background(), e.input())
	id := created.Condominium.ID

	if v, err := e.svc.ChangePlan(context.Background(), id, "max"); err != nil || v.Condominium.Plan != domain.PlanMax {
		t.Fatalf("plan: %+v, %v", v.Condominium, err)
	}
	if _, err := e.svc.ChangePlan(context.Background(), id, "gold"); fieldsOf(err) != "plan" {
		t.Errorf("invalid plan: err = %v", err)
	}

	if _, err := e.svc.Suspend(context.Background(), id, " "); fieldsOf(err) != "reason" {
		t.Errorf("no reason: err = %v", err)
	}
	v, err := e.svc.Suspend(context.Background(), id, "Falta de pago")
	if err != nil || v.Remote.Status != domain.StatusSuspended || e.moravia.suspends[0] != "losolivos:Falta de pago" {
		t.Fatalf("suspend: %+v, %v", v.Remote, err)
	}

	access, err := e.svc.ResetAdminAccess(context.Background(), id, "")
	if err != nil || access.ActivationCode != "NEW-456" || e.moravia.resets[0] != "losolivos:admin" {
		t.Fatalf("reset: %+v, %v", access, err)
	}
	for _, entry := range e.audit.entries {
		if strings.Contains(fmt.Sprint(entry.Changes), "NEW-456") || strings.Contains(fmt.Sprint(entry.Changes), "ABC-123") {
			t.Error("the activation code must not be audited")
		}
	}
	last := e.audit.entries[len(e.audit.entries)-1]
	if last.Action != "admin_access_reset" {
		t.Errorf("last audit = %s", last.Action)
	}
}

func TestVerifyUsesTheCondominiumAddresses(t *testing.T) {
	e := newEnv(t)
	created, _ := e.svc.Create(context.Background(), e.input())
	checks, err := e.svc.Verify(context.Background(), created.Condominium.ID)
	if err != nil || len(checks) != 2 || checks[0].Address != "losolivos.odyssoft.com" || checks[1].Address != "losolivos-api.odyssoft.com" {
		t.Fatalf("checks = %+v, %v", checks, err)
	}
	if _, err := e.svc.Verify(context.Background(), uuid.New()); !errors.Is(err, domain.ErrCondominiumNotFound) {
		t.Errorf("unknown: err = %v", err)
	}
}
