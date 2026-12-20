package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"moravia-control/internal/modules/customer"
	"moravia-control/internal/modules/customer/application"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/server"
	"moravia-control/internal/testutil"

	"go.uber.org/zap"
)

type response struct {
	status int
	body   map[string]any
	raw    string
}

func newServer(t *testing.T) *server.Server {
	t.Helper()
	db := testutil.DB(t)
	customers := customer.New(db, database.NewTransactions(db))
	srv, err := server.New(server.Config{}, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	customers.Register(srv.Routes(testutil.Session()))
	return srv
}

func call(t *testing.T, srv *server.Server, method, path, permissions, body string) response {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set(testutil.PermissionsHeader, permissions)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	var parsed map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &parsed)
	return response{status: rec.Code, body: parsed, raw: rec.Body.String()}
}

const andinos = `{"tax_id": " 20100047218 ", "legal_name": "Transportes Andinos S.A.C.", "trade_name": "Andinos",
	"contact_name": "Rosa Huamán", "contact_email": "rosa@andinos.pe", "contact_phone": "+51987654321"}`

func TestCustomerRoutes(t *testing.T) {
	srv := newServer(t)
	var id string

	t.Run("create", func(t *testing.T) {
		resp := call(t, srv, http.MethodPost, "/api/v1/customers", "customers.manage", andinos)
		if resp.status != http.StatusCreated || resp.body["tax_id"] != "20100047218" || resp.body["country_code"] != "PE" ||
			resp.body["is_active"] != true {
			t.Fatalf("status=%d body=%s", resp.status, resp.raw)
		}
		id, _ = resp.body["id"].(string)
		if resp := call(t, srv, http.MethodPost, "/api/v1/customers", "customers.manage", andinos); resp.body["code"] != "CUSTOMER_TAX_ID_ALREADY_EXISTS" {
			t.Errorf("a repeated RUC: status=%d body=%s", resp.status, resp.raw)
		}
		invalid := strings.Replace(andinos, "20100047218", "20100047219", 1)
		if resp := call(t, srv, http.MethodPost, "/api/v1/customers", "customers.manage", invalid); !strings.Contains(resp.raw, `"field":"tax_id","rule":"tax_id"`) {
			t.Errorf("a wrong check digit: status=%d body=%s", resp.status, resp.raw)
		}
		phone := strings.Replace(andinos, "+51987654321", "987654321", 1)
		if resp := call(t, srv, http.MethodPost, "/api/v1/customers", "customers.manage", phone); !strings.Contains(resp.raw, `"field":"contact_phone","rule":"startswith","param":"+"`) {
			t.Errorf("a phone without country code: status=%d body=%s", resp.status, resp.raw)
		}
	})

	t.Run("update and status", func(t *testing.T) {
		path := "/api/v1/customers/" + id
		resp := call(t, srv, http.MethodPatch, path, "customers.manage", `{"trade_name": "", "notes": "Cliente desde la feria"}`)
		if resp.status != http.StatusOK || resp.body["trade_name"] != "" || resp.body["notes"] != "Cliente desde la feria" {
			t.Fatalf("patch: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := call(t, srv, http.MethodPatch, path, "customers.manage", `{"legal_name": "  "}`); !strings.Contains(resp.raw, `"field":"legal_name","rule":"required"`) {
			t.Errorf("a blank legal name: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := call(t, srv, http.MethodPatch, path+"/status", "customers.manage", `{"is_active": false}`); resp.body["is_active"] != false {
			t.Errorf("deactivate: status=%d body=%s", resp.status, resp.raw)
		}
		history := call(t, srv, http.MethodGet, path+"/history", "customers.view", "")
		if items, _ := history.body["items"].([]any); len(items) != 3 {
			t.Errorf("want create, update and status_change: %s", history.raw)
		}
	})

	t.Run("list", func(t *testing.T) {
		if resp := call(t, srv, http.MethodGet, "/api/v1/customers?q=andinos&is_active=false", "customers.view", ""); resp.body["total_items"] != float64(1) {
			t.Errorf("search: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := call(t, srv, http.MethodGet, "/api/v1/customers?q=2010004", "customers.view", ""); resp.body["total_items"] != float64(1) {
			t.Errorf("search by RUC: status=%d body=%s", resp.status, resp.raw)
		}
	})

	t.Run("permissions", func(t *testing.T) {
		if resp := call(t, srv, http.MethodPost, "/api/v1/customers", "customers.view", andinos); resp.body["code"] != "PERMISSION_DENIED" {
			t.Errorf("create without customers.manage: status=%d body=%s", resp.status, resp.raw)
		}
		if resp := call(t, srv, http.MethodGet, "/api/v1/customers", "plans.view", ""); resp.body["code"] != "PERMISSION_DENIED" {
			t.Errorf("list without customers.view: status=%d body=%s", resp.status, resp.raw)
		}
	})
}

func TestValidRUC(t *testing.T) {
	for _, ruc := range []string{"20100047218", "20131312955", "10467793549"} {
		if !application.ValidRUC(ruc) {
			t.Errorf("%s must be valid", ruc)
		}
	}
	for _, ruc := range []string{"20100047219", "2010004721", "30100047218", "2010004721A", ""} {
		if application.ValidRUC(ruc) {
			t.Errorf("%s must be invalid", ruc)
		}
	}
}
