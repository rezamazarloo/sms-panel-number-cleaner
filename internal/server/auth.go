package server

import (
	"net/http"

	"github.com/golang-jwt/jwt/v5"
)

func (s *service) validAccessToken(raw string) bool {
	claims := jwt.MapClaims{}
	token, err := jwt.ParseWithClaims(raw, claims, func(*jwt.Token) (any, error) {
		return s.publicKey, nil
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithExpirationRequired(), jwt.WithStrictDecoding())
	if err != nil || !token.Valid {
		return false
	}
	// Simple JWT uses the same signing key for access and refresh tokens.
	kind, present := claims["token_type"]
	return !present || kind == "access"
}

func (s *service) protect(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cookies := r.CookiesNamed("sms_panel_access")
		if len(cookies) != 1 || !s.validAccessToken(cookies[0].Value) {
			failure(w, http.StatusUnauthorized, "valid access token required")
			return
		}
		next(w, r)
	}
}
