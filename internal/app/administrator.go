package app

import (
	"context"
	"strings"

	"moravia-control/internal/modules/identity"
	"moravia-control/internal/platform/config"
	"moravia-control/pkg/apperror"

	"go.uber.org/zap"
)

// ensureAdministrator crea el administrador inicial con ADMIN_* si todavía no
// hay ningún usuario. Sin ADMIN_PASSWORD no lo crea y, si no hay usuarios,
// avisa cómo crear el primero. Si ya hay usuarios y ADMIN_PASSWORD sigue
// definida, avisa que sobra: en producción, como advertencia.
func ensureAdministrator(ctx context.Context, identities *identity.Module, admin config.InitialAdministrator, production bool, logger *zap.Logger) error {
	if admin.Password == "" {
		exists, err := identities.HasUsers(ctx)
		if err != nil {
			return err
		}
		if !exists {
			logger.Warn("there are no users yet: set ADMIN_PASSWORD and restart, or create an administrator with go run ./cmd/admin")
		}
		return nil
	}
	created, err := identities.CreateInitialAdministrator(ctx, identity.AdministratorInput{
		FirstName: admin.FirstName, LastName: admin.LastName, Username: admin.Username, Email: admin.Email, Password: admin.Password,
	})
	switch {
	case err != nil:
		return err
	case created:
		logger.Info("initial administrator created: its password is temporary and must be changed at the first login; then remove ADMIN_PASSWORD",
			zap.String("username", strings.ToLower(admin.Username)))
	case production:
		logger.Warn("ADMIN_PASSWORD is set but there are users already: remove it from the environment")
	default:
		logger.Info("ADMIN_PASSWORD is not used: there are users already")
	}
	return nil
}

// adminHints explica las reglas que puede romper el administrador inicial, con
// su variable de entorno.
var adminHints = map[string]string{
	"username:username":   "ADMIN_USERNAME: 3 to 50 lowercase letters, digits, '.', '-' or '_'",
	"password:password":   "ADMIN_PASSWORD: 8 to 72 characters with at least one letter and one digit",
	"first_name:required": "ADMIN_FIRST_NAME: it cannot be blank",
	"last_name:required":  "ADMIN_LAST_NAME: it cannot be blank",
}

// adminFixes dice qué corregir en ADMIN_* cuando el administrador inicial no
// pasa la validación; nil si el error es de otro tipo.
func adminFixes(err error) []string {
	e, ok := apperror.As(err)
	if !ok {
		return nil
	}
	fields, _ := e.Details().([]apperror.InvalidField)
	fixes := make([]string, 0, len(fields))
	for _, f := range fields {
		hint, ok := adminHints[f.Field+":"+f.Rule]
		if !ok {
			hint = "ADMIN_" + strings.ToUpper(f.Field) + " (" + f.Rule + ")"
		}
		fixes = append(fixes, hint)
	}
	return fixes
}
