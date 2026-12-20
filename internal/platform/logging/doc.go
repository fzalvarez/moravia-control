// Package logging crea el logger zap raíz de la aplicación y lo hace viajar en
// el context de cada petición.
//
// Escribe solo en stdout: Docker o el recolector de logs se encargan de
// guardarlos y rotarlos. En producción el formato es JSON con muestreo; en
// desarrollo, consola con colores.
package logging
