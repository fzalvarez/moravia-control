# Plantilla de módulo

Go ignora las carpetas que empiezan con `_`, así que esta plantilla no se compila.
Para crear un módulo, copia la carpeta a `internal/modules/<name>/`, renombra
el paquete `template` (y las rutas de import `_template`) al nombre del módulo
y regístralo en `internal/app/modules.go`. `internal/modules/identity` es un
módulo real armado con esta estructura.

```
<module>/
├── module.go             API pública: New(...) construye el módulo, Register(r) monta sus rutas,
│                         Queries() expone lo que otros módulos consumen
├── errors.go             re-exporta los errores centinela de domain (API pública)
├── permissions.go        permisos del módulo con su descripción, para el catálogo de roles
├── domain/               entidades (solo datos), estados, errores centinela y códigos de permiso
├── ports/                interfaces que el módulo necesita del exterior (repositorios, historial, otros módulos)
├── application/          casos de uso con sus reglas de negocio
└── adapters/
    ├── api/              handlers de Gin y DTO (validación de formato)
    ├── persistence/      modelos y repositorios GORM
    └── clients/          clientes de servicios externos (solo si hace falta)
```

Al registrarlo en `app/modules.go`:

1. Se construye después de los módulos cuyos `Queries()` consume.
2. `m.Register(r)` monta sus rutas en los grupos que use de `server.Routes`:
   `Public` o `Authed`.
3. Sus `Permissions` se suman al catálogo (`identity.Dependencies.Catalog`).
4. Si tiene tareas en segundo plano, se devuelven en la lista de tareas.

Cada módulo guarda su historial en su propia tabla (`<module>_audit`, creada
en su migración) con `audit.NewLog(db, auditTable)`; los casos de uso
registran cada cambio en la misma transacción.

Los `doc.go` de esta plantilla explican qué va en cada capa. Al crear un módulo
se borran, y el comentario del paquete (`// Package domain ...`) va en su archivo
principal, solo si dice algo propio de ese módulo.

Los errores centinela se declaran en `domain` y no en el paquete raíz: el paquete
raíz importa a `application`, así que si los casos de uso importaran el paquete
raíz para devolver sus errores habría un ciclo. Por la misma razón los códigos
de permiso están en `domain` y su catálogo en el paquete raíz.

Si otro módulo necesita datos de este, el módulo que los consume declara la
interfaz en sus `ports`, este la implementa con un adaptador que expone desde
`Module` (p. ej. `Queries()`), y `app` los conecta.
