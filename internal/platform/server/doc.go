// Package server arma el servidor HTTP con Gin: middlewares comunes (id de
// solicitud, registro de peticiones, manejo de errores, recuperación de pánicos,
// límite de cuerpo, CORS), endpoints de salud y el arranque y apagado ordenado.
//
// El servidor no conoce a los módulos: expone el grupo /api/v1 con API() y cada
// módulo registra ahí sus rutas. Los handlers registran los errores con
// c.Error(err) y retornan; errorHandler es el único que responde y registra.
package server
