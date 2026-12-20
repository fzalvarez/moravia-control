// Package database abre la conexión GORM a PostgreSQL, configura el pool,
// ofrece las transacciones que comparten los módulos, traduce los errores de la
// base a errores de la aplicación y pagina consultas.
//
// Regla para los repositorios: consultar siempre con Conn(ctx, r.db) para
// participar de la transacción activa, y devolver los errores pasados por
// TranslateError.
package database
