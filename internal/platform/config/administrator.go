package config

import (
	"net/mail"

	"go.uber.org/zap/zapcore"
)

// InitialAdministrator es el administrador que moravia-control crea al arrancar si
// todavía no existe ningún usuario. Solo se crea si Password está definida; el
// resto tiene valores por defecto. La contraseña es temporal: el primer login
// obliga a cambiarla.
type InitialAdministrator struct {
	Username  string // ADMIN_USERNAME: admin
	Password  string // ADMIN_PASSWORD: sin valor por defecto
	FirstName string // ADMIN_FIRST_NAME: Administrador
	LastName  string // ADMIN_LAST_NAME: General
	Email     string // ADMIN_EMAIL: opcional
}

// initialAdministrator lee las variables ADMIN_*. Las reglas del usuario y de
// la contraseña las aplica identity al crearlo; aquí solo se revisa el correo,
// que identity no valida fuera de la API.
func (r *envReader) initialAdministrator() InitialAdministrator {
	a := InitialAdministrator{
		Username:  r.text("ADMIN_USERNAME", "admin"),
		Password:  r.text("ADMIN_PASSWORD", ""),
		FirstName: r.text("ADMIN_FIRST_NAME", "Administrador"),
		LastName:  r.text("ADMIN_LAST_NAME", "General"),
		Email:     r.text("ADMIN_EMAIL", ""),
	}
	if a.Email != "" {
		if addr, err := mail.ParseAddress(a.Email); err != nil || addr.Address != a.Email {
			r.invalid("ADMIN_EMAIL", "email", a.Email, "is not a valid email address")
		}
	}
	return a
}

// MarshalLogObject registra el administrador inicial sin su contraseña.
func (a InitialAdministrator) MarshalLogObject(enc zapcore.ObjectEncoder) error {
	enc.AddString("username", a.Username)
	if a.Password != "" {
		enc.AddString("password", "***")
	}
	return nil
}
