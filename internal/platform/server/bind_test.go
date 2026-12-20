package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"moravia-control/pkg/apperror"
	"moravia-control/pkg/pagination"

	"github.com/gin-gonic/gin"
)

type testStop struct {
	Name string `json:"name" binding:"required"`
}

type testRequest struct {
	Code  string     `json:"code" binding:"required,max=5"`
	Seats int        `json:"seats" binding:"min=1"`
	Stops []testStop `json:"stops" binding:"required,dive"`
}

func bindingRoute(s *Server, path string, extra ...gin.HandlerFunc) {
	handlers := append(extra, func(c *gin.Context) {
		var req testRequest
		if !BindJSON(c, &req) {
			return
		}
		c.JSON(http.StatusOK, req)
	})
	s.API().POST(path, handlers...)
}

func TestBindJSON(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	bindingRoute(s, "/routes")

	valid := doRequest(s, http.MethodPost, "/api/v1/routes", strings.NewReader(`{"code":"R1","seats":40,"stops":[{"name":"Lima"}]}`), nil)
	if valid.Code != http.StatusOK {
		t.Errorf("a valid request must pass: %d %s", valid.Code, valid.Body.String())
	}

	invalid := doRequest(s, http.MethodPost, "/api/v1/routes", strings.NewReader(`{"code":"ABCDEFG","seats":0,"stops":[{"name":""}]}`), nil)
	body := readError(t, invalid)
	if invalid.Code != http.StatusBadRequest || body.Code != apperror.CodeInvalidData {
		t.Fatalf("status=%d body=%+v", invalid.Code, body)
	}
	var details struct {
		Details []apperror.InvalidField `json:"details"`
	}
	_ = json.Unmarshal(invalid.Body.Bytes(), &details)
	want := []apperror.InvalidField{
		{Field: "code", Rule: "max", Param: "5"},
		{Field: "seats", Rule: "min", Param: "1"},
		{Field: "stops[0].name", Rule: "required"},
	}
	if len(details.Details) != len(want) {
		t.Fatalf("details = %+v", details.Details)
	}
	for i, w := range want {
		if details.Details[i] != w {
			t.Errorf("field %d = %+v, want %+v", i, details.Details[i], w)
		}
	}

	cases := map[string]struct {
		body, code, field string
	}{
		"malformed JSON": {`{"code":`, apperror.CodeInvalidJSON, ""},
		"empty body":     {``, apperror.CodeInvalidJSON, ""},
		"wrong type":     {`{"seats":"ten"}`, apperror.CodeInvalidData, `"field":"seats"`},
	}
	for name, tc := range cases {
		resp := doRequest(s, http.MethodPost, "/api/v1/routes", strings.NewReader(tc.body), nil)
		if body := readError(t, resp); resp.Code != http.StatusBadRequest || body.Code != tc.code ||
			!strings.Contains(resp.Body.String(), tc.field) {
			t.Errorf("%s: status=%d body=%s", name, resp.Code, resp.Body.String())
		}
	}
}

func TestBindJSONRejectsUnknownFields(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	bindingRoute(s, "/strict")

	cases := map[string]struct {
		body, field, rule string
	}{
		"unknown field":         {`{"code":"R1","seats":40,"stops":[{"name":"Lima"}],"driver":"x"}`, "driver", "unknown"},
		"unknown nested field":  {`{"code":"R1","seats":40,"stops":[{"name":"Lima","km":3}]}`, "km", "unknown"},
		"validation still runs": {`{"code":"R1","seats":0,"stops":[{"name":"Lima"}]}`, "seats", "min"},
	}
	for name, tc := range cases {
		resp := doRequest(s, http.MethodPost, "/api/v1/strict", strings.NewReader(tc.body), nil)
		var body struct {
			Code    string                  `json:"code"`
			Details []apperror.InvalidField `json:"details"`
		}
		_ = json.Unmarshal(resp.Body.Bytes(), &body)
		if resp.Code != http.StatusBadRequest || body.Code != apperror.CodeInvalidData || len(body.Details) != 1 ||
			body.Details[0].Field != tc.field || body.Details[0].Rule != tc.rule {
			t.Errorf("%s: status=%d body=%s", name, resp.Code, resp.Body.String())
		}
	}
}

func TestBindJSONRejectsTrailingData(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	bindingRoute(s, "/trailing")

	valid := `{"code":"R1","seats":40,"stops":[{"name":"Lima"}]}`
	if resp := doRequest(s, http.MethodPost, "/api/v1/trailing", strings.NewReader(valid+" \n\t"), nil); resp.Code != http.StatusOK {
		t.Errorf("trailing whitespace must be accepted: %d %s", resp.Code, resp.Body.String())
	}
	for name, body := range map[string]string{
		"second object": valid + `{"code":"R2"}`,
		"garbage":       valid + " basura",
		"array":         valid + "[]",
	} {
		resp := doRequest(s, http.MethodPost, "/api/v1/trailing", strings.NewReader(body), nil)
		if readError(t, resp).Code != apperror.CodeInvalidJSON || resp.Code != http.StatusBadRequest {
			t.Errorf("%s: status=%d body=%s", name, resp.Code, resp.Body.String())
		}
	}
}

func TestBindQuery(t *testing.T) {
	s, _ := newTestServer(t, Config{})
	s.API().GET("/list", func(c *gin.Context) {
		var req pagination.Request
		if !BindQuery(c, &req) {
			return
		}
		c.JSON(http.StatusOK, req)
	})

	resp := doRequest(s, http.MethodGet, "/api/v1/list?page=2&limit=20&sort=name:desc", nil, nil)
	var req pagination.Request
	_ = json.Unmarshal(resp.Body.Bytes(), &req)
	if resp.Code != http.StatusOK || req != (pagination.Request{Page: 2, Limit: 20, Sort: "name:desc"}) {
		t.Errorf("status=%d request=%+v", resp.Code, req)
	}

	if invalid := doRequest(s, http.MethodGet, "/api/v1/list?page=two", nil, nil); invalid.Code != http.StatusBadRequest {
		t.Errorf("an invalid number in the query must return 400, got %d", invalid.Code)
	}
}

func TestBodyLimit(t *testing.T) {
	s, _ := newTestServer(t, Config{MaxBodySize: 64})
	bindingRoute(s, "/normal")
	bindingRoute(s, "/large", BodyLimit(1<<10))

	body := `{"code":"R1","seats":1,"stops":[{"name":"` + strings.Repeat("a", 100) + `"}]}`

	global := doRequest(s, http.MethodPost, "/api/v1/normal", strings.NewReader(body), nil)
	if resp := readError(t, global); global.Code != http.StatusRequestEntityTooLarge ||
		resp.Code != "BODY_TOO_LARGE" || resp.Message != "El cuerpo supera el máximo de 64 B" {
		t.Errorf("global limit: status=%d body=%+v", global.Code, resp)
	}

	raised := doRequest(s, http.MethodPost, "/api/v1/large", strings.NewReader(body), nil)
	if raised.Code != http.StatusOK {
		t.Errorf("a route with a larger BodyLimit must accept the body even above the global one: %d %s", raised.Code, raised.Body.String())
	}

	exceeded := doRequest(s, http.MethodPost, "/api/v1/large", strings.NewReader(strings.Repeat(" ", 2<<10)+body), nil)
	if resp := readError(t, exceeded); exceeded.Code != http.StatusRequestEntityTooLarge || resp.Message != "El cuerpo supera el máximo de 1 KB" {
		t.Errorf("route limit: status=%d body=%+v", exceeded.Code, resp)
	}
}

func TestFormatSize(t *testing.T) {
	cases := map[int64]string{1 << 20: "1 MB", 512 << 10: "512 KB", 2 << 30: "2 GB", 1500: "1500 B", 64: "64 B"}
	for bytes, want := range cases {
		if got := formatSize(bytes); got != want {
			t.Errorf("formatSize(%d) = %q, want %q", bytes, got, want)
		}
	}
}
