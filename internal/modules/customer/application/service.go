// Package application contiene los casos de uso de customer: el alta, la
// edición y la activación de los clientes, y lo que consultan otros módulos.
package application

import (
	"context"
	"slices"
	"strings"

	"moravia-control/internal/modules/customer/domain"
	"moravia-control/internal/modules/customer/ports"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/database"
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// Entidad y acciones del historial (customer_audit).
const (
	entityCustomer = "customer"

	actionCreate       = "create"
	actionUpdate       = "update"
	actionStatusChange = "status_change"
)

// Service reúne los casos de uso de customer. Cada cambio se registra en el
// historial dentro de la misma transacción.
type Service struct {
	customers ports.Repository
	tx        ports.Transactor
	audit     ports.AuditLog
}

func NewService(customers ports.Repository, tx ports.Transactor, auditLog ports.AuditLog) *Service {
	return &Service{customers: customers, tx: tx, audit: auditLog}
}

// CustomerInput son los datos del alta de un cliente.
type CustomerInput struct {
	TaxID        string
	LegalName    string
	TradeName    string
	ContactName  string
	ContactEmail string
	ContactPhone string
	Notes        string
}

// CustomerChanges son los datos de un cliente que cambian; los nil quedan
// igual.
type CustomerChanges struct {
	TaxID        *string
	LegalName    *string
	TradeName    *string
	ContactName  *string
	ContactEmail *string
	ContactPhone *string
	Notes        *string
}

// Create da de alta un cliente activo del Perú. El RUC se valida con su
// dígito verificador y no se repite.
func (s *Service) Create(ctx context.Context, in CustomerInput) (domain.Customer, error) {
	c := domain.Customer{
		CountryCode:  domain.CountryPeru,
		TaxID:        strings.TrimSpace(in.TaxID),
		LegalName:    strings.TrimSpace(in.LegalName),
		TradeName:    strings.TrimSpace(in.TradeName),
		ContactName:  strings.TrimSpace(in.ContactName),
		ContactEmail: strings.TrimSpace(in.ContactEmail),
		ContactPhone: strings.TrimSpace(in.ContactPhone),
		Notes:        strings.TrimSpace(in.Notes),
		IsActive:     true,
	}
	if err := check(c); err != nil {
		return domain.Customer{}, err
	}
	var err error
	if c.ID, err = uuid.NewV7(); err != nil {
		return domain.Customer{}, apperror.Internal("generate customer id", err)
	}
	c.CreatedAt = database.Now()
	c.UpdatedAt = c.CreatedAt

	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		if err := s.customers.Create(ctx, c); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityCustomer, EntityID: c.ID.String(), Action: actionCreate, Changes: customerFields(c),
		})
	})
	if err != nil {
		return domain.Customer{}, err
	}
	return c, nil
}

// Update cambia los datos enviados, con las mismas reglas del alta. El RUC se
// puede corregir.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in CustomerChanges) (domain.Customer, error) {
	var c domain.Customer
	err := s.tx.InTransaction(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.customers.GetForUpdate(ctx, id); err != nil {
			return err
		}
		before := customerFields(c)
		for _, change := range []struct {
			value  *string
			target *string
		}{
			{in.TaxID, &c.TaxID}, {in.LegalName, &c.LegalName}, {in.TradeName, &c.TradeName},
			{in.ContactName, &c.ContactName}, {in.ContactEmail, &c.ContactEmail},
			{in.ContactPhone, &c.ContactPhone}, {in.Notes, &c.Notes},
		} {
			if change.value != nil {
				*change.target = strings.TrimSpace(*change.value)
			}
		}
		if err := check(c); err != nil {
			return err
		}
		changes := audit.Diff(before, customerFields(c))
		if len(changes) == 0 {
			return nil
		}
		c.UpdatedAt = database.Now()
		if err := s.customers.Update(ctx, c); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityCustomer, EntityID: c.ID.String(), Action: actionUpdate, Changes: changes,
		})
	})
	if err != nil {
		return domain.Customer{}, err
	}
	return c, nil
}

// ChangeStatus activa o desactiva un cliente. Desactivarlo no toca sus
// instancias: solo impide crearle instancias y contratos nuevos.
func (s *Service) ChangeStatus(ctx context.Context, id uuid.UUID, active bool) (domain.Customer, error) {
	var c domain.Customer
	err := s.tx.InTransaction(ctx, func(ctx context.Context) error {
		var err error
		if c, err = s.customers.GetForUpdate(ctx, id); err != nil {
			return err
		}
		if c.IsActive == active {
			return nil
		}
		c.IsActive, c.UpdatedAt = active, database.Now()
		if err := s.customers.Update(ctx, c); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityCustomer, EntityID: c.ID.String(), Action: actionStatusChange,
			Changes: map[string]audit.Change{"is_active": {From: !active, To: active}},
		})
	})
	if err != nil {
		return domain.Customer{}, err
	}
	return c, nil
}

// Get devuelve un cliente.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (domain.Customer, error) {
	return s.customers.Get(ctx, id)
}

// List devuelve una página de clientes.
func (s *Service) List(ctx context.Context, filter domain.Filter, req pagination.Request) (pagination.Page[domain.Customer], error) {
	return s.customers.List(ctx, filter, req)
}

// History devuelve una página del historial del cliente, de lo más nuevo a lo
// más viejo.
func (s *Service) History(ctx context.Context, id uuid.UUID, req pagination.Request) (pagination.Page[audit.Record], error) {
	if _, err := s.customers.Get(ctx, id); err != nil {
		return pagination.Page[audit.Record]{}, err
	}
	return s.audit.History(ctx, entityCustomer, id.String(), req)
}

// RequireActive devuelve el cliente si existe y está activo. Lo usan las
// instancias antes de crearle una o cambiar su contrato.
func (s *Service) RequireActive(ctx context.Context, id uuid.UUID) (domain.Customer, error) {
	c, err := s.customers.Get(ctx, id)
	if err != nil {
		return domain.Customer{}, err
	}
	if !c.IsActive {
		return domain.Customer{}, domain.ErrCustomerInactive.WithData("customer_id", id)
	}
	return c, nil
}

// FindByIDs devuelve los clientes pedidos que existan. Lo usan los listados
// de instancias y contratos para mostrar el cliente de cada fila.
func (s *Service) FindByIDs(ctx context.Context, ids []uuid.UUID) ([]domain.Customer, error) {
	if len(ids) == 0 {
		return []domain.Customer{}, nil
	}
	return s.customers.FindByIDs(ctx, ids)
}

// CountActive cuenta los clientes activos, sin contar los de except. Lo usa el
// resumen de instance.
func (s *Service) CountActive(ctx context.Context, except []uuid.UUID) (int64, error) {
	return s.customers.CountActive(ctx, except)
}

// check revisa un cliente completo y devuelve todos los campos que fallan.
func check(c domain.Customer) error {
	var invalid []apperror.InvalidField
	for _, f := range []struct{ field, value string }{
		{"legal_name", c.LegalName}, {"contact_name", c.ContactName},
		{"contact_email", c.ContactEmail}, {"contact_phone", c.ContactPhone},
	} {
		if f.value == "" {
			invalid = append(invalid, apperror.InvalidField{Field: f.field, Rule: "required"})
		}
	}
	if !ValidRUC(c.TaxID) {
		invalid = append(invalid, apperror.InvalidField{Field: "tax_id", Rule: "tax_id"})
	}
	if len(invalid) > 0 {
		return apperror.Validation(invalid...)
	}
	return nil
}

// rucPrefixes son los tipos de contribuyente válidos de un RUC: 10 persona
// natural, 20 persona jurídica, y 15, 16 y 17 para otros casos de SUNAT.
var rucPrefixes = []string{"10", "15", "16", "17", "20"}

// rucWeights son los pesos del dígito verificador del RUC (módulo 11).
var rucWeights = [10]int{5, 4, 3, 2, 7, 6, 5, 4, 3, 2}

// ValidRUC valida un RUC: 11 dígitos, un prefijo de rucPrefixes y el dígito
// verificador de SUNAT. No consulta si el RUC existe.
func ValidRUC(taxID string) bool {
	if len(taxID) != 11 || !slices.Contains(rucPrefixes, taxID[:2]) {
		return false
	}
	sum := 0
	for i := range taxID {
		if taxID[i] < '0' || taxID[i] > '9' {
			return false
		}
		if i < len(rucWeights) {
			sum += int(taxID[i]-'0') * rucWeights[i]
		}
	}
	check := 11 - sum%11
	switch check {
	case 10:
		check = 0
	case 11:
		check = 1
	}
	return int(taxID[10]-'0') == check
}

// customerFields son los datos del cliente que se comparan en el historial.
func customerFields(c domain.Customer) map[string]any {
	return map[string]any{
		"country_code":  c.CountryCode,
		"tax_id":        c.TaxID,
		"legal_name":    c.LegalName,
		"trade_name":    c.TradeName,
		"contact_name":  c.ContactName,
		"contact_email": c.ContactEmail,
		"contact_phone": c.ContactPhone,
		"notes":         c.Notes,
	}
}
