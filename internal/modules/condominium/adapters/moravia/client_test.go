package moravia_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"moravia-control/internal/modules/condominium/adapters/moravia"
	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/condominium/ports"
	"moravia-control/pkg/apperror"
)

const token = "secreto-de-servicio-de-moravia-control-0123456789"

func TestClientSendsHostAndTokenAndParsesCreate(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "control-api.odyssoft.com" || r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/interno/v1/condominios" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &got)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"condominio": {"slug": "losolivos", "nombre": "Los Olivos", "estado": "activo",
			"cantidad_departamentos": 0, "base_disponible": true, "creado_en": "2026-12-24T10:00:00Z", "suspension": null},
			"direcciones": {"administracion": "losolivos.odyssoft.com", "portal": "losolivos-portal.odyssoft.com", "api": "losolivos-api.odyssoft.com"},
			"administrador": {"usuario": "admin", "codigo_activacion": "ABC-123", "codigo_expira": "2026-12-27T10:00:00Z"}}`))
	}))
	defer srv.Close()

	c := moravia.NewClient(moravia.Config{BaseURL: srv.URL + "/", Host: "control-api.odyssoft.com", Token: token})
	res, err := c.Create(context.Background(), ports.CreateRequest{
		Slug: "losolivos", Name: "Los Olivos", AdminUsername: "admin", AdminFirstNames: "Rosa", AdminLastNames: "Quispe",
		Actor: domain.Actor{ID: "u-1", Name: "fernando"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Remote.Slug != "losolivos" || res.Remote.Name != "Los Olivos" || *res.Remote.Departments != 0 {
		t.Errorf("remote = %+v", res.Remote)
	}
	if res.AdminAccess.ActivationCode != "ABC-123" || res.Addresses.API != "losolivos-api.odyssoft.com" {
		t.Errorf("result = %+v", res)
	}
	admin := got["administrador"].(map[string]any)
	if got["slug"] != "losolivos" || admin["nombres"] != "Rosa" || got["actor"].(map[string]any)["nombre"] != "fernando" {
		t.Errorf("body = %v", got)
	}
	if _, ok := got["datosperu_api_key"]; ok {
		t.Error("empty optional keys must not be sent")
	}
}

func TestClientTranslatesErrors(t *testing.T) {
	for _, tc := range []struct {
		status int
		kind   apperror.Kind
	}{
		{http.StatusNotFound, apperror.KindNotFound},
		{http.StatusConflict, apperror.KindConflict},
		{http.StatusUnprocessableEntity, apperror.KindBusinessRule},
		{http.StatusServiceUnavailable, apperror.KindUnavailable},
		{http.StatusUnauthorized, apperror.KindInternal},
		{http.StatusBadGateway, apperror.KindUnavailable},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(`{"error": {"code": "X", "message": "La dirección «control» está reservada", "details": []}}`))
		}))
		c := moravia.NewClient(moravia.Config{BaseURL: srv.URL, Token: token})
		_, err := c.Get(context.Background(), "control")
		srv.Close()
		var e *apperror.Error
		if !errors.As(err, &e) || e.Kind() != tc.kind {
			t.Errorf("status %d: err = %v, want kind %v", tc.status, err, tc.kind)
			continue
		}
		if tc.status == http.StatusUnprocessableEntity && e.Message() != "La dirección «control» está reservada" {
			t.Errorf("message = %q, want Moravia's message", e.Message())
		}
	}
}

func TestClientUnreachableIsUnavailable(t *testing.T) {
	c := moravia.NewClient(moravia.Config{BaseURL: "http://127.0.0.1:1", Token: token})
	if _, err := c.List(context.Background()); !errors.Is(err, domain.ErrMoraviaUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

func TestClientStateAndAccess(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/interno/v1/condominios/losolivos/suspender":
			_, _ = w.Write([]byte(`{"slug": "losolivos", "nombre": null, "estado": "suspendido", "cantidad_departamentos": null,
				"base_disponible": false, "creado_en": "2026-12-24T10:00:00Z",
				"suspension": {"motivo": "Falta de pago", "actor_id": "u-1", "actor_nombre": "fernando", "desde": "2026-12-24T11:00:00Z"}}`))
		case "/interno/v1/condominios/losolivos/historial":
			_, _ = w.Write([]byte(`[{"accion": "suspender", "motivo": "Falta de pago", "actor_id": "u-1", "actor_nombre": "fernando", "creado_en": "2026-12-24T11:00:00Z"}]`))
		case "/interno/v1/condominios/losolivos/acceso-administrador":
			_, _ = w.Write([]byte(`{"usuario": "admin", "codigo_activacion": "NEW", "codigo_expira": "2026-12-27T10:00:00Z"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	c := moravia.NewClient(moravia.Config{BaseURL: srv.URL, Token: token})
	ctx, actor := context.Background(), domain.Actor{ID: "u-1", Name: "fernando"}

	r, err := c.Suspend(ctx, "losolivos", "Falta de pago", actor)
	if err != nil || r.Status != domain.StatusSuspended || r.Suspension.Reason != "Falta de pago" || r.Departments != nil {
		t.Errorf("suspend = %+v, %v", r, err)
	}
	h, err := c.History(ctx, "losolivos")
	if err != nil || len(h) != 1 || h[0].Action != "suspender" {
		t.Errorf("history = %+v, %v", h, err)
	}
	a, err := c.ResetAdminAccess(ctx, "losolivos", "admin", actor)
	if err != nil || a.ActivationCode != "NEW" {
		t.Errorf("access = %+v, %v", a, err)
	}
}
