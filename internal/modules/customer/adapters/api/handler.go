// Package api expone customer por HTTP: el alta, la edición, la activación y
// la consulta de los clientes.
package api

import (
	"net/http"

	"moravia-control/internal/modules/customer/application"
	"moravia-control/internal/modules/customer/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/pkg/pagination"

	"github.com/gin-gonic/gin"
)

// Handler atiende las rutas de customer.
type Handler struct {
	service *application.Service
}

func NewHandler(service *application.Service) *Handler {
	return &Handler{service: service}
}

// Register monta las rutas de customer en Authed (/api/v1, con sesión):
//
//	GET   /customers, /customers/:customer_id, /customers/:customer_id/history   customers.view
//	POST  /customers, PATCH /customers/:customer_id[/status]                     customers.manage
//
// Los clientes no se borran: se desactivan.
func (h *Handler) Register(r server.Routes) {
	view, manage := security.RequirePermission(domain.PermissionCustomersView), security.RequirePermission(domain.PermissionCustomersManage)
	customers := r.Authed.Group("/customers")
	customers.GET("", view, h.list)
	customers.POST("", manage, h.create)
	customers.GET("/:customer_id", view, h.get)
	customers.PATCH("/:customer_id", manage, h.update)
	customers.PATCH("/:customer_id/status", manage, h.changeStatus)
	customers.GET("/:customer_id/history", view, h.history)
}

func (h *Handler) list(c *gin.Context) {
	var req listCustomersRequest
	if !server.BindQuery(c, &req) {
		return
	}
	page, err := h.service.List(c.Request.Context(), req.filter(), req.Request)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, pagination.Map(page, toCustomerResponse))
}

func (h *Handler) create(c *gin.Context) {
	var req createCustomerRequest
	if !server.BindJSON(c, &req) {
		return
	}
	customer, err := h.service.Create(c.Request.Context(), req.toInput())
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, toCustomerResponse(customer))
}

func (h *Handler) get(c *gin.Context) {
	id, ok := server.PathUUID(c, "customer_id")
	if !ok {
		return
	}
	respondCustomer(c)(h.service.Get(c.Request.Context(), id))
}

func (h *Handler) update(c *gin.Context) {
	id, ok := server.PathUUID(c, "customer_id")
	var req updateCustomerRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	respondCustomer(c)(h.service.Update(c.Request.Context(), id, req.toInput()))
}

func (h *Handler) changeStatus(c *gin.Context) {
	id, ok := server.PathUUID(c, "customer_id")
	var req changeStatusRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	respondCustomer(c)(h.service.ChangeStatus(c.Request.Context(), id, *req.IsActive))
}

func (h *Handler) history(c *gin.Context) {
	id, ok := server.PathUUID(c, "customer_id")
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

// respondCustomer responde 200 con el cliente o registra el error.
func respondCustomer(c *gin.Context) func(domain.Customer, error) {
	return func(customer domain.Customer, err error) {
		if err != nil {
			_ = c.Error(err)
			return
		}
		c.JSON(http.StatusOK, toCustomerResponse(customer))
	}
}
