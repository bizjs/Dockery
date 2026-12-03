package biz

import (
	"testing"

	"api/internal/conf"
)

func TestNewRegistryAuthRealm(t *testing.T) {
	for _, tt := range []struct {
		name      string
		override  string
		publicURL string
		configURL string
		want      RegistryAuthRealm
	}{
		{
			name:      "public URL with trailing slashes",
			publicURL: " https://registry.example.com:5443// ",
			configURL: "http://localhost:5001",
			want:      "https://registry.example.com:5443/token",
		},
		{
			name:      "legacy override wins",
			override:  " https://auth.example.com/custom/token ",
			publicURL: "https://registry.example.com",
			configURL: "http://localhost:5001",
			want:      "https://auth.example.com/custom/token",
		},
		{
			name:      "blank environment falls back to YAML",
			override:  " ",
			publicURL: " ",
			configURL: "http://localhost:5001/",
			want:      "http://localhost:5001/token",
		},
		{
			name: "no configured address falls back to the request",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("REGISTRY_AUTH_TOKEN_REALM", tt.override)
			t.Setenv("DOCKERY_PUBLIC_URL", tt.publicURL)
			cfg := &conf.Dockery{Token: conf.DockeryToken{PublicURL: tt.configURL}}
			if got := NewRegistryAuthRealm(cfg); got != tt.want {
				t.Errorf("NewRegistryAuthRealm() = %q, want %q", got, tt.want)
			}
		})
	}
}
