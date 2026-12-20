package audit_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/request"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/testutil"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestDiff(t *testing.T) {
	changes := audit.Diff(
		map[string]any{"name": "Rosa", "phone": "+51911111111", "email": "rosa@example.com"},
		map[string]any{"name": "Rosa", "phone": "+51922222222", "role": "Cajera"},
	)
	want := map[string]audit.Change{
		"phone": {From: "+51911111111", To: "+51922222222"},
		"email": {From: "rosa@example.com", To: nil},
		"role":  {From: nil, To: "Cajera"},
	}
	if len(changes) != len(want) {
		t.Fatalf("changes = %+v", changes)
	}
	for field, c := range want {
		if changes[field] != c {
			t.Errorf("%s = %+v, want %+v", field, changes[field], c)
		}
	}
}

// newLog crea una tabla de auditoría de prueba con la forma común.
func newLog(t *testing.T) (*audit.Log, *gorm.DB) {
	t.Helper()
	db := testutil.DB(t)
	err := db.Exec(`CREATE TABLE test_audit (
		id UUID PRIMARY KEY, entity TEXT NOT NULL, entity_id TEXT NOT NULL,
		action TEXT NOT NULL, actor_type TEXT NOT NULL, actor_id UUID, actor_name TEXT, changes JSONB,
		request_id TEXT NOT NULL DEFAULT '', ip TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL)`).Error
	if err != nil {
		t.Fatal(err)
	}
	return audit.NewLog(db, "test_audit"), db
}

func TestRecordAndHistory(t *testing.T) {
	log, _ := newLog(t)
	userID := uuid.New()
	ctx := request.WithInfo(context.Background(), request.Info{ID: "req-1", IP: "10.0.0.7"})

	actorCtx := security.WithPrincipal(ctx, security.Principal{UserID: userID, Username: "r.quispe"})
	err := log.Record(actorCtx, audit.Entry{
		Entity: "user", EntityID: "u-1", Action: "update",
		Changes: audit.Diff(map[string]any{"name": "Rosa"}, map[string]any{"name": "Rosa María"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Una tarea programada (sin petición) que cambia algo.
	if err := log.Record(context.Background(), audit.Entry{Entity: "user", EntityID: "u-1", Action: "status_change"}); err != nil {
		t.Fatal(err)
	}

	if _, err := log.History(ctx, "user", "u-1", pagination.Request{Sort: "action"}); !errors.Is(err, pagination.ErrInvalidSort) {
		t.Errorf("the history only has one order: a sort must be rejected, got %v", err)
	}
	page, err := log.History(ctx, "user", "u-1", pagination.Request{})
	if err != nil || page.TotalItems != 2 {
		t.Fatalf("history: err=%v page=%+v", err, page)
	}
	newest, oldest := page.Items[0], page.Items[1]
	if newest.Action != "status_change" || newest.ActorType != audit.ActorSystem || newest.ActorID != uuid.Nil || newest.ActorName != "" {
		t.Errorf("newest = %+v, want the system change first", newest)
	}
	var changes map[string]audit.Change
	_ = json.Unmarshal(oldest.Changes, &changes)
	if oldest.ActorType != audit.ActorUser || oldest.ActorID != userID || oldest.ActorName != "r.quispe" ||
		oldest.RequestID != "req-1" || oldest.IP != "10.0.0.7" || changes["name"].To != "Rosa María" {
		t.Errorf("oldest = %+v changes=%v", oldest, changes)
	}

	// La respuesta HTTP: null sin usuario, el username con usuario.
	system, user := audit.ToView(newest), audit.ToView(oldest)
	if system.ActorID != nil || system.ActorName != nil {
		t.Errorf("system view = %+v, want null actor", system)
	}
	if user.ActorName == nil || *user.ActorName != "r.quispe" {
		t.Errorf("user view actor_name = %v, want r.quispe", user.ActorName)
	}
}

func TestActors(t *testing.T) {
	log, _ := newLog(t)
	userID := uuid.New()
	ctx := context.Background()

	public := request.WithInfo(ctx, request.Info{ID: "r"})
	session := security.WithPrincipal(public, security.Principal{UserID: userID, Username: "a.flores"})

	cases := map[string]struct {
		ctx       context.Context
		entry     audit.Entry
		actorType string
		actorName string
	}{
		"background process": {ctx, audit.Entry{}, audit.ActorSystem, ""},
		"public request":     {public, audit.Entry{}, audit.ActorAnonymous, ""},
		"login":              {public, audit.Entry{ActorID: userID, ActorName: "a.flores"}, audit.ActorUser, "a.flores"},
		// Con sesión, el actor es el de la sesión aunque la entrada indique otro.
		"session wins": {session, audit.Entry{ActorID: uuid.New(), ActorName: "otro"}, audit.ActorUser, "a.flores"},
	}
	for name, tc := range cases {
		tc.entry.Entity, tc.entry.EntityID, tc.entry.Action = "session", name, "login"
		if err := log.Record(tc.ctx, tc.entry); err != nil {
			t.Fatal(err)
		}
		page, err := log.History(ctx, "session", name, pagination.Request{})
		if err != nil || len(page.Items) != 1 || page.Items[0].ActorType != tc.actorType || page.Items[0].ActorName != tc.actorName {
			t.Errorf("%s: err=%v page=%+v, want actor %s %q", name, err, page, tc.actorType, tc.actorName)
		}
	}
}

func TestRecordFollowsTheTransaction(t *testing.T) {
	log, db := newLog(t)
	ctx := context.Background()
	errFail := errors.New("use case failure")

	err := database.NewTransactions(db).InTransaction(ctx, func(ctx context.Context) error {
		if err := log.Record(ctx, audit.Entry{Entity: "role", EntityID: "r-1", Action: "create"}); err != nil {
			return err
		}
		return errFail
	})
	if !errors.Is(err, errFail) {
		t.Fatal(err)
	}
	if page, _ := log.History(ctx, "role", "r-1", pagination.Request{}); page.TotalItems != 0 {
		t.Error("a rolled back change must not leave an audit entry")
	}
}
