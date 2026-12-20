package security_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"moravia-control/internal/platform/security"
	"moravia-control/internal/platform/server"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

var cfg = security.Config{TokenSecret: strings.Repeat("s", 32)}

func TestAccessTokenRoundTrip(t *testing.T) {
	tokens := security.NewTokens(cfg)
	userID, sessionID := uuid.New(), uuid.New()

	token, expiresAt, err := tokens.Issue(userID, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if until := time.Until(expiresAt); until < 14*time.Minute || until > 15*time.Minute {
		t.Errorf("expires in %s, want about 15m", until)
	}
	claims, err := tokens.Verify(token)
	if err != nil || claims.UserID != userID || claims.SessionID != sessionID {
		t.Errorf("claims = %+v %v", claims, err)
	}
}

func TestAccessTokenRejections(t *testing.T) {
	tokens := security.NewTokens(cfg)
	token, _, err := tokens.Issue(uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}

	short := security.NewTokens(security.Config{TokenSecret: cfg.TokenSecret, AccessTokenTTL: time.Millisecond})
	expired, _, _ := short.Issue(uuid.New(), uuid.New())
	time.Sleep(1100 * time.Millisecond) // el vencimiento se mide en segundos
	if _, err := short.Verify(expired); !errors.Is(err, security.ErrTokenExpired) {
		t.Errorf("an expired token: want ErrTokenExpired, got %v", err)
	}

	other := security.NewTokens(security.Config{TokenSecret: strings.Repeat("x", 32)})
	unsigned, _ := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.MapClaims{"sub": uuid.NewString()}).SignedString(jwt.UnsafeAllowNoneSignatureType)
	cases := map[string]string{
		"tampered":       token[:len(token)-2] + "xx",
		"another secret": func() string { s, _, _ := other.Issue(uuid.New(), uuid.New()); return s }(),
		"alg none":       unsigned,
		"garbage":        "not-a-token",
	}
	for name, raw := range cases {
		if _, err := tokens.Verify(raw); !errors.Is(err, security.ErrInvalidToken) {
			t.Errorf("%s: want ErrInvalidToken, got %v", name, err)
		}
	}
}

func TestRefreshToken(t *testing.T) {
	sessionID := uuid.New()
	token, hash, err := security.NewRefreshToken(sessionID)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := security.ParseRefreshToken(token)
	if err != nil || parsed.SessionID != sessionID || parsed.SecretHash != hash {
		t.Errorf("parsed = %+v %v", parsed, err)
	}
	if strings.Contains(hash, strings.Split(token, ".")[1]) {
		t.Error("the hash must not contain the secret")
	}
	second, _, _ := security.NewRefreshToken(sessionID)
	if second == token {
		t.Error("two refresh tokens must differ")
	}
	for _, bad := range []string{"", "a.b.c", sessionID.String() + ".", "x.abc"} {
		if _, err := security.ParseRefreshToken(bad); !errors.Is(err, security.ErrInvalidToken) {
			t.Errorf("ParseRefreshToken(%q): want ErrInvalidToken, got %v", bad, err)
		}
	}
}

func TestPrincipalCan(t *testing.T) {
	p := security.Principal{Permissions: []string{"roles.view", "users.view"}}
	if !p.Can("users.view") || p.Can("users.manage") {
		t.Error("Can must check the sorted list")
	}
	if !(security.Principal{AllPermissions: true}).Can("anything") {
		t.Error("a system role has every permission")
	}
}

// fakeLoader devuelve el principal configurado con los datos del token.
type fakeLoader struct {
	principal security.Principal
	err       error
}

func (f fakeLoader) LoadPrincipal(_ context.Context, claims security.Claims) (security.Principal, error) {
	if f.err != nil {
		return security.Principal{}, f.err
	}
	p := f.principal
	p.UserID, p.SessionID = claims.UserID, claims.SessionID
	return p, nil
}

func newServer(t *testing.T, loader security.PrincipalLoader) (*server.Server, string) {
	t.Helper()
	tokens := security.NewTokens(cfg)
	srv, err := server.New(server.Config{}, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	authed := srv.API().Group("", security.Authenticate(tokens, loader))
	authed.GET("/me", func(c *gin.Context) {
		p, _ := security.PrincipalFrom(c.Request.Context())
		c.JSON(http.StatusOK, gin.H{"user_id": p.UserID})
	})
	authed.GET("/users", security.RequirePermission("users.view"), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	token, _, err := tokens.Issue(uuid.New(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	return srv, token
}

func get(srv *server.Server, path, authorization string) (int, string) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1"+path, nil)
	if authorization != "" {
		req.Header.Set("Authorization", authorization)
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var body struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body.Code
}

func TestAuthenticate(t *testing.T) {
	srv, token := newServer(t, fakeLoader{})

	if status, _ := get(srv, "/me", "Bearer "+token); status != http.StatusOK {
		t.Errorf("a valid token: status %d", status)
	}
	cases := map[string]struct {
		authorization string
		code          string
	}{
		"no header":     {"", "UNAUTHENTICATED"},
		"not Bearer":    {token, "UNAUTHENTICATED"},
		"invalid token": {"Bearer nope", "INVALID_TOKEN"},
	}
	for name, tc := range cases {
		if status, code := get(srv, "/me", tc.authorization); status != http.StatusUnauthorized || code != tc.code {
			t.Errorf("%s: status=%d code=%s, want 401 %s", name, status, code, tc.code)
		}
	}

	failing, token := newServer(t, fakeLoader{err: security.ErrInvalidToken.WithData("reason", "revoked")})
	if status, code := get(failing, "/me", "Bearer "+token); status != http.StatusUnauthorized || code != "INVALID_TOKEN" {
		t.Errorf("the loader error must reach the client: %d %s", status, code)
	}
}

func TestRequirePermission(t *testing.T) {
	cases := map[string]struct {
		principal security.Principal
		status    int
		code      string
	}{
		"has it":           {security.Principal{Permissions: []string{"users.view"}}, http.StatusNoContent, ""},
		"system role":      {security.Principal{AllPermissions: true}, http.StatusNoContent, ""},
		"lacks it":         {security.Principal{Permissions: []string{"roles.view"}}, http.StatusForbidden, "PERMISSION_DENIED"},
		"pending password": {security.Principal{AllPermissions: true, MustChangePassword: true}, http.StatusForbidden, "PASSWORD_CHANGE_REQUIRED"},
	}
	for name, tc := range cases {
		srv, token := newServer(t, fakeLoader{principal: tc.principal})
		if status, code := get(srv, "/users", "Bearer "+token); status != tc.status || code != tc.code {
			t.Errorf("%s: status=%d code=%q, want %d %q", name, status, code, tc.status, tc.code)
		}
	}
}
