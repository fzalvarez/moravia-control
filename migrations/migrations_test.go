package migrations

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"math/rand/v2"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"go.uber.org/zap/zaptest"
)

func TestFilesFollowConvention(t *testing.T) {
	entries, err := fs.ReadDir(files, ".")
	if err != nil || len(entries) == 0 {
		t.Fatalf("no migrations embedded: %v", err)
	}
	for i, entry := range entries {
		parts := fileNamePattern.FindStringSubmatch(entry.Name())
		if parts == nil {
			t.Errorf("%s does not follow the 00001_snake_case_name.sql format", entry.Name())
			continue
		}
		if version, _ := strconv.Atoi(parts[1]); version != i+1 {
			t.Errorf("%s: want version %d; numbering must have no gaps or repeats", entry.Name(), i+1)
		}
	}
}

func TestCreate(t *testing.T) {
	dir := t.TempDir()

	path, err := Create(dir, "create_routes")
	if err != nil || filepath.Base(path) != "00001_create_routes.sql" {
		t.Fatalf("in an empty folder it must create 00001: path=%q err=%v", path, err)
	}
	if content, _ := os.ReadFile(path); string(content) != template {
		t.Errorf("the file must contain the Up/Down template, it has %q", content)
	}

	if err := os.WriteFile(filepath.Join(dir, "00007_other.sql"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if path, err := Create(dir, "add_trips"); err != nil || filepath.Base(path) != "00008_add_trips.sql" {
		t.Errorf("it must follow the highest version: path=%q err=%v", path, err)
	}

	for _, name := range []string{"", "Create Routes", "create-routes", "create__routes", "_create"} {
		if _, err := Create(dir, name); err == nil {
			t.Errorf("the name %q must be rejected", name)
		}
	}
	if _, err := Create(filepath.Join(dir, "does-not-exist"), "create_routes"); err == nil {
		t.Error("a missing folder must be reported")
	}
}

// newTestDB crea una base de datos propia para la prueba, para no chocar con
// las pruebas de otros paquetes, y la elimina al terminar.
func newTestDB(t *testing.T) *sql.DB {
	t.Helper()
	value := os.Getenv("MORAVIA_CONTROL_TEST_DB_URL")
	if value == "" {
		t.Skip("MORAVIA_CONTROL_TEST_DB_URL is not set")
	}

	admin, err := sql.Open("pgx", value)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("mdc_test_migrations_%016x", rand.Uint64()) // aleatorio: en Windows el reloj tiene poca resolución
	if _, err := admin.Exec("CREATE DATABASE " + name); err != nil {
		t.Fatalf("create the test database: %v", err)
	}

	u, _ := url.Parse(value)
	u.Path = "/" + name
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.Exec("DROP DATABASE " + name + " WITH (FORCE)")
		admin.Close()
	})
	return db
}

func tableExists(t *testing.T, db *sql.DB, table string) bool {
	t.Helper()
	var exists bool
	if err := db.QueryRow(`SELECT to_regclass($1) IS NOT NULL`, table).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	return exists
}

// downTo revierte migraciones hasta que la última aplicada sea version.
func downTo(t *testing.T, db *sql.DB, version int64) {
	t.Helper()
	ctx, logger := context.Background(), zaptest.NewLogger(t)
	for {
		statuses, err := Status(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		var last int64
		for _, s := range statuses {
			if s.Applied {
				last = s.Version
			}
		}
		if last <= version {
			return
		}
		if err := Down(ctx, db, logger); err != nil {
			t.Fatalf("Down %05d: %v", last, err)
		}
	}
}

func TestUpDownUp(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	logger := zaptest.NewLogger(t)

	if err := Up(ctx, db, logger); err != nil {
		t.Fatalf("Up: %v", err)
	}
	statuses, err := Status(ctx, db)
	if err != nil || len(statuses) == 0 {
		t.Fatalf("Status: %v %+v", err, statuses)
	}
	for _, s := range statuses {
		if !s.Applied || s.AppliedAt.IsZero() {
			t.Errorf("%s must be applied: %+v", s.File, s)
		}
	}
	for _, table := range []string{"role", "app_user", "user_session", "identity_audit", "product", "product_audit", "plan", "plan_audit", "customer", "customer_audit", "instance", "instance_domain", "contract", "instance_audit"} {
		if !tableExists(t, db, table) {
			t.Fatalf("the %s table is missing", table)
		}
	}
	if err := Up(ctx, db, logger); err != nil {
		t.Errorf("applying again with nothing pending must not fail: %v", err)
	}

	// Cada migración debe poder revertirse.
	for range statuses {
		if err := Down(ctx, db, logger); err != nil {
			t.Fatalf("Down: %v", err)
		}
	}
	for _, table := range []string{"role", "app_user", "user_session", "identity_audit", "product", "product_audit", "plan", "plan_audit", "customer", "customer_audit", "instance", "instance_domain", "contract", "instance_audit"} {
		if tableExists(t, db, table) {
			t.Errorf("reverting everything must drop the %s table", table)
		}
	}
	if err := Down(ctx, db, logger); !errors.Is(err, ErrNoAppliedMigrations) {
		t.Errorf("with no applied migrations want ErrNoAppliedMigrations, got %v", err)
	}

	if err := Up(ctx, db, logger); err != nil || !tableExists(t, db, "app_user") {
		t.Errorf("applying again after reverting: %v", err)
	}
}

// 00008 agrega actor_name a los historiales y completa los registros que ya
// existían con el username de su actor.
func TestAuditActorNameMigration(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	logger := zaptest.NewLogger(t)

	if err := Up(ctx, db, logger); err != nil {
		t.Fatalf("Up: %v", err)
	}
	downTo(t, db, 7)
	seed := `
		INSERT INTO role (id, name, permissions, is_system, is_active, created_at, updated_at)
		VALUES ('00000000-0000-7000-8000-000000000001', 'Administrador', '{}', true, true, now(), now());
		INSERT INTO app_user (id, role_id, first_name, last_name, username, password_hash, must_change_password, is_active, created_at, updated_at)
		VALUES ('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'Ana', 'Torres', 'ana.torres', 'x', false, true, now(), now());
		INSERT INTO identity_audit (id, entity, entity_id, action, actor_type, actor_id, created_at) VALUES
			('00000000-0000-7000-8000-000000000010', 'user', 'u', 'create', 'user', '00000000-0000-7000-8000-000000000002', now()),
			('00000000-0000-7000-8000-000000000011', 'user', 'u', 'login_failed', 'anonymous', NULL, now());
		INSERT INTO customer_audit (id, entity, entity_id, action, actor_type, actor_id, created_at) VALUES
			('00000000-0000-7000-8000-000000000020', 'customer', 'c', 'create', 'user', '00000000-0000-7000-8000-000000000002', now());`
	if _, err := db.ExecContext(ctx, seed); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, db, logger); err != nil {
		t.Fatalf("Up 00008: %v", err)
	}

	names := map[string]sql.NullString{}
	rows, err := db.QueryContext(ctx, `
		SELECT action, actor_name FROM identity_audit
		UNION ALL SELECT 'customer_' || action, actor_name FROM customer_audit`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var action string
		var name sql.NullString
		if err := rows.Scan(&action, &name); err != nil {
			t.Fatal(err)
		}
		names[action] = name
	}
	if names["create"].String != "ana.torres" || names["customer_create"].String != "ana.torres" {
		t.Errorf("the entries of a user must take its username: %+v", names)
	}
	if names["login_failed"].Valid {
		t.Errorf("an entry without a user must stay NULL: %+v", names["login_failed"])
	}
}
