package server

import (
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

func (s *service) validAccessToken(header string) bool {
	scheme, raw, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || raw == "" {
		return false
	}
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
		headers := r.Header.Values("Authorization")
		if len(headers) != 1 || !s.validAccessToken(headers[0]) {
			w.Header().Set("WWW-Authenticate", `Bearer realm="number-cleaner"`)
			failure(w, http.StatusUnauthorized, "valid bearer token required")
			return
		}
		next(w, r)
	}
}
