package api

import (
	"time"

	"moravia-control/internal/modules/condominium/application"
	"moravia-control/internal/modules/condominium/domain"

	"github.com/google/uuid"
)

// Peticiones. Validan el formato; las reglas de la dirección y del cliente
// las revisa el caso de uso, y las reservadas, Moravia.

type createCondominiumRequest struct {
	CustomerID      uuid.UUID `json:"customer_id" binding:"required"`
	Slug            string    `json:"slug" binding:"required,max=63"`
	Name            string    `json:"name" binding:"required,max=120"`
	Plan            string    `json:"plan" binding:"required,oneof=free pro max"`
	AdminUsername   string    `json:"admin_username" binding:"required,max=50"`
	AdminFirstNames string    `json:"admin_first_names" binding:"required,max=120"`
	AdminLastNames  string    `json:"admin_last_names" binding:"required,max=120"`
	DatosPeruAPIKey string    `json:"datosperu_api_key" binding:"max=500"`
	DeepSeekAPIKey  string    `json:"deepseek_api_key" binding:"max=500"`
}

func (r createCondominiumRequest) toInput() application.CreateInput {
	return application.CreateInput{
		CustomerID: r.CustomerID, Slug: r.Slug, Name: r.Name, Plan: r.Plan, AdminUsername: r.AdminUsername,
		AdminFirstNames: r.AdminFirstNames, AdminLastNames: r.AdminLastNames,
		DatosPeruAPIKey: r.DatosPeruAPIKey, DeepSeekAPIKey: r.DeepSeekAPIKey,
	}
}

type linkCondominiumRequest struct {
	CustomerID uuid.UUID `json:"customer_id" binding:"required"`
	Slug       string    `json:"slug" binding:"required,max=63"`
	Plan       string    `json:"plan" binding:"required,oneof=free pro max"`
}

type updateCondominiumRequest struct {
	Plan string `json:"plan" binding:"required,oneof=free pro max"`
}

type reasonRequest struct {
	Reason string `json:"reason" binding:"required,max=500"`
}

type adminAccessRequest struct {
	Username string `json:"username" binding:"max=50"`
}

type listCondominiumsRequest struct {
	CustomerID *uuid.UUID `form:"customer_id"`
}

// Respuestas.

type addressesResponse struct {
	Admin  string `json:"admin"`
	Portal string `json:"portal"`
	API    string `json:"api"`
}

type suspensionResponse struct {
	Reason    string    `json:"reason"`
	ActorName string    `json:"actor_name"`
	Since     time.Time `json:"since"`
}

type moraviaResponse struct {
	Status            string              `json:"status"` // activo | suspendido
	Departments       *int                `json:"departments"`
	DatabaseAvailable bool                `json:"database_available"`
	Suspension        *suspensionResponse `json:"suspension"`
}

type condominiumResponse struct {
	ID            *string           `json:"id"` // null: existe en Moravia sin vínculo con un cliente
	CustomerID    *string           `json:"customer_id"`
	CustomerName  string            `json:"customer_name"`
	Slug          string            `json:"slug"`
	Name          string            `json:"name"`
	Plan          string            `json:"plan"`
	AdminUsername string            `json:"admin_username"`
	Addresses     addressesResponse `json:"addresses"`
	// Moravia es null si Moravia no respondió (o no existe allí).
	Moravia   *moraviaResponse `json:"moravia"`
	CreatedAt time.Time        `json:"created_at"`
}

func toAddresses(a domain.Addresses) addressesResponse {
	return addressesResponse{Admin: a.Admin, Portal: a.Portal, API: a.API}
}

func toMoravia(r *domain.Remote) *moraviaResponse {
	if r == nil {
		return nil
	}
	m := &moraviaResponse{Status: r.Status, Departments: r.Departments, DatabaseAvailable: r.DatabaseAvailable}
	if r.Suspension != nil {
		m.Suspension = &suspensionResponse{Reason: r.Suspension.Reason, ActorName: r.Suspension.ActorName, Since: r.Suspension.Since}
	}
	return m
}

func toCondominiumResponse(v application.View, customerNames map[uuid.UUID]string) condominiumResponse {
	c := v.Condominium
	res := condominiumResponse{
		Slug: c.Slug, Name: c.Name, Plan: string(c.Plan), AdminUsername: c.AdminUsername,
		Addresses: toAddresses(v.Addresses), Moravia: toMoravia(v.Remote), CreatedAt: c.CreatedAt,
	}
	if c.ID != uuid.Nil {
		id, customer := c.ID.String(), c.CustomerID.String()
		res.ID, res.CustomerID = &id, &customer
		res.CustomerName = customerNames[c.CustomerID]
	}
	return res
}

type adminAccessResponse struct {
	Username       string    `json:"username"`
	ActivationCode string    `json:"activation_code"`
	ExpiresAt      time.Time `json:"expires_at"`
}

func toAdminAccess(a domain.AdminAccess) adminAccessResponse {
	return adminAccessResponse{Username: a.Username, ActivationCode: a.ActivationCode, ExpiresAt: a.ExpiresAt}
}

type createdResponse struct {
	Condominium condominiumResponse `json:"condominium"`
	AdminAccess adminAccessResponse `json:"admin_access"`
}

type setupResponse struct {
	DomainBase    string `json:"domain_base"`
	ServerIP      string `json:"server_ip"`
	VercelCNAME   string `json:"vercel_cname"`
	AdminProject  string `json:"admin_project"`
	PortalProject string `json:"portal_project"`
}

type stateChangeResponse struct {
	Action    string    `json:"action"` // suspender | reactivar
	Reason    string    `json:"reason"`
	ActorName string    `json:"actor_name"`
	At        time.Time `json:"at"`
}

type checkResponse struct {
	Key     string `json:"key"`
	Address string `json:"address"`
	OK      bool   `json:"ok"`
	Detail  string `json:"detail"`
}

type verifyResponse struct {
	OK     bool            `json:"ok"`
	Checks []checkResponse `json:"checks"`
}
