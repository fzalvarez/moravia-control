package application

import (
	"context"
	"crypto/subtle"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"moravia-control/internal/modules/identity/domain"
	"moravia-control/internal/platform/audit"
	"moravia-control/internal/platform/database"
	"moravia-control/internal/platform/request"
	"moravia-control/internal/platform/security"
	"moravia-control/pkg/apperror"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// maxUserAgentLength recorta el User-Agent que se guarda en la sesión.
const maxUserAgentLength = 500

// refreshGrace es cuánto sigue sirviendo el refresh token anterior después de
// rotarlo. Cubre las renovaciones simultáneas de varias pestañas del mismo
// navegador, que comparten la cookie: la primera rota y las demás llegan con
// el anterior. Pasado ese tiempo, el anterior cuenta como reuso.
const refreshGrace = 30 * time.Second

// LoginInput son los datos del inicio de sesión.
type LoginInput struct {
	Username string
	Password string
}

// Tokens son los tokens de una sesión: el access token y cuándo vence, y el
// refresh token que permite renovarlo y hasta cuándo sirve. RefreshToken va
// vacío cuando una renovación no lo rotó (ver Refresh): el navegador ya tiene
// el vigente.
type Tokens struct {
	AccessToken      string
	ExpiresAt        time.Time
	RefreshToken     string
	RefreshExpiresAt time.Time
}

// Profile es el usuario autenticado tal como se muestra: sus datos, su rol y
// los permisos que tiene.
type Profile struct {
	User        domain.User
	Role        domain.Role
	Permissions []string // todo el catálogo si el rol es el de sistema
}

// LoginResult es una sesión nueva: sus tokens y si el usuario debe cambiar su
// contraseña. El resto del perfil se pide a Me.
type LoginResult struct {
	Tokens
	MustChangePassword bool
}

// Login abre una sesión. Un usuario o una contraseña inexistentes responden
// igual (ErrInvalidCredentials), y cada intento fallido cuenta para el bloqueo
// temporal de la cuenta. Solo después de validar la contraseña se informa si
// el usuario no está activo.
//
// Hoy es un solo paso. Si más adelante se exige un segundo factor, Login
// devolverá un comprobante temporal en vez de la sesión, y un segundo caso de
// uso abrirá la sesión con el código.
func (s *Service) Login(ctx context.Context, in LoginInput) (LoginResult, error) {
	username := strings.ToLower(strings.TrimSpace(in.Username))

	var result LoginResult
	var rejected error // intento fallido: se informa después de confirmar el conteo
	err := s.tx.InTransaction(ctx, func(ctx context.Context) error {
		u, err := s.users.GetByUsernameForUpdate(ctx, username)
		if errors.Is(err, domain.ErrUserNotFound) {
			// Se compara igual contra un hash cualquiera: así la respuesta tarda
			// lo mismo y no revela qué usuarios existen.
			_ = bcrypt.CompareHashAndPassword(s.dummyHash(), []byte(in.Password))
			return domain.ErrInvalidCredentials
		}
		if err != nil {
			return err
		}
		at := database.Now()
		if u.LockedUntil != nil && at.Before(*u.LockedUntil) {
			return accountLocked(*u.LockedUntil)
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(in.Password)) != nil {
			rejected, err = s.failedLogin(ctx, u, at)
			return err
		}
		if !u.IsActive {
			return domain.ErrUserInactive.WithData("user_id", u.ID)
		}
		result, err = s.openSession(ctx, u, at)
		return err
	})
	if err == nil {
		err = rejected
	}
	if err != nil {
		return LoginResult{}, err
	}
	return result, nil
}

// Refresh renueva los tokens de una sesión abierta y rota el refresh token: el
// anterior deja de servir. Si llega uno ya rotado, alguien más lo tiene: la
// sesión se cierra y falla con ErrRefreshTokenReused. La excepción son los
// primeros refreshGrace después de rotar: el anterior todavía da un access
// token, sin rotar otra vez (RefreshToken vacío), porque lo envió otra pestaña
// del mismo navegador. LastUsedAt de la sesión es el momento de la última
// rotación. Vuelve a exigir que el usuario esté activo.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (Tokens, error) {
	rt, err := security.ParseRefreshToken(refreshToken)
	if err != nil {
		return Tokens{}, err
	}

	var tokens Tokens
	var rejected error // token reusado: se informa después de confirmar el cierre
	err = s.tx.InTransaction(ctx, func(ctx context.Context) error {
		sess, err := s.sessions.GetForUpdate(ctx, rt.SessionID)
		if err != nil {
			return err
		}
		at := database.Now()
		concurrent := false // otra pestaña acaba de rotar: no se rota de nuevo
		switch {
		case sess.RevokedAt != nil || !at.Before(sess.ExpiresAt):
			return domain.ErrSessionExpired.WithData("session_id", sess.ID)
		case sameHash(rt.SecretHash, sess.PreviousRefreshTokenHash) && at.Sub(sess.LastUsedAt) < refreshGrace:
			concurrent = true
		case sameHash(rt.SecretHash, sess.PreviousRefreshTokenHash):
			rejected = domain.ErrRefreshTokenReused.WithData("session_id", sess.ID)
			sess.RevokedAt = &at
			if err := s.sessions.Update(ctx, sess); err != nil {
				return err
			}
			return s.audit.Record(ctx, audit.Entry{
				Entity: entityUser, EntityID: sess.UserID.String(), Action: actionRefreshReused,
				Changes: map[string]any{"session_id": sess.ID},
			})
		case !sameHash(rt.SecretHash, sess.RefreshTokenHash):
			return security.ErrInvalidToken.WithData("session_id", sess.ID)
		}

		u, err := s.users.Get(ctx, sess.UserID)
		if err != nil {
			return err
		}
		if !u.IsActive {
			return domain.ErrUserInactive.WithData("user_id", u.ID)
		}
		if concurrent {
			tokens, err = s.issue(u.ID, sess.ID, "", sess.ExpiresAt)
			return err
		}
		token, hash, err := security.NewRefreshToken(sess.ID)
		if err != nil {
			return err
		}
		sess.PreviousRefreshTokenHash, sess.RefreshTokenHash = sess.RefreshTokenHash, hash
		sess.LastUsedAt, sess.ExpiresAt = at, at.Add(s.auth.RefreshTokenTTL)
		if err := s.sessions.Update(ctx, sess); err != nil {
			return err
		}
		tokens, err = s.issue(u.ID, sess.ID, token, sess.ExpiresAt)
		return err
	})
	if err == nil {
		err = rejected
	}
	if err != nil {
		return Tokens{}, err
	}
	return tokens, nil
}

// Logout cierra la sesión del refresh token. Una sesión que ya terminó no es
// un error: el cliente quería cerrarla.
func (s *Service) Logout(ctx context.Context, refreshToken string) error {
	rt, err := security.ParseRefreshToken(refreshToken)
	if err != nil {
		return err
	}
	return s.tx.InTransaction(ctx, func(ctx context.Context) error {
		sess, err := s.sessions.GetForUpdate(ctx, rt.SessionID)
		if errors.Is(err, domain.ErrSessionExpired) {
			return nil
		}
		if err != nil {
			return err
		}
		if !sameHash(rt.SecretHash, sess.RefreshTokenHash) && !sameHash(rt.SecretHash, sess.PreviousRefreshTokenHash) {
			return security.ErrInvalidToken.WithData("session_id", sess.ID)
		}
		if sess.RevokedAt != nil {
			return nil
		}
		at := database.Now()
		sess.RevokedAt = &at
		if err := s.sessions.Update(ctx, sess); err != nil {
			return err
		}
		// El logout llega sin sesión autenticada: el username sale del usuario.
		u, err := s.users.Get(ctx, sess.UserID)
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityUser, EntityID: sess.UserID.String(), Action: actionLogout,
			ActorID: u.ID, ActorName: u.Username,
			Changes: map[string]any{"session_id": sess.ID},
		})
	})
}

// LoadPrincipal arma el usuario autenticado de cada petición a partir de un
// access token válido: exige que la sesión siga abierta y que el usuario esté
// activo, y toma los permisos del rol. Así desactivar un usuario, cambiar su
// rol o cerrar su sesión aplica en la petición siguiente. Implementa
// security.PrincipalLoader.
func (s *Service) LoadPrincipal(ctx context.Context, claims security.Claims) (security.Principal, error) {
	a, err := s.sessions.Access(ctx, claims.SessionID)
	if err != nil {
		return security.Principal{}, err
	}
	switch {
	case a.UserID != claims.UserID:
		return security.Principal{}, security.ErrInvalidToken.WithData("session_id", a.SessionID)
	case a.RevokedAt != nil || !database.Now().Before(a.ExpiresAt):
		return security.Principal{}, domain.ErrSessionExpired.WithData("session_id", a.SessionID)
	case !a.UserIsActive:
		return security.Principal{}, domain.ErrUserInactive.WithData("user_id", a.UserID)
	}
	p := security.Principal{
		UserID:             a.UserID,
		SessionID:          a.SessionID,
		RoleID:             a.RoleID,
		Username:           a.Username,
		MustChangePassword: a.MustChangePassword,
	}
	switch {
	case a.RoleIsSystem:
		p.AllPermissions = true
	case a.RoleIsActive:
		p.Permissions = slices.Sorted(slices.Values(a.Permissions))
	}
	return p, nil
}

// Me devuelve el perfil del usuario autenticado.
func (s *Service) Me(ctx context.Context) (Profile, error) {
	p, err := security.RequirePrincipal(ctx)
	if err != nil {
		return Profile{}, err
	}
	u, err := s.users.Get(ctx, p.UserID)
	if err != nil {
		return Profile{}, err
	}
	return s.profile(ctx, u)
}

// ChangePassword cambia la contraseña del usuario autenticado, que debe
// confirmar la actual, y cierra sus otras sesiones. Quita la obligación de
// cambiarla.
func (s *Service) ChangePassword(ctx context.Context, current, next string) error {
	p, err := security.RequirePrincipal(ctx)
	if err != nil {
		return err
	}
	if current == next {
		return apperror.Validation(apperror.InvalidField{Field: "new_password", Rule: "nefield", Param: "current_password"})
	}
	hash, err := s.hashPassword("new_password", next)
	if err != nil {
		return err
	}
	return s.tx.InTransaction(ctx, func(ctx context.Context) error {
		u, err := s.users.GetForUpdate(ctx, p.UserID)
		if err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(current)) != nil {
			return domain.ErrInvalidCurrentPassword
		}
		at := database.Now()
		u.PasswordHash, u.MustChangePassword, u.UpdatedAt = hash, false, at
		if err := s.users.Update(ctx, u); err != nil {
			return err
		}
		if err := s.sessions.RevokeUserSessions(ctx, u.ID, p.SessionID, at); err != nil {
			return err
		}
		return s.audit.Record(ctx, audit.Entry{
			Entity: entityUser, EntityID: u.ID.String(), Action: actionPasswordChange,
		})
	})
}

// SessionRetention es cuánto se guarda una sesión después de vencer o cerrarse.
// Sirve para revisar desde dónde entró un usuario; después se borra.
const SessionRetention = 30 * 24 * time.Hour

// DeleteOldSessions borra las sesiones que vencieron o se cerraron hace más
// de SessionRetention. Devuelve cuántas borró.
func (s *Service) DeleteOldSessions(ctx context.Context) (int64, error) {
	return s.sessions.DeleteClosed(ctx, database.Now().Add(-SessionRetention))
}

// failedLogin cuenta un intento fallido y, al llegar al máximo, bloquea la
// cuenta. Devuelve en rejected el error que se informa al cliente.
func (s *Service) failedLogin(ctx context.Context, u domain.User, at time.Time) (rejected, err error) {
	u.FailedLogins++
	rejected = domain.ErrInvalidCredentials
	changes := map[string]any{"failed_logins": u.FailedLogins}
	if u.FailedLogins >= s.auth.MaxFailedLogins {
		until := at.Add(s.auth.LockoutDuration)
		u.FailedLogins, u.LockedUntil = 0, &until
		changes = map[string]any{"locked_until": until}
		rejected = accountLocked(until)
	}
	if err := s.users.Update(ctx, u); err != nil {
		return nil, err
	}
	// Sin ActorID: quien intentó entrar no está identificado.
	err = s.audit.Record(ctx, audit.Entry{
		Entity: entityUser, EntityID: u.ID.String(), Action: actionLoginFailed, Changes: changes,
	})
	if err != nil {
		return nil, err
	}
	return rejected, nil
}

// openSession crea la sesión de un login válido y emite sus tokens.
func (s *Service) openSession(ctx context.Context, u domain.User, at time.Time) (LoginResult, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return LoginResult{}, apperror.Internal("generate session id", err)
	}
	token, hash, err := security.NewRefreshToken(id)
	if err != nil {
		return LoginResult{}, err
	}
	info, _ := request.InfoFrom(ctx)
	sess := domain.Session{
		ID:               id,
		UserID:           u.ID,
		RefreshTokenHash: hash,
		IP:               info.IP,
		UserAgent:        truncate(info.UserAgent, maxUserAgentLength),
		CreatedAt:        at,
		LastUsedAt:       at,
		ExpiresAt:        at.Add(s.auth.RefreshTokenTTL),
	}
	if err := s.sessions.Create(ctx, sess); err != nil {
		return LoginResult{}, err
	}

	u.FailedLogins, u.LockedUntil, u.LastLoginAt = 0, nil, &at
	if err := s.users.Update(ctx, u); err != nil {
		return LoginResult{}, err
	}
	err = s.audit.Record(ctx, audit.Entry{
		Entity: entityUser, EntityID: u.ID.String(), Action: actionLogin, ActorID: u.ID, ActorName: u.Username,
		Changes: map[string]any{"session_id": sess.ID},
	})
	if err != nil {
		return LoginResult{}, err
	}

	tokens, err := s.issue(u.ID, sess.ID, token, sess.ExpiresAt)
	if err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Tokens: tokens, MustChangePassword: u.MustChangePassword}, nil
}

// profile arma el perfil del usuario con su rol.
func (s *Service) profile(ctx context.Context, u domain.User) (Profile, error) {
	role, err := s.roles.Get(ctx, u.RoleID)
	if err != nil {
		return Profile{}, err
	}
	return Profile{User: u, Role: role, Permissions: s.effectivePermissions(role)}, nil
}

// issue firma el access token de la sesión y lo junta con su refresh token,
// que vence con la sesión.
func (s *Service) issue(userID, sessionID uuid.UUID, refreshToken string, sessionExpiresAt time.Time) (Tokens, error) {
	access, expiresAt, err := s.tokens.Issue(userID, sessionID)
	if err != nil {
		return Tokens{}, err
	}
	return Tokens{AccessToken: access, ExpiresAt: expiresAt, RefreshToken: refreshToken, RefreshExpiresAt: sessionExpiresAt}, nil
}

// accountLocked informa hasta cuándo está bloqueada la cuenta.
func accountLocked(until time.Time) error {
	return domain.ErrAccountLocked.WithDetails(map[string]time.Time{"locked_until": until})
}

// sameHash compara dos hashes en tiempo constante. Un hash vacío no coincide
// con nada.
func sameHash(a, b string) bool {
	return a != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// truncate recorta s a limit bytes sin partir un carácter.
func truncate(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit]
}
