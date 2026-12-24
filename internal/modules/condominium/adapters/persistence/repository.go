// Package persistence guarda los condominios en la tabla condominium.
package persistence

import (
	"context"
	"errors"
	"time"

	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/condominium/ports"
	"moravia-control/internal/platform/database"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var _ ports.Repository = (*Repository)(nil)

// Repository guarda los condominios.
type Repository struct {
	db *gorm.DB
}

func NewRepository(db *gorm.DB) *Repository {
	return &Repository{db: db}
}

func (r *Repository) Create(ctx context.Context, c domain.Condominium) error {
	m := toModel(c)
	if err := database.Conn(ctx, r.db).Create(&m).Error; err != nil {
		return translateError(err, "create condominium")
	}
	return nil
}

func (r *Repository) Get(ctx context.Context, id uuid.UUID) (domain.Condominium, error) {
	return r.find(ctx, id, false)
}

func (r *Repository) GetForUpdate(ctx context.Context, id uuid.UUID) (domain.Condominium, error) {
	return r.find(ctx, id, true)
}

func (r *Repository) ExistsSlug(ctx context.Context, slug string) (bool, error) {
	var count int64
	if err := database.Conn(ctx, r.db).Model(&condominiumModel{}).Where("slug = ?", slug).Count(&count).Error; err != nil {
		return false, database.TranslateError(err, "check condominium slug")
	}
	return count > 0, nil
}

// Update guarda lo que puede cambiar: no toca id, customer_id, slug ni created_at.
func (r *Repository) Update(ctx context.Context, c domain.Condominium) error {
	m := toModel(c)
	result := database.Conn(ctx, r.db).
		Select("*").Omit("id", "customer_id", "slug", "created_at").
		Updates(&m)
	if result.Error != nil {
		return translateError(result.Error, "update condominium")
	}
	if result.RowsAffected == 0 {
		return domain.ErrCondominiumNotFound.WithData("condominium_id", c.ID)
	}
	return nil
}

func (r *Repository) List(ctx context.Context, customerID *uuid.UUID) ([]domain.Condominium, error) {
	query := database.Conn(ctx, r.db).Order("name, slug")
	if customerID != nil {
		query = query.Where("customer_id = ?", *customerID)
	}
	var models []condominiumModel
	if err := query.Find(&models).Error; err != nil {
		return nil, database.TranslateError(err, "list condominiums")
	}
	list := make([]domain.Condominium, len(models))
	for i, m := range models {
		list[i] = m.toDomain()
	}
	return list, nil
}

func (r *Repository) find(ctx context.Context, id uuid.UUID, lock bool) (domain.Condominium, error) {
	query := database.Conn(ctx, r.db).Where("id = ?", id)
	if lock {
		query = query.Clauses(clause.Locking{Strength: clause.LockingStrengthUpdate})
	}
	var m condominiumModel
	err := query.Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.Condominium{}, domain.ErrCondominiumNotFound.WithData("condominium_id", id)
	}
	if err != nil {
		return domain.Condominium{}, database.TranslateError(err, "find condominium")
	}
	return m.toDomain(), nil
}

// translateError convierte el slug repetido en un error del módulo.
func translateError(err error, operation string) error {
	if database.ViolatedConstraint(err) == "uq_condominium_slug" {
		return domain.ErrCondominiumSlugExists.Wrap(err)
	}
	return database.TranslateError(err, operation)
}

type condominiumModel struct {
	ID            uuid.UUID `gorm:"primaryKey"`
	CustomerID    uuid.UUID
	Slug          string
	Name          string
	Plan          string
	AdminUsername string
	CreatedAt     time.Time `gorm:"autoCreateTime:false"`
	UpdatedAt     time.Time `gorm:"autoUpdateTime:false"`
}

func (condominiumModel) TableName() string { return "condominium" }

func toModel(c domain.Condominium) condominiumModel {
	return condominiumModel{
		ID: c.ID, CustomerID: c.CustomerID, Slug: c.Slug, Name: c.Name, Plan: string(c.Plan),
		AdminUsername: c.AdminUsername, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}

func (m condominiumModel) toDomain() domain.Condominium {
	return domain.Condominium{
		ID: m.ID, CustomerID: m.CustomerID, Slug: m.Slug, Name: m.Name, Plan: domain.Plan(m.Plan),
		AdminUsername: m.AdminUsername, CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
}
