package config

import "go.uber.org/zap/zapcore"

// MoraviaConfig es la conexión con moravia-backend y los datos para configurar
// los dominios de cada condominio (spec 019).
type MoraviaConfig struct {
	// API interna por la red de Docker (http://moravia-backend:8000) con el Host
	// control-api.<DomainBase>. Vacía: las operaciones con Moravia responden 503.
	BackendURL  string
	BackendHost string
	Token       string // MORAVIA_CONTROL_TOKEN: el mismo valor en moravia-backend
	DomainBase  string
	// Para los pasos de configuración: IP del servidor de Moravia (registro A de
	// la API), destino CNAME de Vercel y proyectos de la administración y el portal.
	ServerIP      string
	VercelCNAME   string
	AdminProject  string
	PortalProject string
}

func (r *envReader) moravia() MoraviaConfig {
	domain := r.text("MORAVIA_DOMAIN_BASE", "odyssoft.com")
	cfg := MoraviaConfig{
		BackendURL:    r.text("MORAVIA_BACKEND_URL", ""),
		BackendHost:   r.text("MORAVIA_BACKEND_HOST", "control-api."+domain),
		Token:         r.secret("MORAVIA_CONTROL_TOKEN", minSecretLength),
		DomainBase:    domain,
		ServerIP:      r.text("MORAVIA_SERVER_IP", ""),
		VercelCNAME:   r.text("MORAVIA_VERCEL_CNAME", "cname.vercel-dns.com"),
		AdminProject:  r.text("MORAVIA_VERCEL_ADMIN_PROJECT", "moravia-frontend"),
		PortalProject: r.text("MORAVIA_VERCEL_PORTAL_PROJECT", "moravia-portal"),
	}
	if cfg.BackendURL != "" && cfg.Token == "" {
		if _, ok := r.value("MORAVIA_CONTROL_TOKEN"); !ok {
			r.invalid("MORAVIA_CONTROL_TOKEN", "required", "", "is required when MORAVIA_BACKEND_URL is set")
		}
	}
	return cfg
}

// MarshalLogObject registra la configuración sin el token.
func (c MoraviaConfig) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("backend_url", c.BackendURL)
	enc.AddString("backend_host", c.BackendHost)
	enc.AddBool("token_set", c.Token != "")
	enc.AddString("domain_base", c.DomainBase)
	enc.AddString("server_ip", c.ServerIP)
	enc.AddString("vercel_cname", c.VercelCNAME)
	enc.AddString("admin_project", c.AdminProject)
	enc.AddString("portal_project", c.PortalProject)
	return nil
}
