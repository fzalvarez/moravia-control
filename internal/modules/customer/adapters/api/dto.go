package api

import (
	"time"

	"moravia-control/internal/modules/customer/application"
	"moravia-control/internal/modules/customer/domain"
	"moravia-control/pkg/pagination"
)

// Peticiones. Validan el formato; el dígito verificador del RUC y los textos
// vacíos los revisa el caso de uso.

type createCustomerRequest struct {
	TaxID        string `json:"tax_id" binding:"required,max=20"`
	LegalName    string `json:"legal_name" binding:"required,max=200"`
	TradeName    string `json:"trade_name" binding:"max=200"`
	ContactName  string `json:"contact_name" binding:"required,max=200"`
	ContactEmail string `json:"contact_email" binding:"required,email,max=254"`
	ContactPhone string `json:"contact_phone" binding:"required,startswith=+,e164"`
	Notes        string `json:"notes" binding:"max=1000"`
}

// updateCustomerRequest es un PATCH: solo cambia lo que se envía. trade_name y
// notes aceptan "" para quitarlos.
type updateCustomerRequest struct {
	TaxID        *string `json:"tax_id" binding:"omitnil,min=1,max=20"`
	LegalName    *string `json:"legal_name" binding:"omitnil,min=1,max=200"`
	TradeName    *string `json:"trade_name" binding:"omitnil,max=200"`
	ContactName  *string `json:"contact_name" binding:"omitnil,min=1,max=200"`
	ContactEmail *string `json:"contact_email" binding:"omitnil,email,max=254"`
	ContactPhone *string `json:"contact_phone" binding:"omitnil,startswith=+,e164"`
	Notes        *string `json:"notes" binding:"omitnil,max=1000"`
}

type changeStatusRequest struct {
	IsActive *bool `json:"is_active" binding:"required"`
}

// listCustomersRequest son los parámetros del listado:
// ?page=1&limit=20&sort=legal_name&is_active=true&q=andinos
type listCustomersRequest struct {
	pagination.Request
	IsActive *bool  `form:"is_active"`
	Q        string `form:"q" binding:"max=100"`
}

func (r createCustomerRequest) toInput() application.CustomerInput {
	return application.CustomerInput{
		TaxID: r.TaxID, LegalName: r.LegalName, TradeName: r.TradeName, ContactName: r.ContactName,
		ContactEmail: r.ContactEmail, ContactPhone: r.ContactPhone, Notes: r.Notes,
	}
}

func (r updateCustomerRequest) toInput() application.CustomerChanges {
	return application.CustomerChanges{
		TaxID: r.TaxID, LegalName: r.LegalName, TradeName: r.TradeName, ContactName: r.ContactName,
		ContactEmail: r.ContactEmail, ContactPhone: r.ContactPhone, Notes: r.Notes,
	}
}

func (r listCustomersRequest) filter() domain.Filter {
	return domain.Filter{IsActive: r.IsActive, Query: r.Q}
}

// Respuestas.

type customerResponse struct {
	ID           string    `json:"id"`
	CountryCode  string    `json:"country_code"`
	TaxID        string    `json:"tax_id"`
	LegalName    string    `json:"legal_name"`
	TradeName    string    `json:"trade_name"`
	ContactName  string    `json:"contact_name"`
	ContactEmail string    `json:"contact_email"`
	ContactPhone string    `json:"contact_phone"`
	Notes        string    `json:"notes"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func toCustomerResponse(c domain.Customer) customerResponse {
	return customerResponse{
		ID: c.ID.String(), CountryCode: c.CountryCode, TaxID: c.TaxID, LegalName: c.LegalName, TradeName: c.TradeName,
		ContactName: c.ContactName, ContactEmail: c.ContactEmail, ContactPhone: c.ContactPhone, Notes: c.Notes,
		IsActive: c.IsActive, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}
