// Package app es la raíz de composición: crea la plataforma (configuración,
// logging, base de datos, servidor), construye cada módulo inyectándole sus
// dependencias y conecta los puertos entre módulos. Es el único paquete que
// conoce a todos los módulos.
package app
