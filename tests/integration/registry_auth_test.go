package integration

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"dockery-tests/testkit"
)

type registryGrant struct {
	Type, Name string
	Actions    []string
}

type registryClaims struct {
	Issuer   string   `json:"iss"`
	Subject  string   `json:"sub"`
	Audience []string `json:"aud"`
	Access   []registryGrant
}

func tokenClaims(t *testing.T, raw string) registryClaims {
	t.Helper()
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		t.Fatal("expected a signed registry JWT")
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		t.Fatal(err)
	}
	return testkit.Decode[registryClaims](t, payload)
}

func TestRegistryJWKSVerifiesIssuedTokensAcrossRestart(t *testing.T) {
	f := newFixture(t, noUpstream)
	stop := f.start(t, testkit.AdminPassword)
	api := testkit.NewClient(t, "http://"+f.address)
	scope := "repository:" + repository + ":pull,push"
	issued := token(t, api, scope, basic("admin", testkit.AdminPassword))
	firstKey := verifyRegistrySignature(t, f, issued)
	claims := tokenClaims(t, issued)
	if claims.Issuer != "dockery-api" || claims.Subject != "admin" || !slices.Equal(claims.Audience, []string{"dockery"}) ||
		!reflect.DeepEqual(claims.Access, []registryGrant{{"repository", repository, []string{"pull", "push"}}}) {
		t.Fatalf("unexpected signed claims: %+v", claims)
	}
	keyFile, err := os.Stat(filepath.Join(f.dir, "jwt-private.pem"))
	if err != nil {
		t.Fatal(err)
	}
	if keyFile.Mode().Perm() != 0600 {
		t.Fatalf("registry private key mode = %o, want 600", keyFile.Mode().Perm())
	}
	stop()
	f.start(t, "")
	reissued := token(t, api, scope, basic("admin", testkit.AdminPassword))
	if old, current := verifyRegistrySignature(t, f, issued), verifyRegistrySignature(t, f, reissued); old != firstKey || current != firstKey {
		t.Fatal("restart changed the registry signing key")
	}
}

type jwk struct {
	KID, KTY, CRV, X string
}

func verifyRegistrySignature(t *testing.T, f fixture, raw string) jwk {
	t.Helper()
	file, err := os.ReadFile(filepath.Join(f.dir, "jwt-jwks.json"))
	if err != nil {
		t.Fatal(err)
	}
	keys := testkit.Decode[struct{ Keys []jwk }](t, file).Keys
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || len(keys) != 1 {
		t.Fatal("expected one JWKS key and a signed registry JWT")
	}
	key := keys[0]
	encoding := base64.RawURLEncoding
	headerBytes, err := encoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	header := testkit.Decode[struct{ Alg, KID string }](t, headerBytes)
	wantKID := sha256.Sum256([]byte(fmt.Sprintf(`{"crv":"Ed25519","kty":"OKP","x":%q}`, key.X)))
	if key.KTY != "OKP" || key.CRV != "Ed25519" || key.KID != encoding.EncodeToString(wantKID[:]) || header.KID != key.KID || header.Alg != "EdDSA" {
		t.Fatalf("unexpected JWT header or JWKS metadata: %+v %+v", header, key)
	}
	publicKey, err := encoding.DecodeString(key.X)
	if err != nil || len(publicKey) != ed25519.PublicKeySize {
		t.Fatalf("invalid JWKS public key: %v", err)
	}
	signature, err := encoding.DecodeString(parts[2])
	if err != nil || !ed25519.Verify(ed25519.PublicKey(publicKey), []byte(parts[0]+"."+parts[1]), signature) {
		t.Fatalf("Dockery JWT did not verify against the generated public key: %v", err)
	}
	return key
}

func updateFixtureConfig(t *testing.T, f fixture, old, replacement string) {
	t.Helper()
	path := filepath.Join(f.dir, "config.yaml")
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(file), old) {
		t.Fatalf("fixture config is missing %q", old)
	}
	writeFile(t, path, strings.Replace(string(file), old, replacement, 1), 0600)
}

func TestRegistryChallengeUsesConfiguredPublicAddress(t *testing.T) {
	for _, tc := range []struct {
		name, override, publicURL, configURL, realm string
	}{
		{"public URL", "", " https://registry.example.test:5443// ", "http://localhost:5001", "https://registry.example.test:5443/token"},
		{"legacy override wins", " https://auth.example.test/custom/token ", "https://registry.example.test", "http://localhost:5001", "https://auth.example.test/custom/token"},
		{"blank environment uses YAML", " ", " ", "http://localhost:5001/", "http://localhost:5001/token"},
		{"request fallback", "", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, noUpstream)
			f.env = []string{"DOCKERY_PUBLIC_URL=" + tc.publicURL, "REGISTRY_AUTH_TOKEN_REALM=" + tc.override}
			updateFixtureConfig(t, f, "public_url: http://127.0.0.1:5001", fmt.Sprintf("public_url: %q", tc.configURL))
			f.start(t, testkit.AdminPassword)
			api := testkit.NewClient(t, "http://"+f.address)
			testkit.Login(t, api, "admin", testkit.AdminPassword)
			api.Send(t, http.MethodPatch, guardPolicyPath, map[string]any{"version": 0, "prevent_tag_overwrite": true}, nil, 200)
			challenge := api.Send(t, http.MethodPut, manifestPath+"latest", []byte(firstManifest), manifestHeaders(""), 401)
			want := tc.realm
			if want == "" {
				want = api.BaseURL + "/token"
			}
			testkit.RequireContains(t, challenge.Header.Get("WWW-Authenticate"), fmt.Sprintf(`realm=%q`, want))
		})
	}
}

func TestStartupRejectsInvalidRegistrySigningConfiguration(t *testing.T) {
	for _, tc := range []struct{ from, to, message string }{
		{"issuer: dockery-api", `issuer: ""`, "Issuer is required"},
		{"audience: dockery", `audience: ""`, "Audience is required"},
		{"ttl_seconds: 300", "ttl_seconds: 30", "too short (minimum 60s)"},
	} {
		t.Run(tc.message, func(t *testing.T) {
			f := newFixture(t, noUpstream)
			updateFixtureConfig(t, f, tc.from, tc.to)
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
			defer cancel()
			output, err := f.command(ctx, testkit.AdminPassword).CombinedOutput()
			if err == nil || ctx.Err() != nil {
				t.Fatalf("invalid signing configuration should fail startup: %s (%v)", output, err)
			}
			testkit.RequireContains(t, string(output), tc.message)
		})
	}
}

func TestManifestPutRequiresPushTokenForExactRepository(t *testing.T) {
	registry := &manifestRegistry{}
	_, api, credential := startProtectedRegistry(t, registry)
	path := manifestPath + "protected"
	manifest := []byte(firstManifest)
	for _, value := range []string{"", "Basic abc", "Bearer   ", "Bearer not-a-jwt"} {
		headers := manifestHeaders("")
		headers.Set("Authorization", value)
		assertDockerError(t, api.Send(t, http.MethodPut, path, manifest, headers, 401), "UNAUTHORIZED")
	}
	for _, scope := range []string{"repository:other/app:push", "repository:" + repository + ":pull"} {
		wrong := token(t, api, scope, basic("admin", testkit.AdminPassword))
		assertDockerError(t, api.Send(t, http.MethodPut, path, manifest, manifestHeaders(wrong), 403), "DENIED")
	}
	headers := manifestHeaders("")
	headers.Set("Authorization", "bearer "+credential)
	api.Send(t, http.MethodPut, path, manifest, headers, 201)
	if heads, puts, _ := registry.state(); heads != 1 || puts != 1 {
		t.Fatalf("unauthorized requests reached upstream: HEAD=%d PUT=%d", heads, puts)
	}
}

func TestDockerTokenCombinesScopesAndAppliesRepositoryPatterns(t *testing.T) {
	_, admin := startAPI(t, noUpstream)
	testkit.Login(t, admin, "admin", testkit.AdminPassword)
	writer := testkit.CreateUser(t, admin, "scope-writer", "write")
	testkit.CreateUser(t, admin, "scope-reader", "view")
	claims := func(name, password string, scopes ...string) []registryGrant {
		query := url.Values{"scope": scopes}
		response := admin.Send(t, http.MethodGet, "/token?"+query.Encode(), nil, basic(name, password), http.StatusOK)
		return tokenClaims(t, testkit.Decode[struct{ Token string }](t, response.Body).Token).Access
	}
	for _, name := range []string{"scope-writer", "scope-reader"} {
		if got := claims(name, testkit.UserPassword, "registry:catalog:*"); len(got) != 1 || len(got[0].Actions) != 0 {
			t.Fatalf("%s received catalog access: %+v", name, got)
		}
	}
	got := claims("admin", testkit.AdminPassword, "repository:alice/app:pull,pull,push repository:bob/app:delete", "garbage", "registry:catalog:*")
	want := []registryGrant{
		{"repository", "alice/app", []string{"pull", "push"}},
		{"repository", "bob/app", []string{"delete"}},
		{"registry", "catalog", []string{"*"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected combined scope: %+v", got)
	}
	path := fmt.Sprintf("/api/users/%d/permissions", writer.ID)
	items := testkit.Data[permissionList](t, admin.Send(t, http.MethodPost, path, map[string][]string{"repo_patterns": {"*"}}, nil, 200)).Items
	if len(items) != 1 {
		t.Fatalf("grant response: %+v", items)
	}
	permissionPath := fmt.Sprintf("/api/permissions/%d", items[0].ID)
	for _, tc := range []struct {
		pattern, repo string
		allowed       bool
	}{
		{"*", "anything", true}, {"*", "alice/app", true}, {"alice/app", "alice/app", true}, {"alice/app", "alice/other", false},
		{"alice/*", "alice/app", true}, {"alice/*", "alice/app/sub", false}, {"alice/*", "bob/app", false},
		{"*/app", "alice/app", true}, {"*/app", "alice/web", false}, {"team/*/api", "team/alpha/api", true}, {"team/*/api", "team/alpha", false},
	} {
		admin.Send(t, http.MethodPatch, permissionPath, map[string]string{"repo_pattern": tc.pattern}, nil, 200)
		if tc.allowed {
			assertTokenActions(t, admin, "scope-writer", "repository:"+tc.repo+":*", "pull", "push", "delete")
		} else {
			assertTokenActions(t, admin, "scope-writer", "repository:"+tc.repo+":*")
		}
	}
}
