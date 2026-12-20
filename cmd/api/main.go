// Comando api levanta moravia-control. Toda la lógica de arranque vive en
// internal/app; aquí solo se atienden las señales del sistema y se
// devuelve el código de salida.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"moravia-control/internal/app"
)

func main() {
	// Ctrl+C en local o SIGTERM del sistema: ambos disparan el apagado ordenado.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := app.Run(ctx)
	stop()
	os.Exit(code)
}
