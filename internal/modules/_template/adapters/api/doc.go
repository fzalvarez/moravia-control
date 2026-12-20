// Package api expone el módulo por HTTP: handlers de Gin y los DTO de petición
// y respuesta. Los errores se registran con c.Error(err) y los responde el
// middleware de la plataforma.
//
// El handler monta todas sus rutas en un solo Register(r server.Routes), casi
// siempre en r.Authed, cada una con su permiso:
//
//	func (h *Handler) Register(r server.Routes) {
//		view := security.RequirePermission(domain.PermissionExamplesView)
//		manage := security.RequirePermission(domain.PermissionExamplesManage)
//		g := r.Authed.Group("/examples")
//		g.GET("", view, h.list)
//		g.POST("", manage, h.create)
//	}
//
// Herramientas de server: BindJSON (estricta: rechaza campos desconocidos),
// BindQuery, PathUUID, ToList para las listas acotadas ({"items": [...]}) y
// pagination.Map para las paginadas. El historial se responde con audit.ToView.
package api
