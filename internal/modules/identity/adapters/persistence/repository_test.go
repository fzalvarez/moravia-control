package persistence

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/testutil"
	"moravia-control/pkg/pagination"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

type repositories struct {
	db       *gorm.DB
	roles    *RoleRepository
	users    *UserRepository
	sessions *SessionRepository
}

func newRepositories(t *testing.T) repositories {
	t.Helper()
	db := testutil.DB(t)
	return repositories{db: db, roles: NewRoleRepository(db), users: NewUserRepository(db), sessions: NewSessionRepository(db)}
}

func newRole(name string, system bool, permissions ...string) domain.Role {
	at := database.Now()
	return domain.Role{
		ID: uuid.New(), Name: name, Permissions: permissions,
		IsSystem: system, IsActive: true, CreatedAt: at, UpdatedAt: at,
	}
}

func newUser(roleID uuid.UUID, username, email string) domain.User {
	at := database.Now()
	return domain.User{
		ID: uuid.New(), RoleID: roleID, FirstName: "Ana", LastName: "Torres",
		Username: username, Email: email, PasswordHash: "$2a$10$hash", MustChangePassword: true,
		IsActive: true, CreatedAt: at, UpdatedAt: at,
	}
}

func TestRoles(t *testing.T) {
	r := newRepositories(t)
	ctx := context.Background()
	admin := newRole(domain.SystemRoleName, true)
	sales := newRole("Comercial", false, "customers.manage", "contracts.view")
	for _, role := range []domain.Role{admin, sales} {
		if err := r.roles.Create(ctx, role); err != nil {
			t.Fatal(err)
		}
	}

	if got, err := r.roles.GetSystem(ctx); err != nil || got.ID != admin.ID {
		t.Errorf("GetSystem = %+v %v", got, err)
	}
	if got, err := r.roles.Get(ctx, sales.ID); err != nil || !slices.Equal(got.Permissions, sales.Permissions) {
		t.Errorf("Get = %+v %v", got, err)
	}
	if err := r.roles.Create(ctx, newRole("COMERCIAL", false, "x")); !errors.Is(err, domain.ErrRoleNameExists) {
		t.Errorf("a repeated name (any case): want ErrRoleNameExists, got %v", err)
	}
	if err := r.roles.Create(ctx, newRole("Otro sistema", true)); !errors.Is(err, domain.ErrRoleNameExists) {
		t.Errorf("a second system role: want ErrRoleNameExists, got %v", err)
	}
	if _, err := r.roles.Get(ctx, uuid.New()); !errors.Is(err, domain.ErrRoleNotFound) {
		t.Errorf("an unknown role: want ErrRoleNotFound, got %v", err)
	}

	sales.IsActive = false
	if err := r.roles.Update(ctx, sales); err != nil {
		t.Fatal(err)
	}
	inactive := false
	page, err := r.roles.List(ctx, domain.RoleFilter{IsActive: &inactive}, pagination.Request{Sort: "name"})
	if err != nil || page.TotalItems != 1 || page.Items[0].ID != sales.ID {
		t.Errorf("List inactive = %+v %v", page, err)
	}
}

func TestUsers(t *testing.T) {
	r := newRepositories(t)
	ctx := context.Background()
	role := newRole("Soporte", false, "users.view")
	if err := r.roles.Create(ctx, role); err != nil {
		t.Fatal(err)
	}
	if exists, err := r.users.Exists(ctx); err != nil || exists {
		t.Fatalf("Exists without users = %v %v", exists, err)
	}
	ana := newUser(role.ID, "ana.torres", "ana@empresa.com")
	luis := newUser(role.ID, "luis.quispe", "")
	luis.LastName = "Quispe"
	for _, u := range []domain.User{ana, luis} {
		if err := r.users.Create(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	if exists, err := r.users.Exists(ctx); err != nil || !exists {
		t.Errorf("Exists with users = %v %v", exists, err)
	}

	cases := map[string]struct {
		user domain.User
		want error
	}{
		"repeated username":     {newUser(role.ID, "ana.torres", ""), domain.ErrUsernameExists},
		"repeated email (case)": {newUser(role.ID, "otra", "ANA@empresa.com"), domain.ErrEmailExists},
		"unknown role":          {newUser(uuid.New(), "nuevo", ""), domain.ErrRoleNotFound},
	}
	for name, tc := range cases {
		if err := r.users.Create(ctx, tc.user); !errors.Is(err, tc.want) {
			t.Errorf("%s: want %v, got %v", name, tc.want, err)
		}
	}

	if got, err := r.users.GetByUsernameForUpdate(ctx, "luis.quispe"); err != nil || got.ID != luis.ID {
		t.Errorf("GetByUsernameForUpdate = %+v %v", got, err)
	}
	page, err := r.users.List(ctx, domain.UserFilter{Query: "quis"}, pagination.Request{})
	if err != nil || page.TotalItems != 1 || page.Items[0].ID != luis.ID {
		t.Errorf("List q=quis = %+v %v", page, err)
	}
	if count, err := r.users.CountActiveInRole(ctx, role.ID); err != nil || count != 2 {
		t.Errorf("CountActiveInRole = %d %v", count, err)
	}
	if _, err := r.users.Get(ctx, uuid.New()); !errors.Is(err, domain.ErrUserNotFound) {
		t.Errorf("an unknown user: want ErrUserNotFound, got %v", err)
	}
}

func TestSessions(t *testing.T) {
	r := newRepositories(t)
	ctx := context.Background()
	role := newRole("Soporte", false, "users.view", "roles.view")
	user := newUser(role.ID, "ana.torres", "")
	if err := r.roles.Create(ctx, role); err != nil {
		t.Fatal(err)
	}
	if err := r.users.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	at := database.Now()
	open := func(expires time.Time, revoked *time.Time) domain.Session {
		created := expires.Add(-time.Hour)
		s := domain.Session{
			ID: uuid.New(), UserID: user.ID, RefreshTokenHash: uuid.NewString(), IP: "192.0.2.1",
			CreatedAt: created, LastUsedAt: created, ExpiresAt: expires, RevokedAt: revoked,
		}
		if err := r.sessions.Create(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	first, second := open(at.Add(time.Hour), nil), open(at.Add(time.Hour), nil)

	a, err := r.sessions.Access(ctx, first.ID)
	if err != nil || a.UserID != user.ID || a.Username != "ana.torres" || !a.UserIsActive || !a.MustChangePassword ||
		a.RoleID != role.ID || a.RoleIsSystem || !a.RoleIsActive || !slices.Equal(a.Permissions, role.Permissions) {
		t.Fatalf("Access: err=%v %+v", err, a)
	}
	if _, err := r.sessions.Access(ctx, uuid.New()); !errors.Is(err, domain.ErrSessionExpired) {
		t.Errorf("an unknown session: want ErrSessionExpired, got %v", err)
	}

	if err := r.sessions.RevokeUserSessions(ctx, user.ID, second.ID, at); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		session domain.Session
		revoked bool
	}{{first, true}, {second, false}} {
		var s domain.Session
		err := database.NewTransactions(r.db).InTransaction(ctx, func(ctx context.Context) error {
			s, err = r.sessions.GetForUpdate(ctx, tc.session.ID)
			return err
		})
		if err != nil || (s.RevokedAt != nil) != tc.revoked {
			t.Errorf("session %s: err=%v revoked=%v", tc.session.ID, err, s.RevokedAt)
		}
	}

	// Las cerradas o vencidas hace más de un mes se borran; las demás quedan.
	day := 24 * time.Hour
	old := at.Add(-40 * day)
	expired, closed := open(old, nil), open(at.Add(time.Hour), &old)
	deleted, err := r.sessions.DeleteClosed(ctx, at.Add(-30*day))
	if err != nil || deleted != 2 {
		t.Fatalf("deleted=%d err=%v, want 2", deleted, err)
	}
	var left []uuid.UUID
	r.db.Raw(`SELECT id FROM user_session`).Scan(&left)
	if len(left) != 2 || slices.Contains(left, expired.ID) || slices.Contains(left, closed.ID) {
		t.Errorf("left = %v", left)
	}
}
