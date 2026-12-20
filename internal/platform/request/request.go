// Package request lleva en el context los datos de la petición HTTP que
// necesitan las capas internas (auditoría, sesiones) sin depender de Gin: su
// id, la IP y el agente del cliente.
package request

import "context"

type infoKey struct{}

// Info son los datos de la petición en curso.
type Info struct {
	ID        string // X-Request-ID
	IP        string
	UserAgent string
}

// WithInfo devuelve un contexto con los datos de la petición.
func WithInfo(ctx context.Context, info Info) context.Context {
	return context.WithValue(ctx, infoKey{}, info)
}

// InfoFrom devuelve los datos de la petición; ok es false fuera de una
// petición HTTP (procesos en segundo plano, migraciones).
func InfoFrom(ctx context.Context) (info Info, ok bool) {
	info, ok = ctx.Value(infoKey{}).(Info)
	return info, ok
}
