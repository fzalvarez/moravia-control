package moravia_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"moravia-control/internal/modules/condominium/adapters/moravia"
	"moravia-control/internal/modules/condominium/domain"
)

func page(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }
}

func verify(t *testing.T, handlers map[string]http.Handler) map[string]domain.Check {
	t.Helper()
	urls := map[string]string{}
	for address, h := range handlers {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		urls[address] = srv.URL
	}
	v := moravia.NewVerifier("moravia-frontend", "moravia-portal")
	v.URL = func(address, path string) string {
		if u, ok := urls[address]; ok {
			return u + path
		}
		return "http://no-existe.invalid" + path
	}
	out := map[string]domain.Check{}
	for _, c := range v.Verify(context.Background(), "losolivos", domain.AddressesFor("losolivos", "odyssoft.com")) {
		out[c.Key] = c
	}
	return out
}

func TestVerifyAllOK(t *testing.T) {
	checks := verify(t, map[string]http.Handler{
		"losolivos.odyssoft.com":        page(`<html><head><meta name="moravia-app" content="administracion" /></head></html>`),
		"losolivos-portal.odyssoft.com": page(`<html><head><meta name="moravia-app" content="portal" /></head></html>`),
		"losolivos-api.odyssoft.com":    page(`{"slug": "losolivos", "nombre": "Los Olivos", "estado": "activo"}`),
	})
	for key, c := range checks {
		if !c.OK {
			t.Errorf("%s: %+v", key, c)
		}
	}
	if len(checks) != 3 {
		t.Errorf("checks = %d", len(checks))
	}
}

func TestVerifyExplainsWhatIsWrong(t *testing.T) {
	checks := verify(t, map[string]http.Handler{
		// El portal donde debería estar la administración: proyecto equivocado en Vercel.
		"losolivos.odyssoft.com": page(`<meta name="moravia-app" content="portal" />`),
		// La API de otro condominio.
		"losolivos-api.odyssoft.com": page(`{"slug": "cedros"}`),
		// El portal no existe (sin servidor).
	})
	if c := checks["admin"]; c.OK || !strings.Contains(c.Detail, "moravia-frontend") {
		t.Errorf("admin = %+v", c)
	}
	if c := checks["api"]; c.OK || !strings.Contains(c.Detail, "cedros") {
		t.Errorf("api = %+v", c)
	}
	if c := checks["portal"]; c.OK || c.Detail == "" {
		t.Errorf("portal = %+v", c)
	}
}

func TestVerifyErrorStatus(t *testing.T) {
	checks := verify(t, map[string]http.Handler{
		"losolivos.odyssoft.com": http.NotFoundHandler(),
		"losolivos-api.odyssoft.com": http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadGateway)
		}),
	})
	if c := checks["admin"]; c.OK || !strings.Contains(c.Detail, "Not Found") {
		t.Errorf("admin = %+v", c)
	}
	if c := checks["api"]; c.OK || !strings.Contains(c.Detail, "Bad Gateway") {
		t.Errorf("api = %+v", c)
	}
}
