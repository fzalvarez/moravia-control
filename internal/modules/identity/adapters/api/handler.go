// Package api expone identity por HTTP: el inicio de sesión (público), el
// perfil del usuario autenticado y la gestión de usuarios y roles del personal
// interno (con permiso).
package api

import (
	"net/http"
	"time"

	"moravia-control/internal/modules/identity/application"
	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/gin-gonic/gin"
)

// La cookie del refresh token. HttpOnly: el JavaScript del front no la lee, así
// un XSS no se lleva la credencial que dura días. SameSite=Strict y Path
// /api/v1/auth: el navegador solo la envía al renovar y al cerrar sesión, y
// nunca desde otro sitio. El nombre lleva la aplicación porque las cookies no
// distinguen puertos: en desarrollo moravia-control y moravia-backend
// comparten localhost.
const (
	refreshCookieName = "moravia_control_refresh_token"
	refreshCookiePath = "/api/v1/auth"
)

// Handler atiende las rutas de identity.
type Handler struct {
	service       *application.Service
	loginLimit    server.Limit // intentos de login por IP (AUTH_LOGIN_RATE_LIMIT)
	secureCookies bool         // la cookie del refresh token solo viaja por HTTPS
}

func NewHandler(service *application.Service, auth security.Config) *Handler {
	return &Handler{service: service, loginLimit: auth.LoginRateLimit, secureCookies: auth.SecureCookies}
}

// Register monta las rutas de identity.
//
// Public (/api/v1, sin sesión):
//
//	POST  /auth/login       {"username", "password"}; AUTH_LOGIN_RATE_LIMIT por IP
//	POST  /auth/refresh     lee y rota la cookie del refresh token
//	POST  /auth/logout      cierra la sesión de la cookie y la borra
//
// Authed (/api/v1, con sesión):
//
//	GET   /me               perfil, rol y permisos
//	PATCH /me/password      {"current_password", "new_password"}
//
//	GET   /permissions                                       roles.view
//	GET   /roles, /roles/:role_id, /roles/:role_id/history   roles.view
//	POST  /roles, PATCH /roles/:role_id, PATCH /roles/:role_id/status   roles.manage
//	GET   /users, /users/:user_id, /users/:user_id/history   users.view
//	POST  /users, PATCH /users/:user_id, PATCH /users/:user_id/status,
//	POST  /users/:user_id/password-reset                     users.manage
//
// Las rutas /me no piden permisos: las usa también quien debe cambiar su
// contraseña. Las demás responden 403 PASSWORD_CHANGE_REQUIRED hasta que la
// cambie.
func (h *Handler) Register(r server.Routes) {
	auth := r.Public.Group("/auth")
	auth.POST("/login", server.RateLimitBy(h.loginLimit, server.ByIP), h.login)
	auth.POST("/refresh", h.refresh)
	auth.POST("/logout", h.logout)

	authed := r.Authed
	authed.GET("/me", h.me)
	authed.PATCH("/me/password", h.changePassword)

	view, manage := security.RequirePermission(domain.PermissionRolesView), security.RequirePermission(domain.PermissionRolesManage)
	authed.GET("/permissions", view, h.permissions)
	roles := authed.Group("/roles")
	roles.GET("", view, h.listRoles)
	roles.POST("", manage, h.createRole)
	roles.GET("/:role_id", view, h.getRole)
	roles.PATCH("/:role_id", manage, h.updateRole)
	roles.PATCH("/:role_id/status", manage, h.changeRoleStatus)
	roles.GET("/:role_id/history", view, h.roleHistory)

	view, manage = security.RequirePermission(domain.PermissionUsersView), security.RequirePermission(domain.PermissionUsersManage)
	users := authed.Group("/users")
	users.GET("", view, h.listUsers)
	users.POST("", manage, h.createUser)
	users.GET("/:user_id", view, h.getUser)
	users.PATCH("/:user_id", manage, h.updateUser)
	users.PATCH("/:user_id/status", manage, h.changeUserStatus)
	users.POST("/:user_id/password-reset", manage, h.resetPassword)
	users.GET("/:user_id/history", view, h.userHistory)
}

func (h *Handler) login(c *gin.Context) {
	var req loginRequest
	if !server.BindJSON(c, &req) {
		return
	}
	result, err := h.service.Login(c.Request.Context(), req.toInput())
	if err != nil {
		_ = c.Error(err)
		return
	}
	h.setRefreshCookie(c, result.RefreshToken, result.RefreshExpiresAt)
	c.JSON(http.StatusOK, loginResponse{AccessToken: result.AccessToken, MustChangePassword: result.MustChangePassword})
}

// refresh renueva el access token con la cookie. Si la sesión ya no sirve
// (401), borra la cookie: el navegador no vuelve a intentarlo con ella.
func (h *Handler) refresh(c *gin.Context) {
	token, ok := refreshCookie(c)
	if !ok {
		_ = c.Error(security.ErrUnauthenticated)
		return
	}
	tokens, err := h.service.Refresh(c.Request.Context(), token)
	if err != nil {
		if e, ok := apperror.As(err); ok && e.Kind() == apperror.KindUnauthenticated {
			h.clearRefreshCookie(c)
		}
		_ = c.Error(err)
		return
	}
	if tokens.RefreshToken != "" {
		h.setRefreshCookie(c, tokens.RefreshToken, tokens.RefreshExpiresAt)
	}
	c.JSON(http.StatusOK, accessTokenResponse{AccessToken: tokens.AccessToken})
}

// logout cierra la sesión de la cookie y la borra siempre. Sin cookie no hay
// nada que cerrar: responde 204 igual.
func (h *Handler) logout(c *gin.Context) {
	token, ok := refreshCookie(c)
	h.clearRefreshCookie(c)
	if !ok {
		c.Status(http.StatusNoContent)
		return
	}
	if err := h.service.Logout(c.Request.Context(), token); err != nil {
		_ = c.Error(err)
		return
	}
	c.Status(http.StatusNoContent)
}

// refreshCookie devuelve el refresh token de la cookie, si vino.
func refreshCookie(c *gin.Context) (string, bool) {
	token, err := c.Cookie(refreshCookieName)
	return token, err == nil && token != ""
}

// setRefreshCookie guarda el refresh token en el navegador hasta que vence la
// sesión.
func (h *Handler) setRefreshCookie(c *gin.Context, token string, expiresAt time.Time) {
	h.writeRefreshCookie(c, token, max(int(time.Until(expiresAt).Seconds()), 1))
}

// clearRefreshCookie le pide al navegador que borre la cookie.
func (h *Handler) clearRefreshCookie(c *gin.Context) {
	h.writeRefreshCookie(c, "", -1)
}

func (h *Handler) writeRefreshCookie(c *gin.Context, value string, maxAge int) {
	http.SetCookie(c.Writer, &http.Cookie{
		Name:     refreshCookieName,
		Value:    value,
		Path:     refreshCookiePath,
		MaxAge:   maxAge,
		Secure:   h.secureCookies,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
	})
}

func (h *Handler) me(c *gin.Context) {
	profile, err := h.service.Me(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, toProfileResponse(profile))
}

func (h *Handler) changePassword(c *gin.Context) {
	var req changePasswordRequest
	if !server.BindJSON(c, &req) {
		return
	}
	if err := h.service.ChangePassword(c.Request.Context(), req.CurrentPassword, req.NewPassword); err != nil {
		_ = c.Error(err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) permissions(c *gin.Context) {
	c.JSON(http.StatusOK, server.ToList(h.service.Permissions(), toPermissionResponse))
}

func (h *Handler) listRoles(c *gin.Context) {
	var req listRolesRequest
	if !server.BindQuery(c, &req) {
		return
	}
	page, err := h.service.ListRoles(c.Request.Context(), domain.RoleFilter{IsActive: req.IsActive}, req.Request)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, pagination.Map(page, toRoleResponse))
}

func (h *Handler) createRole(c *gin.Context) {
	var req createRoleRequest
	if !server.BindJSON(c, &req) {
		return
	}
	role, err := h.service.CreateRole(c.Request.Context(), req.toInput())
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, toRoleResponse(role))
}

func (h *Handler) getRole(c *gin.Context) {
	id, ok := server.PathUUID(c, "role_id")
	if !ok {
		return
	}
	respondRole(c)(h.service.GetRole(c.Request.Context(), id))
}

func (h *Handler) updateRole(c *gin.Context) {
	id, ok := server.PathUUID(c, "role_id")
	var req updateRoleRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	respondRole(c)(h.service.UpdateRole(c.Request.Context(), id, req.toInput()))
}

func (h *Handler) changeRoleStatus(c *gin.Context) {
	id, ok := server.PathUUID(c, "role_id")
	var req changeStatusRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	respondRole(c)(h.service.ChangeRoleStatus(c.Request.Context(), id, *req.IsActive))
}

func (h *Handler) roleHistory(c *gin.Context) {
	id, ok := server.PathUUID(c, "role_id")
	var req pagination.Request
	if !ok || !server.BindQuery(c, &req) {
		return
	}
	respondHistory(c)(h.service.RoleHistory(c.Request.Context(), id, req))
}

func (h *Handler) listUsers(c *gin.Context) {
	var req listUsersRequest
	if !server.BindQuery(c, &req) {
		return
	}
	page, err := h.service.ListUsers(c.Request.Context(), req.filter(), req.Request)
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusOK, pagination.Map(page, toUserResponse))
}

func (h *Handler) createUser(c *gin.Context) {
	var req createUserRequest
	if !server.BindJSON(c, &req) {
		return
	}
	user, err := h.service.CreateUser(c.Request.Context(), req.toInput())
	if err != nil {
		_ = c.Error(err)
		return
	}
	c.JSON(http.StatusCreated, toUserResponse(user))
}

func (h *Handler) getUser(c *gin.Context) {
	id, ok := server.PathUUID(c, "user_id")
	if !ok {
		return
	}
	respondUser(c)(h.service.GetUser(c.Request.Context(), id))
}

func (h *Handler) updateUser(c *gin.Context) {
	id, ok := server.PathUUID(c, "user_id")
	var req updateUserRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	respondUser(c)(h.service.UpdateUser(c.Request.Context(), id, req.toInput()))
}

func (h *Handler) changeUserStatus(c *gin.Context) {
	id, ok := server.PathUUID(c, "user_id")
	var req changeStatusRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	respondUser(c)(h.service.ChangeUserStatus(c.Request.Context(), id, *req.IsActive))
}

func (h *Handler) resetPassword(c *gin.Context) {
	id, ok := server.PathUUID(c, "user_id")
	var req resetPasswordRequest
	if !ok || !server.BindJSON(c, &req) {
		return
	}
	respondUser(c)(h.service.ResetPassword(c.Request.Context(), id, req.Password))
}

func (h *Handler) userHistory(c *gin.Context) {
	id, ok := server.PathUUID(c, "user_id")
	var req pagination.Request
	if !ok || !server.BindQuery(c, &req) {
		return
	}
	respondHistory(c)(h.service.UserHistory(c.Request.Context(), id, req))
}

// respondRole responde 200 con el rol o registra el error.
func respondRole(c *gin.Context) func(domain.Role, error) {
	return func(r domain.Role, err error) {
		if err != nil {
			_ = c.Error(err)
			return
		}
		c.JSON(http.StatusOK, toRoleResponse(r))
	}
}

// respondUser responde 200 con el usuario o registra el error.
func respondUser(c *gin.Context) func(domain.User, error) {
	return func(u domain.User, err error) {
		if err != nil {
			_ = c.Error(err)
			return
		}
		c.JSON(http.StatusOK, toUserResponse(u))
	}
}

// respondHistory responde 200 con la página del historial o registra el error.
func respondHistory(c *gin.Context) func(pagination.Page[audit.Record], error) {
	return func(page pagination.Page[audit.Record], err error) {
		if err != nil {
			_ = c.Error(err)
			return
		}
		c.JSON(http.StatusOK, pagination.Map(page, audit.ToView))
	}
}
