// Package audit escribe y consulta el historial de cambios de un módulo. Cada
// módulo tiene su propia tabla (identity_audit, contract_audit...), todas con
// la misma forma:
//
//	id, entity, entity_id, action, actor_type, actor_id, changes,
//	request_id, ip, created_at
//
// Record escribe con la conexión del contexto: dentro de una transacción, el
// registro se confirma o se revierte junto con el cambio que describe. El
// historial solo se agrega; nunca se modifica ni se borra.
package audit

import (
	"context"
	"encoding/json"
	"reflect"
	"time"

	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/request"
	"moravia-control/internal/platform/security"
	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Quién hizo el cambio.
const (
	ActorUser      = "user"      // un usuario autenticado
	ActorAnonymous = "anonymous" // una petición sin sesión, p. ej. un intento de login
	ActorSystem    = "system"    // un proceso de moravia-control, fuera de una petición
)

// Entry es un cambio a registrar.
type Entry struct {
	Entity   string // user, role, session...
	EntityID string // id de la entidad (o el dato que la identifica)
	Action   string // create, update, status_change, login...
	Changes  any    // lo que cambió, p. ej. Diff(antes, después); nil si no aplica
	// Opcionales: el usuario que actúa cuando la petición no trae sesión (login,
	// logout), con su username. Con sesión se toman de ella.
	ActorID   uuid.UUID
	ActorName string
}

// Change es el valor anterior y el nuevo de un campo.
type Change struct {
	From any `json:"from"`
	To   any `json:"to"`
}

// Record es una fila del historial.
type Record struct {
	ID        uuid.UUID
	Entity    string
	EntityID  string
	Action    string
	ActorType string
	ActorID   uuid.UUID // uuid.Nil si no actuó un usuario
	ActorName string    // username de quien actuó, tal como era entonces; "" si no actuó un usuario
	Changes   json.RawMessage
	RequestID string
	IP        string
	CreatedAt time.Time
}

// View es un registro tal como se responde por HTTP: todos los módulos
// muestran su historial con la misma forma.
type View struct {
	ID        string          `json:"id"`
	Action    string          `json:"action"`
	ActorType string          `json:"actor_type"` // user, anonymous, system
	ActorID   *string         `json:"actor_id"`   // null si no actuó un usuario
	ActorName *string         `json:"actor_name"` // username al momento del cambio; null si no actuó un usuario
	Changes   json.RawMessage `json:"changes"`
	RequestID string          `json:"request_id"`
	IP        string          `json:"ip"`
	CreatedAt time.Time       `json:"created_at"`
}

// ToView arma la respuesta de un registro.
func ToView(r Record) View {
	v := View{
		ID: r.ID.String(), Action: r.Action, ActorType: r.ActorType, Changes: r.Changes,
		RequestID: r.RequestID, IP: r.IP, CreatedAt: r.CreatedAt,
	}
	if r.ActorID != uuid.Nil {
		id := r.ActorID.String()
		v.ActorID = &id
	}
	if r.ActorName != "" {
		v.ActorName = &r.ActorName
	}
	if v.Changes == nil {
		v.Changes = json.RawMessage("null")
	}
	return v
}

// Log es el historial de un módulo, guardado en su tabla.
type Log struct {
	db    *gorm.DB
	table string
}

func NewLog(db *gorm.DB, table string) *Log {
	return &Log{db: db, table: table}
}

type row struct {
	ID        uuid.UUID `gorm:"primaryKey"`
	Entity    string
	EntityID  string
	Action    string
	ActorType string
	ActorID   *uuid.UUID
	ActorName *string
	Changes   *string `gorm:"type:jsonb"`
	RequestID string
	IP        string
	CreatedAt time.Time `gorm:"autoCreateTime:false"`
}

// Record agrega una entrada al historial. El actor, el id de la petición y la
// IP se toman del contexto.
func (l *Log) Record(ctx context.Context, e Entry) error {
	id, err := uuid.NewV7()
	if err != nil {
		return apperror.Internal("generate audit id", err)
	}
	r := row{
		ID:        id,
		Entity:    e.Entity,
		EntityID:  e.EntityID,
		Action:    e.Action,
		CreatedAt: database.Now(),
	}
	r.ActorType, r.ActorID, r.ActorName = actor(ctx, e)
	if info, ok := request.InfoFrom(ctx); ok {
		r.RequestID, r.IP = info.ID, info.IP
	}
	if e.Changes != nil {
		encoded, err := json.Marshal(e.Changes)
		if err != nil {
			return apperror.Internal("encode audit changes", err)
		}
		changes := string(encoded)
		r.Changes = &changes
	}
	if err := database.Conn(ctx, l.db).Table(l.table).Create(&r).Error; err != nil {
		return database.TranslateError(err, "record audit entry")
	}
	return nil
}

// History devuelve una página del historial de una entidad, de lo más nuevo a
// lo más viejo.
func (l *Log) History(ctx context.Context, entity, entityID string, req pagination.Request) (pagination.Page[Record], error) {
	// El id es v7: ordenar por id es ordenar por fecha. El historial no admite
	// otro orden: un sort responde INVALID_SORT, como en cualquier listado que
	// pide un campo que no se puede ordenar.
	query := database.Conn(ctx, l.db).Table(l.table).Model(&row{}).
		Where("entity = ? AND entity_id = ?", entity, entityID).
		Order("id DESC")
	page, err := database.FindPage[row](query, req, database.Sortable{})
	if err != nil {
		return pagination.Page[Record]{}, err
	}
	return pagination.Map(page, func(r row) Record {
		rec := Record{
			ID: r.ID, Entity: r.Entity, EntityID: r.EntityID, Action: r.Action, ActorType: r.ActorType,
			RequestID: r.RequestID, IP: r.IP, CreatedAt: r.CreatedAt,
		}
		if r.ActorID != nil {
			rec.ActorID = *r.ActorID
		}
		if r.ActorName != nil {
			rec.ActorName = *r.ActorName
		}
		if r.Changes != nil {
			rec.Changes = json.RawMessage(*r.Changes)
		}
		return rec
	}), nil
}

// Diff devuelve los campos que cambian entre antes y después, con sus dos
// valores. Los campos que solo están en uno de los mapas cuentan como cambio.
func Diff(before, after map[string]any) map[string]Change {
	changes := map[string]Change{}
	for field, to := range after {
		from, existed := before[field]
		if !existed || !reflect.DeepEqual(from, to) {
			changes[field] = Change{From: from, To: to}
		}
	}
	for field, from := range before {
		if _, kept := after[field]; !kept {
			changes[field] = Change{From: from, To: nil}
		}
	}
	return changes
}

// actor decide quién hizo el cambio: el usuario autenticado, el usuario
// indicado en la entrada (login, logout), una petición anónima o un proceso
// interno (las tareas programadas, como el inicio de contratos). Devuelve
// también el username de quien actuó, si fue un usuario.
func actor(ctx context.Context, e Entry) (string, *uuid.UUID, *string) {
	if p, ok := security.PrincipalFrom(ctx); ok {
		return ActorUser, &p.UserID, optional(p.Username)
	}
	if e.ActorID != uuid.Nil {
		return ActorUser, &e.ActorID, optional(e.ActorName)
	}
	if _, ok := request.InfoFrom(ctx); !ok {
		return ActorSystem, nil, nil
	}
	return ActorAnonymous, nil, nil
}

// optional convierte "" en NULL.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
