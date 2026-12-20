# moravia-control

Sistema interno para administrar los condominios que usan Moravia: los
clientes, sus planes y contratos, y el alta, la suspensión y el seguimiento de
cada condominio.

- Es de una sola organización: no es multitenant.
- No opera dentro de los condominios ni guarda sus datos de negocio
  (departamentos, personas, finanzas).
- Los condominios no dependen de moravia-control para funcionar.

Parte de md-control (el sistema equivalente de Qonecta): la misma plataforma y
las mismas convenciones, sin lo que es propio de md-backend. El código
(paquetes, tipos, tablas, JSON, variables de entorno y logs) está en inglés;
los comentarios, la documentación y los mensajes para el usuario, en español.

## Estado

Base inicial: plataforma, personal interno (`identity`) y clientes
(`customer`). Lo demás depende de decisiones abiertas:

| Pendiente | Depende de |
|---|---|
| Planes (Free, Pro y Max: precio por unidad, funciones) | Especificación de planes |
| Condominios (instancias), contratos y renovaciones | Modelo de despliegue (D-065) |
| Órdenes al condominio: alta, primer administrador, suspensión y reactivación | Modelo de despliegue y la API interna de moravia-backend |
| Clientes sin RUC (p. ej. una junta de propietarios sin RUC) | Decisión de producto; hoy el cliente exige RUC |

Decisiones confirmadas (registradas en `moravia-backend/docs/DECISIONS.md`):

- Suspender un condominio es una decisión manual de una persona; no se verifica
  el pago contra un banco. Suspendido, el condominio se puede consultar, pero no
  se puede reservar ni hacer ninguna otra acción.
- El plan Free no vence. Los contratos con vencimiento son de los planes pagos.
- Se cobra por la cantidad de unidades fijada en el contrato al inicio.
- Las altas de infraestructura empiezan semiautomáticas: moravia-control prepara
  la configuración y una persona ejecuta el despliegue.

## Stack

- Go
- Gin (HTTP)
- GORM + PostgreSQL
- zap (logs)
- goose (migraciones)

## Estructura

```
moravia-control/
├── cmd/
│   ├── api/                    punto de entrada (main.go)
│   ├── migrate/                CLI de migraciones
│   └── admin/                  crea un administrador (el primero, o para recuperar el acceso)
├── internal/
│   ├── app/                    raíz de composición: crea la plataforma y conecta los módulos
│   ├── platform/               infraestructura técnica compartida (copiada de md-control)
│   │   ├── config/             variables de entorno
│   │   ├── logging/            logger zap
│   │   ├── database/           conexión GORM, pool, transacciones y paginación
│   │   ├── server/             Gin: router, middlewares, arranque y apagado
│   │   ├── request/            id, IP y User-Agent de la petición, en el context
│   │   ├── security/           tokens, autenticación y permisos
│   │   └── audit/              historial de cambios de cada módulo
│   ├── modules/                un paquete por dominio
│   │   ├── _template/          estructura de referencia para crear un módulo
│   │   ├── identity/           personal interno: roles, usuarios, inicio de sesión y sesiones
│   │   └── customer/           clientes: quien firma y paga
│   └── testutil/               ayudas para las pruebas
├── pkg/
│   ├── apperror/               error único de la aplicación
│   └── pagination/             parámetros y resultado de las consultas paginadas
└── migrations/                 migraciones SQL versionadas
```

## Reglas

Las mismas de md-control: un módulo no importa `application` ni `adapters` de
otro, no consulta sus tablas, `domain` es Go puro, la validación de formato va
en los DTO y las reglas de negocio en `application`, los errores son
`apperror`, cada cambio queda en el historial del módulo en la misma
transacción, y `server.BindJSON` rechaza los campos desconocidos.

## Rutas

Todas en `/api/v1`. El login es público; el resto pide sesión y permiso.

```
POST  /auth/login       {"username", "password"}; 30 por minuto por IP
                        → {"access_token", "must_change_password"} y la cookie del refresh token
POST  /auth/refresh     (con la cookie) → {"access_token"}; el refresh token rota en cada uso
POST  /auth/logout      (con la cookie) → 204; cierra la sesión y borra la cookie

GET   /me               user {id, first_name, last_name, username}, role {name},
                        permissions, must_change_password
PATCH /me/password      {"current_password", "new_password"}; cierra sus otras sesiones

GET   /permissions                                       roles.view
GET   /roles, /roles/{role_id}[/history]                 roles.view
POST  /roles, PATCH /roles/{role_id}[/status]            roles.manage
GET   /users, /users/{user_id}[/history]                 users.view
POST  /users, PATCH /users/{user_id}[/status],
POST  /users/{user_id}/password-reset                    users.manage

GET   /customers, /customers/{customer_id}[/history]     customers.view
POST  /customers, PATCH /customers/{customer_id}[/status]   customers.manage
```

Cada `/history` responde una página de lo más nuevo a lo más viejo, con la
misma forma en todos los módulos:

```
{id, action, actor_type, actor_id, actor_name, changes, request_id, ip, created_at}
```

## Personal interno y permisos

- Cada persona tiene un usuario y un rol. El rol de sistema `Administrador`
  tiene todo el catálogo y no se edita ni se desactiva.
- El primer administrador lo crea moravia-control al arrancar, si todavía no
  existe ningún usuario, con `ADMIN_PASSWORD` del `.env` (opcionales:
  `ADMIN_USERNAME`, `ADMIN_FIRST_NAME`, `ADMIN_LAST_NAME`, `ADMIN_EMAIL`). Su
  contraseña es temporal: el primer login obliga a cambiarla.
- `go run ./cmd/admin -username ana.torres -first-name Ana -last-name Torres`
  crea otros administradores o recupera el acceso. La contraseña se lee de
  `ADMIN_PASSWORD` o de la entrada estándar, nunca de los argumentos.
- Access token JWT de 15 minutos; refresh token solo en la cookie
  `moravia_control_refresh_token` (`HttpOnly`, `SameSite=Strict`,
  `Path=/api/v1/auth` y, en producción, `Secure`), que rota en cada uso.
  Bloqueo tras 5 intentos fallidos.
- Nadie se desactiva a sí mismo, y el último administrador activo no pierde su
  rol (`422 LAST_ADMINISTRATOR`).

## Clientes

- El cliente es quien firma y paga: RUC (con su dígito verificador; no se
  repite), razón social, nombre comercial, contacto comercial y notas. Solo del
  Perú.

## Configuración

Todas las variables están en `.env.example`. El puerto por defecto es 8081 y el
origen de CORS en desarrollo es `http://localhost:5174`.

## Ejecutar en local

1. `cp .env.example .env` y completar los datos de conexión,
   `AUTH_TOKEN_SECRET` y `ADMIN_PASSWORD`.
2. `go run ./cmd/api`. Aplica las migraciones y crea el administrador `admin`.
3. Verificar: `curl http://localhost:8081/health/ready`.

## Migraciones

```
go run ./cmd/migrate create create_plan    # crea migrations/0000N_create_plan.sql
go run ./cmd/migrate up                    # aplica las pendientes
go run ./cmd/migrate down                  # revierte la última
go run ./cmd/migrate status                # muestra cuáles están aplicadas
```

## Pruebas

```
go vet ./...
go test ./...
```

Las pruebas que necesitan PostgreSQL se saltan si no está definida
`MORAVIA_CONTROL_TEST_DB_URL`. Durante el desarrollo no se usa PostgreSQL local:
esas pruebas se validan en la etapa de despliegue.

## Producción

`APP_ENV=production` (la cookie del refresh token pasa a ser `Secure` y exige
HTTPS), `DB_MIGRATE_ON_START=false` con `./migrate up` al desplegar,
`DB_SSL_MODE`, `SERVER_TRUSTED_PROXIES` detrás de un proxy y un
`AUTH_TOKEN_SECRET` propio. Después del primer ingreso se quita `ADMIN_PASSWORD`
del entorno. moravia-control solo debe ser accesible por VPN o desde una lista
de IPs: podrá suspender a cualquier condominio.
