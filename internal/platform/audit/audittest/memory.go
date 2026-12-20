// Package audittest tiene un historial en memoria para las pruebas de los
// casos de uso. Solo lo importan archivos _test.go.
package audittest

import (
	"context"
	"encoding/json"
	"slices"
	"sync"

	"moravia-control/internal/platform/audit"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
)

// Memory guarda las entradas en memoria. Como la base, exige que los cambios
// se puedan guardar como JSON.
type Memory struct {
	mu      sync.Mutex
	entries []audit.Entry
}

func (m *Memory) Record(_ context.Context, e audit.Entry) error {
	if _, err := json.Marshal(e.Changes); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = append(m.entries, e)
	return nil
}

func (m *Memory) History(_ context.Context, entity, entityID string, req pagination.Request) (pagination.Page[audit.Record], error) {
	// Como audit.Log, el historial tiene un solo orden.
	if criteria, err := req.Criteria(); err != nil || len(criteria) > 0 {
		return pagination.Page[audit.Record]{}, pagination.ErrInvalidSort
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var records []audit.Record
	for _, e := range slices.Backward(m.entries) {
		if e.Entity == entity && e.EntityID == entityID {
			changes, _ := json.Marshal(e.Changes)
			records = append(records, audit.Record{ID: uuid.New(), Entity: e.Entity, EntityID: e.EntityID, Action: e.Action, Changes: changes})
		}
	}
	return pagination.NewPage(records, req, int64(len(records))), nil
}

// Actions devuelve, en orden, las acciones registradas para la entidad.
func (m *Memory) Actions(entity, entityID string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var actions []string
	for _, e := range m.entries {
		if e.Entity == entity && e.EntityID == entityID {
			actions = append(actions, e.Action)
		}
	}
	return actions
}

// Last devuelve la última entrada registrada para la entidad, con sus cambios
// como JSON, o false si no hay ninguna.
func (m *Memory) Last(entity, entityID string) (action string, changes string, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range slices.Backward(m.entries) {
		if e.Entity == entity && e.EntityID == entityID {
			encoded, _ := json.Marshal(e.Changes)
			return e.Action, string(encoded), true
		}
	}
	return "", "", false
}
