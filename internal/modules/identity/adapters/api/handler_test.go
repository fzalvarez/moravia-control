package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"moravia-control/internal/modules/identity"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"
	"moravia-control/internal/testutil"

	"go.uber.org/zap"
	"gorm.io/gorm"
)

const (
	testTokenSecret   = "0123456789abcdef0123456789abcdef"
	refreshCookieName = "moravia_control_refresh_token"
)

type env struct {
	srv *server.Server
	db  *gorm.DB
}

// newEnv arma identity como app, sobre una base de prueba, con un
// administrador creado como lo hace cmd/admin: ana.torres / Definitiva456.
func newEnv(t *testing.T, auth security.Config) env {
	t.Helper()
	db := testutil.DB(t)
	tokens := security.NewTokens(auth)
	identities := identity.New(identity.Dependencies{
		DB: db, Transactions: database.NewTransactions(db), Tokens: tokens, Auth: auth, Catalog: identity.Permissions,
	})
	_, err := identities.CreateAdministrator(context.Background(), identity.AdministratorInput{
		FirstName: "Ana", LastName: "Torres", Username: "Ana.Torres", Email: "ana@empresa.com", Password: "Definitiva456",
	})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := server.New(server.Config{}, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	identities.Register(srv.Routes(security.Authenticate(tokens, identities.Principals())))
	return env{srv: srv, db: db}
}

type response struct {
	status  int
	body    map[string]any
	raw     string
	cookies []*http.Cookie
}

// refreshCookie devuelve la cookie del refresh token que dejó la respuesta, o
// nil si no dejó ninguna.
func (r response) refreshCookie() *http.Cookie {
	for _, c := range r.cookies {
		if c.Name == refreshCookieName {
			return c
		}
	}
	return nil
}

// cleared dice si la respuesta le pidió al navegador borrar la cookie.
func (r response) cleared() bool {
	c := r.refreshCookie()
	return c != nil && c.Value == "" && c.MaxAge < 0
}

// call hace una petición con el token indicado ("" sin Authorization).
func (e env) call(t *testing.T, method, path, token, body string) response {
	t.Helper()
	return e.send(t, method, path, token, body, nil)
}

// send es call con la cookie del refresh token (nil: sin cookie).
func (e env) send(t *testing.T, method, path, token, body string, cookie *http.Cookie) response {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	var parsed map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	return response{status: rec.Code, body: parsed, raw: rec.Body.String(), cookies: rec.Result().Cookies()}
}

func (e env) login(t *testing.T, username, password string) response {
	t.Helper()
	return e.call(t, http.MethodPost, "/api/v1/auth/login", "", `{"username": "`+username+`", "password": "`+password+`"}`)
}

func (e env) refresh(t *testing.T, cookie *http.Cookie) response {
	t.Helper()
	return e.send(t, http.MethodPost, "/api/v1/auth/refresh", "", "", cookie)
}

func (e env) logout(t *testing.T, cookie *http.Cookie) response {
	t.Helper()
	return e.send(t, http.MethodPost, "/api/v1/auth/logout", "", "", cookie)
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

func object(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func TestIdentityRoutes(t *testing.T) {
	e := newEnv(t, security.Config{TokenSecret: testTokenSecret})
	var adminToken, roleID, userID, supportToken string
	var adminRefresh, supportRefresh *http.Cookie

	t.Run("administrator", func(t *testing.T) {
		// El login devuelve solo el access token y si debe cambiar la contraseña;
		// el refresh token queda en una cookie que JavaScript no puede leer.
		resp := e.login(t, "ANA.TORRES", "Definitiva456")
		if resp.status != http.StatusOK || len(resp.body) != 2 || str(resp.body["access_token"]) == "" ||
			resp.body["must_change_password"] != false {
			t.Fatalf("status=%d body=%s", resp.status, resp.raw)
		}
		adminToken, adminRefresh = str(resp.body["access_token"]), resp.refreshCookie()
		if c := adminRefresh; c == nil || c.Value == "" || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode ||
			c.Path != "/api/v1/auth" || c.Secure || c.MaxAge < 7*24*3600-60 {
			t.Fatalf("refresh cookie: %+v", c)
		}

		// El perfil trae solo lo que el front usa.
		me := e.call(t, http.MethodGet, "/api/v1/me", adminToken, "")
		user, role := object(me.body["user"]), object(me.body["role"])
		permissions, _ := me.body["permissions"].([]any)
		if me.status != http.StatusOK || len(me.body) != 4 || len(user) != 4 || user["username"] != "ana.torres" ||
			len(role) != 1 || role["name"] != "Administrador" || len(permissions) != len(identity.Permissions) ||
			me.body["must_change_password"] != false {
			t.Errorf("me: status=%d body=%s", me.status, me.raw)
		}
		if resp := e.call(t, http.MethodGet, "/api/v1/permissions", adminToken, ""); resp.status != http.StatusOK {
			t.Errorf("permissions: status=%d body=%s", resp.status, resp.raw)
		}
	})

	t.Run("roles and users", func(t *testing.T) {
		resp := e.call(t, http.MethodPost, "/api/v1/roles", adminToken, `{"name": "Soporte", "permissions": ["users.view"]}`)
		if resp.status != http.StatusCreated {
			t.Fatalf("create role: status=%d body=%s", resp.status, resp.raw)
		}
		roleID = str(resp.body["id"])
		if resp := e.call(t, http.MethodPost, "/api/v1/roles", adminToken, `{"name": "X", "permissions": ["tenants.view"]}`); !strings.Contains(resp.raw, `"field":"permissions[0]","rule":"permission"`) {
			t.Errorf("an unknown permission: status=%d body=%s", resp.status, resp.raw)
		}
		body := `{"first_name": "Luis", "last_name": "Quispe", "username": "luis", "password": "Temporal123", "role_id": "` + roleID + `"}`
		resp = e.call(t, http.MethodPost, "/api/v1/users", adminToken, body)
		if resp.status != http.StatusCreated || resp.body["must_change_password"] != true {
			t.Fatalf("create user: status=%d body=%s", resp.status, resp.raw)
		}
		if strings.Contains(resp.raw, "password_hash") || strings.Contains(resp.raw, "$2a$") {
			t.Errorf("the password hash must never be returned: %s", resp.raw)
		}
		userID = str(resp.body["id"])
		if resp := e.call(t, http.MethodPost, "/api/v1/users", adminToken, body); resp.body["code"] != "USERNAME_ALREADY_EXISTS" {
			t.Errorf("a repeated username: status=%d body=%s", resp.status, resp.raw)
		}
		if page := e.call(t, http.MethodGet, "/api/v1/users?q=quis", adminToken, ""); page.body["total_items"] != float64(1) {
			t.Errorf("list: status=%d body=%s", page.status, page.raw)
		}
	})

	t.Run("support session", func(t *testing.T) {
		resp := e.login(t, "luis", "Temporal123")
		if resp.status != http.StatusOK || resp.body["must_change_password"] != true {
			t.Fatalf("login: status=%d body=%s", resp.status, resp.raw)
		}
		supportToken = str(resp.body["access_token"])
		if resp := e.call(t, http.MethodGet, "/api/v1/users", supportToken, ""); resp.body["code"] != "PASSWORD_CHANGE_REQUIRED" {
			t.Errorf("before changing the password: status=%d body=%s", resp.status, resp.raw)
		}
		change := `{"current_password": "Temporal123", "new_password": "Definitiva456"}`
		if resp := e.call(t, http.MethodPatch, "/api/v1/me/password", supportToken, change); resp.status != http.StatusNoContent {
			t.Fatalf("change: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := e.call(t, http.MethodGet, "/api/v1/users", supportToken, ""); resp.status != http.StatusOK {
			t.Errorf("users.view: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := e.call(t, http.MethodPost, "/api/v1/roles", supportToken, `{"name": "Otro", "permissions": ["users.view"]}`); resp.body["code"] != "PERMISSION_DENIED" {
			t.Errorf("without roles.manage: status=%d body=%s", resp.status, resp.raw)
		}
		resp = e.login(t, "luis", "Definitiva456")
		supportToken, supportRefresh = str(resp.body["access_token"]), resp.refreshCookie()
	})

	t.Run("refresh and logout", func(t *testing.T) {
		resp := e.refresh(t, supportRefresh)
		rotated := resp.refreshCookie()
		if resp.status != http.StatusOK || len(resp.body) != 1 || str(resp.body["access_token"]) == "" ||
			rotated == nil || rotated.Value == supportRefresh.Value {
			t.Fatalf("refresh: status=%d body=%s cookie=%+v", resp.status, resp.raw, rotated)
		}
		refreshed := str(resp.body["access_token"])

		// Otra pestaña llega enseguida con la cookie anterior: recibe un access
		// token y no se rota de nuevo.
		if tab := e.refresh(t, supportRefresh); tab.status != http.StatusOK || str(tab.body["access_token"]) == "" || tab.refreshCookie() != nil {
			t.Errorf("a concurrent refresh: status=%d body=%s cookies=%v", tab.status, tab.raw, tab.cookies)
		}

		// Pasado el margen, la cookie anterior es un reuso: la sesión se cierra y
		// la cookie se borra.
		if err := e.db.Exec(`UPDATE user_session SET last_used_at = last_used_at - interval '1 minute'`).Error; err != nil {
			t.Fatal(err)
		}
		if resp := e.refresh(t, supportRefresh); resp.status != http.StatusUnauthorized || resp.body["code"] != "REFRESH_TOKEN_REUSED" || !resp.cleared() {
			t.Errorf("a rotated token: status=%d body=%s cookies=%v", resp.status, resp.raw, resp.cookies)
		}
		if resp := e.call(t, http.MethodGet, "/api/v1/me", refreshed, ""); resp.body["code"] != "SESSION_EXPIRED" {
			t.Errorf("after a reuse the session is closed: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := e.refresh(t, rotated); resp.body["code"] != "SESSION_EXPIRED" || !resp.cleared() {
			t.Errorf("the newest cookie of a closed session: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := e.refresh(t, nil); resp.status != http.StatusUnauthorized || resp.body["code"] != "UNAUTHENTICATED" {
			t.Errorf("without the cookie: status=%d body=%s", resp.status, resp.raw)
		}

		if resp := e.logout(t, adminRefresh); resp.status != http.StatusNoContent || !resp.cleared() {
			t.Fatalf("logout: status=%d body=%s cookies=%v", resp.status, resp.raw, resp.cookies)
		}
		if resp := e.call(t, http.MethodGet, "/api/v1/me", adminToken, ""); resp.body["code"] != "SESSION_EXPIRED" {
			t.Errorf("after logout: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := e.logout(t, nil); resp.status != http.StatusNoContent || !resp.cleared() {
			t.Errorf("logout without the cookie: status=%d body=%s", resp.status, resp.raw)
		}
		adminToken = str(e.login(t, "ana.torres", "Definitiva456").body["access_token"])
	})

	t.Run("protections", func(t *testing.T) {
		me := e.call(t, http.MethodGet, "/api/v1/me", adminToken, "")
		adminID := str(object(me.body["user"])["id"])
		adminRole := str(e.call(t, http.MethodGet, "/api/v1/users/"+adminID, adminToken, "").body["role_id"])
		cases := map[string]struct {
			method, path, body, code string
		}{
			"role with active users": {http.MethodPatch, "/api/v1/roles/" + roleID + "/status", `{"is_active": false}`, "ROLE_IN_USE"},
			"edit the system role":   {http.MethodPatch, "/api/v1/roles/" + adminRole, `{"name": "Jefe"}`, "SYSTEM_ROLE_READ_ONLY"},
			"deactivate myself":      {http.MethodPatch, "/api/v1/users/" + adminID + "/status", `{"is_active": false}`, "SELF_DEACTIVATION"},
			"last administrator":     {http.MethodPatch, "/api/v1/users/" + adminID, `{"role_id": "` + roleID + `"}`, "LAST_ADMINISTRATOR"},
			"unknown field":          {http.MethodPatch, "/api/v1/users/" + userID, `{"locations": []}`, "INVALID_DATA"},
		}
		for name, tc := range cases {
			if resp := e.call(t, tc.method, tc.path, adminToken, tc.body); resp.body["code"] != tc.code {
				t.Errorf("%s: status=%d body=%s", name, resp.status, resp.raw)
			}
		}
		_ = supportToken
	})

	t.Run("history", func(t *testing.T) {
		resp := e.call(t, http.MethodGet, "/api/v1/users/"+userID+"/history", adminToken, "")
		items, _ := resp.body["items"].([]any)
		var actions, actors []string
		for _, item := range items {
			entry, _ := item.(map[string]any)
			actions = append(actions, str(entry["action"]))
			actors = append(actors, str(entry["actor_name"]))
		}
		want := []string{"refresh_reused", "login", "password_change", "login", "create"}
		if resp.status != http.StatusOK || !slices.Equal(actions, want) {
			t.Errorf("status=%d actions=%v, want %v", resp.status, actions, want)
		}
		// Quien actuó: nadie en el reuso (petición sin sesión), el propio usuario
		// al entrar y al cambiar su contraseña, y el administrador que lo creó.
		wantActors := []string{"", "luis", "luis", "luis", "ana.torres"}
		if !slices.Equal(actors, wantActors) {
			t.Errorf("actor_name = %q, want %q", actors, wantActors)
		}

		// El logout llega sin sesión: el actor sale del usuario de la cookie.
		me := e.call(t, http.MethodGet, "/api/v1/me", adminToken, "")
		adminID := str(object(me.body["user"])["id"])
		admin := e.call(t, http.MethodGet, "/api/v1/users/"+adminID+"/history", adminToken, "")
		adminItems, _ := admin.body["items"].([]any)
		found := false
		for _, item := range adminItems {
			entry, _ := item.(map[string]any)
			if entry["action"] == "logout" {
				found = entry["actor_name"] == "ana.torres" && entry["actor_id"] == adminID
			}
		}
		if !found {
			t.Errorf("the logout must name its user: %s", admin.raw)
		}
	})

	t.Run("lockout", func(t *testing.T) {
		var last response
		for range 5 {
			last = e.login(t, "luis", "Incorrecta1")
		}
		if last.status != http.StatusForbidden || last.body["code"] != "ACCOUNT_LOCKED" {
			t.Errorf("after 5 failures: status=%d body=%s", last.status, last.raw)
		}
		if resp := e.login(t, "luis", "Definitiva456"); resp.body["code"] != "ACCOUNT_LOCKED" {
			t.Errorf("a locked account rejects even the right password: %s", resp.raw)
		}
		if resp := e.login(t, "nadie", "Incorrecta1"); resp.body["code"] != "INVALID_CREDENTIALS" {
			t.Errorf("an unknown user answers like a wrong password: %s", resp.raw)
		}
	})
}

// En producción la cookie del refresh token solo viaja por HTTPS.
func TestSecureRefreshCookie(t *testing.T) {
	e := newEnv(t, security.Config{TokenSecret: testTokenSecret, SecureCookies: true})
	resp := e.login(t, "ana.torres", "Definitiva456")
	if c := resp.refreshCookie(); resp.status != http.StatusOK || c == nil || !c.Secure || !c.HttpOnly {
		t.Errorf("login: status=%d cookie=%+v", resp.status, c)
	}
	if resp := e.logout(t, resp.refreshCookie()); resp.status != http.StatusNoContent || !resp.cleared() || !resp.refreshCookie().Secure {
		t.Errorf("logout: status=%d cookies=%v", resp.status, resp.cookies)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t, security.Config{TokenSecret: testTokenSecret, LoginRateLimit: server.Limit{Requests: 2, Period: time.Minute}})
	for i, want := range []int{http.StatusUnauthorized, http.StatusUnauthorized, http.StatusTooManyRequests} {
		if resp := e.login(t, "nadie", "Incorrecta1"); resp.status != want {
			t.Errorf("attempt %d: status=%d, want %d", i+1, resp.status, want)
		}
	}
}
