package config

import (
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"moravia-control/internal/platform/server"
	"moravia-control/pkg/apperror"
)

const codeInvalidConfig = "INVALID_CONFIG"

// envReader lee variables de entorno, valida su tipo y anota los problemas para
// reportarlos todos juntos. Ante un problema devuelve el valor por defecto y
// sigue leyendo.
type envReader struct {
	lookup   func(string) (string, bool)
	problems []string
	fields   []apperror.InvalidField
}

// value devuelve la variable sin espacios; una variable vacía cuenta como no definida.
func (r *envReader) value(name string) (string, bool) {
	value, _ := r.lookup(name)
	value = strings.TrimSpace(value)
	return value, value != ""
}

// invalid anota un problema. value no debe ser un secreto: va al mensaje de error.
func (r *envReader) invalid(name, rule, value, reason string) {
	r.problems = append(r.problems, name+": "+reason)
	r.fields = append(r.fields, apperror.InvalidField{Field: name, Rule: rule, Param: value})
}

// text devuelve la variable o, si no está definida, fallback.
func (r *envReader) text(name, fallback string) string {
	if value, ok := r.value(name); ok {
		return value
	}
	return fallback
}

func (r *envReader) required(name string) string {
	value, ok := r.value(name)
	if !ok {
		r.invalid(name, "required", "", "is required")
	}
	return value
}

func (r *envReader) requiredOption(name string, allowed ...string) string {
	value, ok := r.value(name)
	if !ok {
		r.invalid(name, "required", "", "is required ("+strings.Join(allowed, " | ")+")")
		return ""
	}
	return r.validateOption(name, value, allowed)
}

func (r *envReader) option(name, fallback string, allowed ...string) string {
	value, ok := r.value(name)
	if !ok {
		return fallback
	}
	return r.validateOption(name, value, allowed)
}

func (r *envReader) validateOption(name, value string, allowed []string) string {
	if normalized := strings.ToLower(value); slices.Contains(allowed, normalized) {
		return normalized
	}
	r.invalid(name, "option", value, fmt.Sprintf("%q is not valid (%s)", value, strings.Join(allowed, " | ")))
	return ""
}

func (r *envReader) int(name string, fallback, minimum, maximum int) int {
	raw, ok := r.value(name)
	if !ok {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		r.invalid(name, "int", raw, fmt.Sprintf("%q is not an integer", raw))
		return fallback
	}
	if n < minimum || n > maximum {
		r.invalid(name, "range", raw, fmt.Sprintf("%d is out of range (%d to %d)", n, minimum, maximum))
		return fallback
	}
	return n
}

func (r *envReader) duration(name string, fallback time.Duration) time.Duration {
	raw, ok := r.value(name)
	if !ok {
		return fallback
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		r.invalid(name, "duration", raw, fmt.Sprintf("%q is not a duration (e.g. 200ms, 30s, 5m)", raw))
		return fallback
	}
	if d <= 0 {
		r.invalid(name, "range", raw, "must be greater than zero")
		return fallback
	}
	return d
}

// interval lee un intervalo que se puede apagar con "0": una duración de al
// menos minimum, o 0.
func (r *envReader) interval(name string, fallback, minimum time.Duration) time.Duration {
	raw, ok := r.value(name)
	if !ok {
		return fallback
	}
	if raw == "0" {
		return 0
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		r.invalid(name, "duration", raw, fmt.Sprintf("%q is not a duration (e.g. 24h) nor 0 (off)", raw))
		return fallback
	}
	if d < minimum {
		r.invalid(name, "range", raw, fmt.Sprintf("must be at least %s, or 0 (off)", minimum))
		return fallback
	}
	return d
}

func (r *envReader) bool(name string, fallback bool) bool {
	raw, ok := r.value(name)
	if !ok {
		return fallback
	}
	value, err := strconv.ParseBool(raw)
	if err != nil {
		r.invalid(name, "bool", raw, fmt.Sprintf("%q is not a boolean (true or false)", raw))
		return fallback
	}
	return value
}

// timeZone lee el nombre de una zona horaria de la base IANA
// (America/Lima). La base va dentro del binario (time/tzdata): no depende del
// sistema operativo.
func (r *envReader) timeZone(name, fallback string) string {
	value, ok := r.value(name)
	if !ok {
		return fallback
	}
	if _, err := time.LoadLocation(value); err != nil || value == "Local" {
		r.invalid(name, "time_zone", value, fmt.Sprintf("%q is not an IANA time zone (e.g. America/Lima)", value))
		return fallback
	}
	return value
}

// requiredSecret lee un secreto obligatorio de al menos minLength caracteres.
func (r *envReader) requiredSecret(name string, minLength int) string {
	if _, ok := r.value(name); !ok {
		r.invalid(name, "required", "", "is required")
		return ""
	}
	return r.secret(name, minLength)
}

// secret lee un secreto opcional. Si está definido debe tener al menos
// minLength caracteres. Su valor nunca va al mensaje de error.
func (r *envReader) secret(name string, minLength int) string {
	value, ok := r.value(name)
	if !ok {
		return ""
	}
	if len(value) < minLength {
		r.invalid(name, "min", strconv.Itoa(minLength), fmt.Sprintf("must have at least %d characters", minLength))
		return ""
	}
	return value
}

// list separa la variable por comas y descarta los elementos vacíos.
func (r *envReader) list(name string) ([]string, bool) {
	raw, ok := r.value(name)
	if !ok {
		return nil, false
	}
	var items []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items, true
}

// origins lee una lista de orígenes CORS. Cada uno debe ser esquema y host,
// sin ruta: el navegador envía "https://app.example.com", nunca con "/" final.
func (r *envReader) origins(name string, fallback []string) []string {
	origins, ok := r.list(name)
	if !ok {
		return fallback
	}
	for _, origin := range origins {
		u, err := url.Parse(origin)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" {
			r.invalid(name, "origin", origin, fmt.Sprintf("%q is not a valid origin (e.g. https://app.example.com)", origin))
		}
	}
	return origins
}

// networks lee una lista de IPs o rangos CIDR.
func (r *envReader) networks(name string) []string {
	networks, _ := r.list(name)
	for _, network := range networks {
		if net.ParseIP(network) == nil {
			if _, _, err := net.ParseCIDR(network); err != nil {
				r.invalid(name, "network", network, fmt.Sprintf("%q is not an IP or CIDR range (e.g. 10.0.0.0/8)", network))
			}
		}
	}
	return networks
}

// size lee un tamaño en bytes con unidad opcional: 1048576, 512KB, 1MB, 2GB.
func (r *envReader) size(name string, fallback, minimum, maximum int64) int64 {
	raw, ok := r.value(name)
	if !ok {
		return fallback
	}
	bytes, valid := parseSize(raw)
	if !valid {
		r.invalid(name, "size", raw, fmt.Sprintf("%q is not a size (e.g. 512KB, 1MB, 10MB)", raw))
		return fallback
	}
	if bytes < minimum || bytes > maximum {
		r.invalid(name, "range", raw, fmt.Sprintf("%q is out of range (%d to %d bytes)", raw, minimum, maximum))
		return fallback
	}
	return bytes
}

func parseSize(raw string) (int64, bool) {
	raw = strings.ToUpper(strings.ReplaceAll(raw, " ", ""))
	multiplier := int64(1)
	for _, unit := range []struct {
		suffix string
		bytes  int64
	}{{"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}, {"B", 1}} {
		if n, ok := strings.CutSuffix(raw, unit.suffix); ok {
			raw, multiplier = n, unit.bytes
			break
		}
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}
	return n * multiplier, true
}

// rateLimit lee un límite de frecuencia "peticiones/período" (600/1m, 10/1s); "0" lo desactiva.
func (r *envReader) rateLimit(name string, fallback server.Limit) server.Limit {
	raw, ok := r.value(name)
	if !ok {
		return fallback
	}
	if raw == "0" {
		return server.Limit{}
	}
	requests, period, _ := strings.Cut(raw, "/")
	count, countErr := strconv.Atoi(strings.TrimSpace(requests))
	d, durErr := time.ParseDuration(strings.TrimSpace(period))
	if countErr != nil || durErr != nil || count <= 0 || d <= 0 {
		r.invalid(name, "rate_limit", raw, fmt.Sprintf("%q is not a rate limit (e.g. 600/1m, 10/1s; 0 disables it)", raw))
		return fallback
	}
	return server.Limit{Requests: count, Period: d}
}

// err devuelve un único error con todos los problemas, o nil si no hubo.
func (r *envReader) err() error {
	if len(r.problems) == 0 {
		return nil
	}
	return apperror.Invalid(codeInvalidConfig, "invalid configuration: "+strings.Join(r.problems, "; ")).
		WithDetails(r.fields)
}
