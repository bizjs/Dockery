package biz

import "testing"

func TestParsePublicHost(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"empty", "", ""},
		{"whitespace only", "   ", ""},
		{"https domain", "https://registry.example.com", "registry.example.com"},
		{"https domain trailing slash", "https://registry.example.com/", "registry.example.com"},
		{"http localhost with port", "http://localhost:5001", "localhost:5001"},
		{"https with port and path", "https://reg.internal:8443/ignored", "reg.internal:8443"},
		{"bare host:port", "localhost:5001", "localhost:5001"},
		{"bare host with slash", "registry.example.com/sub", "registry.example.com"},
		{"invalid url with scheme", "http://", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParsePublicHost(tc.raw); got != tc.want {
				t.Errorf("ParsePublicHost(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestNewRegistryPublicHostUsesOnlyEnv(t *testing.T) {
	t.Setenv("DOCKERY_PUBLIC_URL", "")
	if got := NewRegistryPublicHost(); got != "" {
		t.Fatalf("NewRegistryPublicHost() with unset env = %q, want empty", got)
	}

	t.Setenv("DOCKERY_PUBLIC_URL", "https://registry.acme.io:5443/")
	if got := NewRegistryPublicHost(); got != "registry.acme.io:5443" {
		t.Fatalf("NewRegistryPublicHost() = %q, want registry.acme.io:5443", got)
	}
}
