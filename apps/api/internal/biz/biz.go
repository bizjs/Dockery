package biz

import (
	"net/url"
	"os"
	"strings"
	"time"

	"api/internal/conf"
	"api/internal/util/registryfetch"

	"github.com/google/wire"
)

// ProviderSet wires all biz-layer constructors so cmd/api/wire.go can
// grab them with a single reference.
var ProviderSet = wire.NewSet(
	NewKeystoreConfigFromConf,
	NewKeystore,
	NewTokenIssuerConfigFromConf,
	NewTokenIssuer,
	NewUserUsecase,
	NewPermissionUsecase,
	NewAuditUsecase,
	NewMaintenance,
	NewGCConfigFromConf,
	NewGCRunner,
	NewWebhookSecretConfigFromConf,
	NewWebhookSecret,
	NewRegistryUpstreamURL,
	NewRegistryAuthRealm,
	NewRegistryPublicHost,
	NewRegistryFetchClient,
	NewRepoMetaUsecase,
	NewRegistryPolicyBiz,
	NewReconcilerConfigFromConf,
	NewReconciler,
)

// NewKeystoreConfigFromConf maps the YAML keystore settings.
func NewKeystoreConfigFromConf(c *conf.Dockery) KeystoreConfig {
	return KeystoreConfig{
		PrivatePath: c.Keystore.PrivatePath,
		JWKSPath:    c.Keystore.JWKSPath,
	}
}

// NewWebhookSecretConfigFromConf maps the yaml webhook section. Falls
// back to the container-baked default path so operators can leave the
// section out entirely.
func NewWebhookSecretConfigFromConf(c *conf.Dockery) WebhookSecretConfig {
	path := c.Webhook.SecretPath
	if path == "" {
		path = "/data/config/webhook-secret"
	}
	return WebhookSecretConfig{Path: path}
}

// RegistryUpstreamURL is the base URL other biz components (reconciler,
// meta refresher) use for /v2/ calls against the local distribution
// registry. Defaults to 127.0.0.1:5001 (the in-container direct
// port); override via `dockery.registry.upstream_url`.
type RegistryUpstreamURL string

// RegistryAuthRealm is the externally reachable token endpoint used by
// TagGuard when it needs to emit its own Bearer challenge.
type RegistryAuthRealm string

// RegistryPublicHost is the registry authority (`host` or `host:port`,
// plus optional subpath prefix) derived strictly from the DOCKERY_PUBLIC_URL
// environment variable. Empty when DOCKERY_PUBLIC_URL is unset so the Web UI
// cleanly degrades to hostless pull references.
type RegistryPublicHost string

// NewRegistryUpstreamURL resolves the upstream base URL from conf with
// a sane container default.
func NewRegistryUpstreamURL(c *conf.Dockery) RegistryUpstreamURL {
	u := c.Registry.UpstreamURL
	if u == "" {
		u = "http://127.0.0.1:5001"
	}
	return RegistryUpstreamURL(u)
}

func NewRegistryAuthRealm(c *conf.Dockery) RegistryAuthRealm {
	if realm := strings.TrimSpace(os.Getenv("REGISTRY_AUTH_TOKEN_REALM")); realm != "" {
		return RegistryAuthRealm(realm)
	}
	if publicURL := strings.TrimRight(strings.TrimSpace(os.Getenv("DOCKERY_PUBLIC_URL")), "/"); publicURL != "" {
		return RegistryAuthRealm(publicURL + "/token")
	}
	if publicURL := strings.TrimRight(strings.TrimSpace(c.Token.PublicURL), "/"); publicURL != "" {
		return RegistryAuthRealm(publicURL + "/token")
	}
	return ""
}

// NewRegistryPublicHost extracts the public registry host strictly from
// DOCKERY_PUBLIC_URL (never YAML or request headers). Returns "" when unset.
func NewRegistryPublicHost() RegistryPublicHost {
	return RegistryPublicHost(ParsePublicHost(os.Getenv("DOCKERY_PUBLIC_URL")))
}

// ParsePublicHost turns a DOCKERY_PUBLIC_URL value (e.g.
// `https://registry.example.com` or `http://localhost:5001`) into the
// host[:port] prefix used in `docker pull` / `helm pull oci://` / `oras pull`.
// Bare `host[:port]` inputs without a scheme are also accepted.
func ParsePublicHost(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Host == "" {
			return ""
		}
		return u.Host
	}
	s = strings.TrimRight(s, "/")
	if s == "" {
		return ""
	}
	// Bare host or host:port (strip any accidental trailing path).
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

// NewRegistryFetchClient wires a *registryfetch.Client for components
// that need to hit the upstream registry (webhook-driven refresh, UI
// overview enrichment). Subject is a literal because it only surfaces
// in the upstream registry's logs for call-site correlation.
func NewRegistryFetchClient(tokens *TokenIssuer, upstream RegistryUpstreamURL) *registryfetch.Client {
	return registryfetch.New(tokens, string(upstream), registryfetch.WithSubject("dockery-api"))
}

// NewReconcilerConfigFromConf derives the reconciler's knobs from yaml.
// Zero/negative IntervalMinutes falls through to NewReconciler's 30-min
// default, so leaving the section out means "use the default".
func NewReconcilerConfigFromConf(c *conf.Dockery) ReconcilerConfig {
	var interval time.Duration
	if c.Reconciler.IntervalMinutes > 0 {
		interval = time.Duration(c.Reconciler.IntervalMinutes) * time.Minute
	}
	return ReconcilerConfig{Interval: interval}
}

// NewTokenIssuerConfigFromConf derives a TokenIssuerConfig from the
// yaml-loaded Dockery section. TTL is stored as seconds in config so
// yaml stays human-readable; we convert to time.Duration here.
func NewTokenIssuerConfigFromConf(c *conf.Dockery) TokenIssuerConfig {
	ttl := time.Duration(c.Token.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return TokenIssuerConfig{
		Issuer:   c.Token.Issuer,
		Audience: c.Token.Audience,
		TTL:      ttl,
	}
}

// NewGCConfigFromConf converts the yaml DockeryGC section into biz.GCConfig.
// Empty fields fall back to the container-baked defaults so operators
// can override only what they need (or leave the section out entirely).
func NewGCConfigFromConf(c *conf.Dockery) GCConfig {
	cfg := defaultGCConfig()
	g := c.GC
	if g.SupervisorctlBin != "" {
		cfg.SupervisorctlBin = g.SupervisorctlBin
	}
	if g.SupervisordConf != "" {
		cfg.SupervisordConf = g.SupervisordConf
	}
	if g.RegistryBin != "" {
		cfg.RegistryBin = g.RegistryBin
	}
	if g.RegistryConf != "" {
		cfg.RegistryConf = g.RegistryConf
	}
	if g.ServiceName != "" {
		cfg.ServiceName = g.ServiceName
	}
	if g.DeleteUntagged != nil {
		cfg.DeleteUntagged = *g.DeleteUntagged
	}
	if g.RegistryRootDir != "" {
		cfg.RegistryRootDir = g.RegistryRootDir
	}
	if g.PruneEmptyRepos != nil {
		cfg.PruneEmptyRepos = *g.PruneEmptyRepos
	}
	if g.TimeoutSeconds > 0 {
		cfg.Timeout = time.Duration(g.TimeoutSeconds) * time.Second
	}
	return cfg
}
