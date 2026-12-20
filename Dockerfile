# Etapa 1: compilar los binarios (api y migrate). Las migraciones van embebidas.
FROM golang:1.27-alpine AS build

WORKDIR /src

# Primero las dependencias, para aprovechar la caché de capas
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/migrate ./cmd/migrate

# Etapa 2: imagen final con solo los binarios
FROM alpine:3.21

# ca-certificates: TLS saliente (condominios); tzdata: zonas horarias; wget: healthcheck
RUN apk add --no-cache ca-certificates tzdata wget \
 && addgroup -S app && adduser -S -G app app

WORKDIR /app
COPY --from=build /out/api /out/migrate ./

USER app

# Puerto de la aplicación (SERVER_PORT, por defecto 8081)
EXPOSE 8081

HEALTHCHECK --interval=30s --timeout=3s CMD wget -qO- http://127.0.0.1:8081/health/live || exit 1

# Comando para iniciar la API. Las migraciones se corren aparte: ./migrate up
CMD ["./api"]
