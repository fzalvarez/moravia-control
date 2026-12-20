// Package persistence guarda los clientes en la tabla customer.
package persistence

import (
	"context"
	"errors"
	"strings"
	"time"

	"moravia-control/internal/modules/customer/domain"
	"moravia-control/internal/modules/customer/ports"
	"moravia-control/internal/platform/database"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var _ ports.Repository = (*Repository)(nil)

// customerSort son los campos por los que se puede ordenar el listado.
var customerSort = database.Sortable{
	Columns: map[string]string{
		"legal_name": "legal_name",
		"tax_id":     "tax_id",
		"is_active":  "is_active",
		"created_at": "created_at",
	},
	Default: "id",
}

// likeEscaper escapa los comodines de LIKE en el texto que busca el usuario.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// Repository guarda los clientes.
type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(ctx context.Context, c domain.Customer) error {
	m := toModel(c)
	if err := database.Conn(ctx, r.db).Create(&m).Error; err != nil {
		return translateError(err, "create customer")
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (domain.Customer, error) {
	return r.find(ctx, id, false)
}

func (r *Repository) GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Customer, error) {
	return r.find(ctx, id, true)
}

// Update guarda los campos que pueden cambiar: no toca id, country_code ni
// created_at.
func (r *Repository) Update(ctx context.Context, c domain.Customer) error {
	m := toModel(c)
	result := database.Conn(ctx, r.db).
		Select("*").Omit("id", "country_code", "created_at").
		Updates(&m)
	if result.Error != nil {
		return translateError(result.Error, "update customer")
	}
	if result.RowsAffected == 0 {
		return domain.ErrCustomerNotFound.WithData("customer_id", c.ID)
	}
	return nil
}

func (r *Repository) List(ctx context.Context, filter domain.Filter, req pagination.Request) (pagination.Page[domain.Customer], error) {
	query := database.Conn(ctx, r.db).Model(&customerModel{})
	if filter.IsActive != nil {
		query = query.Where("is_active = ?", *filter.IsActive)
	}
	if filter.Query != "" {
		pattern := "%" + likeEscaper.Replace(filter.Query) + "%"
		query = query.Where("(tax_id ILIKE ? OR legal_name ILIKE ? OR trade_name ILIKE ?)", pattern, pattern, pattern)
	}
	page, err := database.FindPage[customerModel](query, req, customerSort)
	if err != nil {
		return pagination.Page[domain.Customer]{}, err
	}
	return pagination.Map(page, customerModel.toDomain), nil
}

func (r *Repository) FindByIDs(ctx context.Context, ids []uuid.UUID) ([]domain.Customer, error) {
	var models []customerModel
	if err := database.Conn(ctx, r.db).Where("id IN ?", ids).Find(&models).Error; err != nil {
		return nil, database.TranslateError(err, "find customers")
	}
	customers := make([]domain.Customer, len(models))
	for i, m := range models {
		customers[i] = m.toDomain()
	}
	return customers, nil
}

func (r *Repository) CountActive(ctx context.Context, except []uuid.UUID) (int64, error) {
	query := database.Conn(ctx, r.db).Model(&customerModel{}).Where("is_active")
	if len(except) > 0 {
		query = query.Where("id NOT IN ?", except)
	}
	var count int64
	if err := query.Count(&count).Error; err != nil {
		return 0, database.TranslateError(err, "count active customers")
	}
	return count, nil
}

func (r *Repository) find(ctx context.Context, id uuid.UUID, lock bool) (domain.Customer, error) {
	query := database.Conn(ctx, r.db).Where("id = ?", id)
	if lock {
		query = query.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate})
	}
	var m customerModel
	err := query.Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Customer{}, domain.ErrCustomerNotFound.WithData("customer_id", id)
	}
	if err != nil {
		return domain.Customer{}, database.TranslateError(err, "find customer")
	}
	return m.toDomain(), nil
}

// translateError convierte el RUC repetido en un error del módulo.
func translateError(err error, operation string) error {
	if database.ViolatedConstraint(err) == "uq_customer_tax_id" {
		return domain.ErrCustomerTaxIDExists.Wrap(err)
	}
	return database.TranslateError(err, operation)
}

type customerModel struct {
	ID           uuid.UUID `gorm:"primaryKey"`
	CountryCode  string
	TaxID        string
	LegalName    string
	TradeName    string
	ContactName  string
	ContactEmail string
	ContactPhone string
	Notes        string
	IsActive     bool
	CreatedAt    time.Time `gorm:"autoCreateTime:false"` // las fechas las pone el caso de uso
	UpdatedAt    time.Time `gorm:"autoUpdateTime:false"`
}

func (customerModel) TableName() string { return "customer" }

func toModel(c domain.Customer) customerModel {
	return customerModel{
		ID: c.ID, CountryCode: c.CountryCode, TaxID: c.TaxID, LegalName: c.LegalName, TradeName: c.TradeName,
		ContactName: c.ContactName, ContactEmail: c.ContactEmail, ContactPhone: c.ContactPhone, Notes: c.Notes,
		IsActive: c.IsActive, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func (m customerModel) toDomain() domain.Customer {
	return domain.Customer{
		ID: m.ID, CountryCode: m.CountryCode, TaxID: m.TaxID, LegalName: m.LegalName, TradeName: m.TradeName,
		ContactName: m.ContactName, ContactEmail: m.ContactEmail, ContactPhone: m.ContactPhone, Notes: m.Notes,
		IsActive: m.IsActive, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
