package moravia

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"moravia-control/internal/modules/condominium/domain"
	"moravia-control/internal/modules/condominium/ports"
)

var _ ports.Verifier = (*Verifier)(nil)

// Marcas de la administración y el portal (index.html), para saber que en la
// dirección responde la app correcta y no otra página.
const (
	markerAdmin  = `<meta name="moravia-app" content="administracion"`
	markerPortal = `<meta name="moravia-app" content="portal"`
)

// Verifier comprueba desde el servidor las tres direcciones de un condominio
// (spec 019, FR-008). Los mensajes son para quien configura los dominios.
type Verifier struct {
	http *http.Client
	// Proyectos de Vercel de la administración y el portal, para los mensajes.
	adminProject, portalProject string
	// URL arma la URL de una dirección; en producción, https://<dirección><path>.
	URL func(address, path string) string
}

func NewVerifier(adminProject, portalProject string) *Verifier {
	return &Verifier{
		http:          &http.Client{Timeout: 15 * time.Second},
		adminProject:  adminProject,
		portalProject: portalProject,
		URL:           func(address, path string) string { return "https://" + address + path },
	}
}

// Verify revisa las tres direcciones a la vez.
func (v *Verifier) Verify(ctx context.Context, slug string, a domain.Addresses) []domain.Check {
	checks := []domain.Check{
		{Key: "admin", Address: a.Admin},
		{Key: "portal", Address: a.Portal},
		{Key: "api", Address: a.API},
	}
	var wg sync.WaitGroup
	for i := range checks {
		wg.Add(1)
		go func(c *domain.Check) {
			defer wg.Done()
			switch c.Key {
			case "admin":
				c.OK, c.Detail = v.page(ctx, c.Address, markerAdmin, "la administración", v.adminProject)
			case "portal":
				c.OK, c.Detail = v.page(ctx, c.Address, markerPortal, "el portal", v.portalProject)
			case "api":
				c.OK, c.Detail = v.api(ctx, c.Address, slug)
			}
		}(&checks[i])
	}
	wg.Wait()
	return checks
}

func (v *Verifier) page(ctx context.Context, address, marker, what, project string) (bool, string) {
	status, body, err := v.get(ctx, v.URL(address, "/"))
	if err != nil {
		return false, explain(err)
	}
	if status != http.StatusOK {
		return false, "Responde con un error (" + http.StatusText(status) + "). Revise que el dominio esté agregado en el proyecto " + project + " de Vercel."
	}
	if !strings.Contains(body, marker) {
		return false, "Responde, pero no es " + what + " de Moravia. Revise que el dominio esté en el proyecto " + project + " de Vercel y que el registro de Cloudflare apunte a Vercel."
	}
	return true, "Responde " + what + " de Moravia."
}

func (v *Verifier) api(ctx context.Context, address, slug string) (bool, string) {
	status, body, err := v.get(ctx, v.URL(address, "/api/v1/instancia"))
	if err != nil {
		return false, explain(err)
	}
	if status != http.StatusOK {
		return false, "Responde con un error (" + http.StatusText(status) + "). Revise que el registro de Cloudflare apunte al servidor de Moravia."
	}
	var instancia struct {
		Slug string `json:"slug"`
	}
	if json.Unmarshal([]byte(body), &instancia) != nil || instancia.Slug == "" {
		return false, "Responde, pero no es la API de Moravia. Revise que el registro de Cloudflare apunte al servidor de Moravia."
	}
	if instancia.Slug != slug {
		return false, "Responde la API de otro condominio («" + instancia.Slug + "»)."
	}
	return true, "Responde la API del condominio."
}

func (v *Verifier) get(ctx context.Context, url string) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, "", err
	}
	resp, err := v.http.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return 0, "", err
	}
	return resp.StatusCode, string(raw), nil
}

// explain traduce un error de red a un mensaje para quien configura.
func explain(err error) string {
	var dnsErr *net.DNSError
	switch {
	case errors.As(err, &dnsErr):
		return "La dirección todavía no existe. Cree el registro en Cloudflare (puede tardar unos minutos en propagarse)."
	case strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "tls"):
		return "El certificado todavía no está listo. Espere unos minutos y vuelva a verificar."
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout"):
		return "No responde a tiempo. Revise el registro en Cloudflare y vuelva a intentar."
	default:
		return "No responde. Revise el registro en Cloudflare y vuelva a intentar."
	}
}
