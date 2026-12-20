package security

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"moravia-control/pkg/apperror"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const issuer = "moravia-control"

// Claims son los datos del access token: solo lo que identifica la sesión. Los
// permisos y el estado del usuario se leen de la base en cada petición, así un
// cambio aplica en la petición siguiente y no cuando el token vence.
type Claims struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	ExpiresAt time.Time
}

type accessClaims struct {
	SessionID string `json:"sid"`
	jwt.RegisteredClaims
}

// Tokens emite y verifica los access tokens.
type Tokens struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewTokens(cfg Config) *Tokens {
	cfg = cfg.WithDefaults()
	return &Tokens{secret: []byte(cfg.TokenSecret), ttl: cfg.AccessTokenTTL, now: time.Now}
}

// Issue firma un access token para la sesión y devuelve cuándo vence.
func (t *Tokens) Issue(userID, sessionID uuid.UUID) (string, time.Time, error) {
	now := t.now()
	expiresAt := now.Add(t.ttl).Truncate(time.Second)
	claims := accessClaims{
		SessionID: sessionID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(t.secret)
	if err != nil {
		return "", time.Time{}, apperror.Internal("sign access token", err)
	}
	return signed, expiresAt, nil
}

// Verify comprueba la firma, el algoritmo, el emisor y el vencimiento. Un token
// vencido falla con ErrTokenExpired, para que el cliente lo renueve.
func (t *Tokens) Verify(token string) (Claims, error) {
	var claims accessClaims
	_, err := jwt.ParseWithClaims(token, &claims,
		func(*jwt.Token) (any, error) { return t.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(t.now),
	)
	if errors.Is(err, jwt.ErrTokenExpired) {
		return Claims{}, ErrTokenExpired
	}
	if err != nil {
		return Claims{}, ErrInvalidToken.Wrap(err)
	}
	userID, errUser := uuid.Parse(claims.Subject)
	sessionID, errSession := uuid.Parse(claims.SessionID)
	if errUser != nil || errSession != nil {
		return Claims{}, ErrInvalidToken.WithData("reason", "malformed claims")
	}
	return Claims{UserID: userID, SessionID: sessionID, ExpiresAt: claims.ExpiresAt.Time}, nil
}

// RefreshToken es un refresh token desarmado. El token es
// <session_id>.<secreto>: la sesión permite buscarla; el secreto es lo único
// que importa como credencial, y la base guarda solo su hash.
type RefreshToken struct {
	SessionID  uuid.UUID
	SecretHash string
}

// NewRefreshToken genera un refresh token para la sesión y devuelve también el
// hash de su secreto, que es lo que se guarda.
func NewRefreshToken(sessionID uuid.UUID) (token, secretHash string, err error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return "", "", apperror.Internal("generate refresh token", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(secret)
	return sessionID.String() + "." + encoded, hashSecret(encoded), nil
}

// ParseRefreshToken desarma un refresh token. No lo valida contra la sesión:
// eso lo hace quien guarda las sesiones, comparando el hash.
func ParseRefreshToken(token string) (RefreshToken, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[1] == "" {
		return RefreshToken{}, ErrInvalidToken.WithData("reason", "malformed refresh token")
	}
	sessionID, err := uuid.Parse(parts[0])
	if err != nil {
		return RefreshToken{}, ErrInvalidToken.WithData("reason", "malformed refresh token")
	}
	return RefreshToken{SessionID: sessionID, SecretHash: hashSecret(parts[1])}, nil
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
