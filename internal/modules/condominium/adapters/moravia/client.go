// Package moravia habla con moravia-backend: su API interna (specs 015 y 019)
// y las direcciones públicas de cada condominio, para verificarlas.
package moravia

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/condominium/ports"
	"moravia-control/pkg/apperror"
)

var _ ports.Moravia = (*Client)(nil)

// Config es la conexión con la API interna. moravia-control la llama por la
// red interna de Docker (BaseURL http://moravia-backend:8000) con el Host de
// la API interna (control-api.<dominio>), sin pasar por Caddy.
type Config struct {
	BaseURL string
	Host    string
	Token   string
	Timeout time.Duration // el alta migra una base: puede tardar
}

// Client es el cliente de la API interna.
type Client struct {
	cfg  Config
	http *http.Client
}

func NewClient(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 2 * time.Minute
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	return &Client{cfg: cfg, http: &http.Client{Timeout: cfg.Timeout}}
}

// --- Formato de la API interna -------------------------------------------------

type actorJSON struct {
	ID     string `json:"id"`
	Nombre string `json:"nombre"`
}

type suspensionJSON struct {
	Motivo      string    `json:"motivo"`
	ActorNombre string    `json:"actor_nombre"`
	Desde       time.Time `json:"desde"`
}

type condominioJSON struct {
	Slug                  string          `json:"slug"`
	Nombre                *string         `json:"nombre"`
	Estado                string          `json:"estado"`
	CantidadDepartamentos *int            `json:"cantidad_departamentos"`
	BaseDisponible        bool            `json:"base_disponible"`
	CreadoEn              time.Time       `json:"creado_en"`
	Suspension            *suspensionJSON `json:"suspension"`
}

func (c condominioJSON) toDomain() domain.Remote {
	r := domain.Remote{
		Slug: c.Slug, Status: c.Estado, Departments: c.CantidadDepartamentos,
		DatabaseAvailable: c.BaseDisponible, CreatedAt: c.CreadoEn,
	}
	if c.Nombre != nil {
		r.Name = *c.Nombre
	}
	if c.Suspension != nil {
		r.Suspension = &domain.Suspension{Reason: c.Suspension.Motivo, ActorName: c.Suspension.ActorNombre, Since: c.Suspension.Desde}
	}
	return r
}

type accesoJSON struct {
	Usuario          string    `json:"usuario"`
	CodigoActivacion string    `json:"codigo_activacion"`
	CodigoExpira     time.Time `json:"codigo_expira"`
}

func (a accesoJSON) toDomain() domain.AdminAccess {
	return domain.AdminAccess{Username: a.Usuario, ActivationCode: a.CodigoActivacion, ExpiresAt: a.CodigoExpira}
}

type errorJSON struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// --- Operaciones ---------------------------------------------------------------

func (c *Client) List(ctx context.Context) ([]domain.Remote, error) {
	var out []condominioJSON
	if err := c.do(ctx, http.MethodGet, "/interno/v1/condominios", nil, &out); err != nil {
		return nil, err
	}
	list := make([]domain.Remote, len(out))
	for i, r := range out {
		list[i] = r.toDomain()
	}
	return list, nil
}

func (c *Client) Get(ctx context.Context, slug string) (domain.Remote, error) {
	var out condominioJSON
	if err := c.do(ctx, http.MethodGet, "/interno/v1/condominios/"+url.PathEscape(slug), nil, &out); err != nil {
		return domain.Remote{}, err
	}
	return out.toDomain(), nil
}

func (c *Client) Create(ctx context.Context, req ports.CreateRequest) (ports.CreateResult, error) {
	body := map[string]any{
		"slug":   req.Slug,
		"nombre": req.Name,
		"administrador": map[string]string{
			"usuario": req.AdminUsername, "nombres": req.AdminFirstNames, "apellidos": req.AdminLastNames,
		},
		"actor": actorJSON{ID: req.Actor.ID, Nombre: req.Actor.Name},
	}
	if req.DatosPeruAPIKey != "" {
		body["datosperu_api_key"] = req.DatosPeruAPIKey
	}
	if req.DeepSeekAPIKey != "" {
		body["deepseek_api_key"] = req.DeepSeekAPIKey
	}
	var out struct {
		Condominio  condominioJSON `json:"condominio"`
		Direcciones struct {
			Administracion string `json:"administracion"`
			Portal         string `json:"portal"`
			API            string `json:"api"`
		} `json:"direcciones"`
		Administrador accesoJSON `json:"administrador"`
	}
	if err := c.do(ctx, http.MethodPost, "/interno/v1/condominios", body, &out); err != nil {
		return ports.CreateResult{}, err
	}
	return ports.CreateResult{
		Remote: out.Condominio.toDomain(),
		Addresses: domain.Addresses{
			Admin: out.Direcciones.Administracion, Portal: out.Direcciones.Portal, API: out.Direcciones.API,
		},
		AdminAccess: out.Administrador.toDomain(),
	}, nil
}

func (c *Client) Suspend(ctx context.Context, slug, reason string, actor domain.Actor) (domain.Remote, error) {
	return c.changeState(ctx, slug, "suspender", reason, actor)
}

func (c *Client) Reactivate(ctx context.Context, slug, reason string, actor domain.Actor) (domain.Remote, error) {
	return c.changeState(ctx, slug, "reactivar", reason, actor)
}

func (c *Client) changeState(ctx context.Context, slug, action, reason string, actor domain.Actor) (domain.Remote, error) {
	var out condominioJSON
	body := map[string]any{"motivo": reason, "actor": actorJSON{ID: actor.ID, Nombre: actor.Name}}
	if err := c.do(ctx, http.MethodPost, "/interno/v1/condominios/"+url.PathEscape(slug)+"/"+action, body, &out); err != nil {
		return domain.Remote{}, err
	}
	return out.toDomain(), nil
}

func (c *Client) History(ctx context.Context, slug string) ([]domain.StateChange, error) {
	var out []struct {
		Accion      string    `json:"accion"`
		Motivo      string    `json:"motivo"`
		ActorNombre string    `json:"actor_nombre"`
		CreadoEn    time.Time `json:"creado_en"`
	}
	if err := c.do(ctx, http.MethodGet, "/interno/v1/condominios/"+url.PathEscape(slug)+"/historial", nil, &out); err != nil {
		return nil, err
	}
	list := make([]domain.StateChange, len(out))
	for i, h := range out {
		list[i] = domain.StateChange{Action: h.Accion, Reason: h.Motivo, ActorName: h.ActorNombre, At: h.CreadoEn}
	}
	return list, nil
}

func (c *Client) ResetAdminAccess(ctx context.Context, slug, username string, actor domain.Actor) (domain.AdminAccess, error) {
	var out accesoJSON
	body := map[string]any{"usuario": username, "actor": actorJSON{ID: actor.ID, Nombre: actor.Name}}
	if err := c.do(ctx, http.MethodPost, "/interno/v1/condominios/"+url.PathEscape(slug)+"/acceso-administrador", body, &out); err != nil {
		return domain.AdminAccess{}, err
	}
	return out.toDomain(), nil
}

// do llama a la API interna y traduce sus errores a errores de la aplicación,
// con el mensaje de Moravia (en español, sin secretos).
func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return apperror.Internal("encode moravia request", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.cfg.BaseURL+path, reader)
	if err != nil {
		return apperror.Internal("build moravia request", err)
	}
	if c.cfg.Host != "" {
		req.Host = c.cfg.Host
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return ctx.Err()
		}
		return domain.ErrMoraviaUnavailable.Wrap(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return domain.ErrMoraviaUnavailable.Wrap(err)
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(raw, out); err != nil {
			return apperror.Internal("decode moravia response", err)
		}
		return nil
	}
	var e errorJSON
	_ = json.Unmarshal(raw, &e)
	message := e.Error.Message
	if message == "" {
		message = "Moravia rechazó la operación"
	}
	switch resp.StatusCode {
	case http.StatusNotFound:
		return apperror.NotFound("MORAVIA_NOT_FOUND", message)
	case http.StatusConflict:
		return apperror.Conflict("MORAVIA_CONFLICT", message)
	case http.StatusUnprocessableEntity, http.StatusBadRequest:
		return apperror.BusinessRule("MORAVIA_REJECTED", message)
	case http.StatusUnauthorized:
		return apperror.Internal("moravia rejected the service token (MORAVIA_CONTROL_TOKEN)", fmt.Errorf("status %d", resp.StatusCode))
	case http.StatusServiceUnavailable:
		return apperror.Unavailable("MORAVIA_UNAVAILABLE", message)
	default:
		return domain.ErrMoraviaUnavailable.Wrap(fmt.Errorf("moravia responded %d", resp.StatusCode))
	}
}
