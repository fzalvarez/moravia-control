package app

import (
	"context"
	"slices"
	"strings"
	"testing"

	"moravia-control/internal/modules/identity"
	"moravia-control/internal/platform/config"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/testutil"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"
)

// TestEnsureAdministrator recorre los arranques de una instalación nueva: sin
// ADMIN_PASSWORD, con una inválida, el que crea el administrador y los
// siguientes, que ya no crean nada.
func TestEnsureAdministrator(t *testing.T) {
	db := testutil.DB(t)
	auth := security.Config{TokenSecret: testTokenSecret}
	identities := identity.New(identity.Dependencies{
		DB: db, Transactions: database.NewTransactions(db), Tokens: security.NewTokens(auth), Auth: auth, Catalog: identity.Permissions,
	})
	start := func(admin config.InitialAdministrator, production bool) ([]observer.LoggedEntry, error) {
		core, logs := observer.New(zapcore.InfoLevel)
		err := ensureAdministrator(context.Background(), identities, admin, production, zap.New(core))
		return logs.All(), err
	}
	users := func() (count int64) {
		if err := db.Raw(`SELECT count(*) FROM app_user`).Scan(&count).Error; err != nil {
			t.Fatal(err)
		}
		return count
	}
	admin := config.InitialAdministrator{Username: "Admin", FirstName: "Administrador", LastName: "General"}

	// Sin usuarios ni contraseña: arranca y avisa cómo crear el primero.
	logs, err := start(admin, false)
	if err != nil || len(logs) != 1 || logs[0].Level != zapcore.WarnLevel || !strings.Contains(logs[0].Message, "ADMIN_PASSWORD") {
		t.Errorf("without users nor password: err=%v logs=%v", err, logs)
	}

	// Una contraseña que no cumple las reglas detiene el arranque y dice qué corregir.
	admin.Password = "corta"
	if _, err := start(admin, false); !slices.Equal(adminFixes(err), []string{adminHints["password:password"]}) {
		t.Errorf("a weak password: err=%v fixes=%v", err, adminFixes(err))
	}
	if users() != 0 {
		t.Fatal("nothing must be created with invalid data")
	}

	// Con una contraseña válida lo crea como Administrador, con la contraseña temporal.
	admin.Password = "Temporal2026x"
	logs, err = start(admin, false)
	if err != nil || len(logs) != 1 || logs[0].Level != zapcore.InfoLevel || logs[0].ContextMap()["username"] != "admin" {
		t.Fatalf("first start: err=%v logs=%v", err, logs)
	}
	var created struct {
		Username           string
		MustChangePassword bool
		IsSystem           bool
	}
	err = db.Raw(`SELECT u.username, u.must_change_password, r.is_system FROM app_user u JOIN role r ON r.id = u.role_id`).Scan(&created).Error
	if err != nil || created.Username != "admin" || !created.MustChangePassword || !created.IsSystem {
		t.Errorf("initial administrator: %+v %v", created, err)
	}

	// Los arranques siguientes no crean otro; en producción, la contraseña que
	// sobra es una advertencia.
	logs, err = start(admin, true)
	if err != nil || len(logs) != 1 || logs[0].Level != zapcore.WarnLevel || users() != 1 {
		t.Errorf("a later start in production: err=%v logs=%v users=%d", err, logs, users())
	}
	logs, err = start(admin, false)
	if err != nil || len(logs) != 1 || logs[0].Level != zapcore.InfoLevel {
		t.Errorf("a later start in development: err=%v logs=%v", err, logs)
	}

	// Con usuarios, una contraseña inválida no se usa ni se valida, y sin
	// contraseña no hay nada que avisar.
	admin.Password = "corta"
	if _, err := start(admin, false); err != nil {
		t.Errorf("an unused invalid password must not stop the start: %v", err)
	}
	admin.Password = ""
	if logs, err := start(admin, false); err != nil || len(logs) != 0 {
		t.Errorf("without password and with users: err=%v logs=%v", err, logs)
	}
}
