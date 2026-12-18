package tests

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	testKey   *rsa.PrivateKey
	testToken string
)

func TestMain(m *testing.M) {
	var err error
	testKey, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		panic(err)
	}
	now := time.Now()
	testToken, err = jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"user_id": 42, "token_type": "access",
		"iat": now.Unix(), "exp": now.Add(15 * time.Minute).Unix(),
	}).SignedString(testKey)
	if err != nil {
		panic(err)
	}
	os.Exit(m.Run())
}

func testPublicKey(t *testing.T) []byte {
	t.Helper()
	der, err := x509.MarshalPKIXPublicKey(&testKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
}

func TestAccessCookie(t *testing.T) {
	h := testHandler(1)
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	sign := func(method jwt.SigningMethod, key any, claims jwt.MapClaims) string {
		t.Helper()
		raw, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	now := time.Now().Unix()
	valid := jwt.MapClaims{"exp": now + 900}
	invalid := map[string]string{
		"empty":           "",
		"bearer prefix":   "Bearer " + testToken,
		"malformed":       "wrong",
		"wrong signature": sign(jwt.SigningMethodRS256, otherKey, valid),
		"wrong algorithm": sign(jwt.SigningMethodRS512, testKey, valid),
		"HMAC":            sign(jwt.SigningMethodHS256, testPublicKey(t), valid),
		"unsigned":        sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid),
		"expired":         sign(jwt.SigningMethodRS256, testKey, jwt.MapClaims{"exp": now - 60}),
		"expires now":     sign(jwt.SigningMethodRS256, testKey, jwt.MapClaims{"exp": now}),
		"missing expiry":  sign(jwt.SigningMethodRS256, testKey, jwt.MapClaims{}),
		"bad expiry":      sign(jwt.SigningMethodRS256, testKey, jwt.MapClaims{"exp": "later"}),
		"future":          sign(jwt.SigningMethodRS256, testKey, jwt.MapClaims{"exp": now + 900, "nbf": now + 60}),
		"refresh":         sign(jwt.SigningMethodRS256, testKey, jwt.MapClaims{"exp": now + 900, "token_type": "refresh"}),
	}
	for _, path := range []string{cleanPath, textPath} {
		for name, bad := range invalid {
			t.Run(path+"/"+name, func(t *testing.T) {
				r := httptest.NewRequest(http.MethodPost, path, nil)
				r.AddCookie(&http.Cookie{Name: accessCookie, Value: bad})
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != http.StatusUnauthorized || w.Header().Get("WWW-Authenticate") != "" ||
					w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Content-Disposition") != "" {
					t.Fatalf("unexpected authentication response: %d %v", w.Code, w.Header())
				}
			})
		}
		r := request(t, path)
		r.AddCookie(&http.Cookie{Name: accessCookie, Value: testToken})
		perform(t, h, r, http.StatusUnauthorized)

		r = request(t, path, part{"ok.txt", "09120000000"})
		r.Header.Set("Cookie", accessCookie+"="+sign(jwt.SigningMethodRS256, testKey, valid))
		perform(t, h, r, http.StatusOK)
		perform(t, h, httptest.NewRequest(http.MethodGet, path, nil), 405)
	}
	perform(t, h, request(t, "/number-api/validate"), 404)
}

func TestUploadsIgnoreAuthorizationHeader(t *testing.T) {
	h := testHandler(1)
	for _, path := range []string{cleanPath, textPath} {
		t.Run(path, func(t *testing.T) {
			file := part{"ok.txt", "09120000000"}
			r := request(t, path, file)
			r.Header.Del("Cookie")
			r.Header.Set("Authorization", "Bearer "+testToken)
			perform(t, h, r, http.StatusUnauthorized)

			r = request(t, path, file)
			r.Header.Set("Cookie", accessCookie+"=invalid")
			r.Header.Set("Authorization", "Bearer "+testToken)
			perform(t, h, r, http.StatusUnauthorized)

			r = request(t, path, file)
			r.Header.Set("Authorization", "Bearer invalid")
			perform(t, h, r, http.StatusOK)
		})
	}
}
