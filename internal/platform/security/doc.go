// Package security verifica la identidad de las peticiones y sus permisos. Solo
// verifica: emitir sesiones, guardar usuarios y roles y armar el catálogo de
// permisos es del módulo identity.
//
// Authenticate valida el access token (JWT HS256), carga el usuario de la
// sesión con un PrincipalLoader y deja el Principal en el context.
// RequirePermission exige un permiso a nivel de ruta.
package security
