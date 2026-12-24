// Package api expone condominium por HTTP (spec 019).
package api

import (
	"net/http"

	"moravia-control/internal/modules/condominium/application"
	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/pkg/pagination"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Handler atiende las rutas de condominium.
type Handler struct {
	service *application.Service
}

func NewHandler(service *application.Service) *Handler {
	return &Handler{service: service}
}

// Register monta las rutas en Authed (/api/v1, con sesión):
//
//	GET   /condominiums, /condominiums/setup, /condominiums/:id,
//	      /condominiums/:id/history, /condominiums/:id/state-history        condominiums.view
//	POST  /condominiums/:id/verify                                          condominiums.view
//	POST  /condominiums, /condominiums/link, PATCH /condominiums/:id,
//	      POST /condominiums/:id/suspend|reactivate|admin-access            condominiums.manage
func (h *Handler) Register(r server.Routes) {
	view := security.RequirePermission(domain.PermissionCondominiumsView)
	manage := security.RequirePermission(domain.PermissionCondominiumsManage)
	g := r.Authed.Group("/condominiums")
	g.GET("", view, h.list)
	g.POST("", manage, h.create)
	g.GET("/setup", view, h.setup)
	g.POST("/link", manage, h.link)
	g.GET("/:condominium_id", view, h.get)
	g.PATCH("/:condominium_id", manage, h.update)
	g.POST("/:condominium_id/suspend", manage, h.suspend)
	g.POST("/:condominium_id/reactivate", manage, h.reactivate)
	g.POST("/:condominium_id/admin-access", manage, h.adminAccess)
	g.POST("/:condominium_id/verify", view, h.verify)
	g.GET("/:condominium_id/history", view, h.history)
	g.GET("/:condominium_id/state-history", view, h.stateHistory)
}

func (h *Handler) list(c *gin.Context) {
	var req listCondominiumsRequest
	if !server.BindQuery(c, &req) {
		return
	}
	views, err := h.service.List(c.Request.Context(), req.CustomerID)
	if err != nil {
		_ = c.Error(err)
		return
	}
	names, err := h.names(c, views...)
	if err != nil {
		_ = c.Error(err)
		return
	}
	out := make([]condominiumResponse, len(views))
	for i, v := range views {
		out[i] = toCondominiumResponse(v, names)
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) create(c *gin.Context) {
	var req createCondominiumRequest
	if !server.BindJSON(c, &req) {
		return
	}
	created, err := h.service.Create(c.Request.Context(), req.toInput())
	if err != nil {
		_ = c.Error(err)
		return
	}
	view := application.View{Condominium: created.Condominium, Remote: &created.Remote, Addresses: created.Addresses}
	names, err := h.names(c, view)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, createdResponse{
		Condominium: toCondominiumResponse(view, names), AdminAccess: toAdminAccess(created.AdminAccess),
	})
}

func (h *Handler) setup(c *gin.Context) {
	s := h.service.Setup()
	c.JSON(http.StatusOK, setupResponse{
		DomainBase: s.DomainBase, ServerIP: s.ServerIP, VercelCNAME: s.VercelCNAME,
		AdminProject: s.AdminProject, PortalProject: s.PortalProject,
	})
}

func (h *Handler) link(c *gin.Context) {
	var req linkCondominiumRequest
	if !server.BindJSON(c, &req) {
		return
	}
	h.respond(c, http.StatusCreated)(h.service.Link(c.Request.Context(), application.LinkInput{
		CustomerID: req.CustomerID, Slug: req.Slug, Plan: req.Plan,
	}))
}

func (h *Handler) get(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	if !ok {
		return
	}
	h.respond(c, http.StatusOK)(h.service.Get(c.Request.Context(), id))
}

func (h *Handler) update(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	var req updateCondominiumRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	h.respond(c, http.StatusOK)(h.service.ChangePlan(c.Request.Context(), id, req.Plan))
}

func (h *Handler) suspend(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	var req reasonRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	h.respond(c, http.StatusOK)(h.service.Suspend(c.Request.Context(), id, req.Reason))
}

func (h *Handler) reactivate(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	var req reasonRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	h.respond(c, http.StatusOK)(h.service.Reactivate(c.Request.Context(), id, req.Reason))
}

func (h *Handler) adminAccess(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	var req adminAccessRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	access, err := h.service.ResetAdminAccess(c.Request.Context(), id, req.Username)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toAdminAccess(access))
}

func (h *Handler) verify(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	if !ok {
		return
	}
	checks, err := h.service.Verify(c.Request.Context(), id)
	if err != nil {
		_ = c.Error(err)
		return
	}
	out := verifyResponse{OK: true, Checks: make([]checkResponse, len(checks))}
	for i, ch := range checks {
		out.Checks[i] = checkResponse{Key: ch.Key, Address: ch.Address, OK: ch.OK, Detail: ch.Detail}
		out.OK = out.OK && ch.OK
	}
	c.JSON(http.StatusOK, out)
}

func (h *Handler) history(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	var req pagination.Request
	if !ok || !server.BindQuery(c, &req) {
		return
	}
	page, err := h.service.History(c.Request.Context(), id, req)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, pagination.Map(page, audit.ToView))
}

func (h *Handler) stateHistory(c *gin.Context) {
	id, ok := server.PathUUID(c, "condominium_id")
	if !ok {
		return
	}
	changes, err := h.service.StateHistory(c.Request.Context(), id)
	if err != nil {
		_ = c.Error(err)
		return
	}
	out := make([]stateChangeResponse, len(changes))
	for i, ch := range changes {
		out[i] = stateChangeResponse{Action: ch.Action, Reason: ch.Reason, ActorName: ch.ActorName, At: ch.At}
	}
	c.JSON(http.StatusOK, out)
}

// respond responde con el condominio o registra el error.
func (h *Handler) respond(c *gin.Context, status int) func(application.View, error) {
	return func(v application.View, err error) {
		if err != nil {
			_ = c.Error(err)
			return
		}
		names, err := h.names(c, v)
		if err != nil {
			_ = c.Error(err)
			return
		}
		c.JSON(status, toCondominiumResponse(v, names))
	}
}

func (h *Handler) names(c *gin.Context, views ...application.View) (map[uuid.UUID]string, error) {
	ids := make([]uuid.UUID, 0, len(views))
	for _, v := range views {
		if v.Condominium.CustomerID != uuid.Nil {
			ids = append(ids, v.Condominium.CustomerID)
		}
	}
	return h.service.CustomerNames(c.Request.Context(), ids)
}
