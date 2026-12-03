package service

import "github.com/google/wire"

// ProviderSet wires every HTTP service into a single
// Services bundle so the HTTP server receives one dependency instead of
// a positional list that grows with every new endpoint group.
var ProviderSet = wire.NewSet(
	NewAuthService,
	NewUserService,
	NewRegistryService,
	NewTagGuardService,
	NewTokenService,
	NewAdminService,
	NewWebhookService,
	wire.Struct(new(Services), "*"),
)

// Services aggregates all Dockery service objects.
type Services struct {
	Auth     *AuthService
	User     *UserService
	Registry *RegistryService
	TagGuard *TagGuardService
	Token    *TokenService
	Admin    *AdminService
	Webhook  *WebhookService
}
