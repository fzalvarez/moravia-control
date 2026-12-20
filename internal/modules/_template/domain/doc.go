// Package domain contiene solo los datos del módulo: sus entidades (structs),
// sus estados y sus errores centinela. No lleva reglas de negocio (van en
// application) ni validaciones de formato (van en los DTO de adapters/api).
// Es Go puro: no importa GORM, Gin ni ningún otro módulo.
package domain
