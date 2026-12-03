package integration

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"dockery-tests/testkit"
)

func TestRegistryTokenExpiryEnforcedByTagGuard(t *testing.T) {
	registry := &manifestRegistry{}
	f, api, issued := startProtectedRegistry(t, registry)
	parts := strings.Split(issued, ".")
	if len(parts) != 3 {
		t.Fatal("expected a signed registry JWT")
	}
	encoding := base64.RawURLEncoding
	payload, err := encoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	claims := testkit.Decode[map[string]json.RawMessage](t, payload)
	issuedAt := testkit.Decode[int64](t, claims["iat"])
	expiresAt := testkit.Decode[int64](t, claims["exp"])
	if lifetime := expiresAt - issuedAt; lifetime != 300 {
		t.Fatalf("JWT lifetime = %d seconds, want configured 300", lifetime)
	}

	// Re-sign only with the key generated for this isolated API fixture, so
	// verification can exercise an already-expired token without waiting for TTL.
	key := readFixtureSigningKey(t, f)
	sign := func() string {
		raw, err := json.Marshal(claims)
		if err != nil {
			t.Fatal(err)
		}
		message := parts[0] + "." + encoding.EncodeToString(raw)
		return message + "." + encoding.EncodeToString(ed25519.Sign(key, []byte(message)))
	}
	path := manifestPath + "expiry-test"
	manifest := []byte(firstManifest)
	api.Send(t, http.MethodPut, path, manifest, manifestHeaders(issued), http.StatusCreated)
	api.Send(t, http.MethodPut, path, manifest, manifestHeaders(sign()), http.StatusCreated)
	for _, name := range []string{"iat", "nbf", "exp"} {
		date := testkit.Decode[int64](t, claims[name])
		claims[name] = json.RawMessage(strconv.FormatInt(date-600, 10))
	}
	denied := api.Send(t, http.MethodPut, path, manifest, manifestHeaders(sign()), http.StatusUnauthorized)
	assertDockerError(t, denied, "UNAUTHORIZED")
	testkit.RequireContains(t, denied.Header.Get("WWW-Authenticate"), `realm="`+api.BaseURL+`/token"`)
	if heads, puts, _ := registry.state(); heads != 2 || puts != 2 {
		t.Fatalf("expired token reached upstream: HEAD=%d PUT=%d", heads, puts)
	}
}

func readFixtureSigningKey(t *testing.T, f fixture) ed25519.PrivateKey {
	t.Helper()
	file, err := os.ReadFile(filepath.Join(f.dir, "jwt-private.pem"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(file)
	if block == nil {
		t.Fatal("could not decode fixture's generated signing key")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	private, ok := key.(ed25519.PrivateKey)
	if !ok {
		t.Fatalf("expected test Ed25519 key, got %T", key)
	}
	return private
}
