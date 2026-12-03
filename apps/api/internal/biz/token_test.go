package biz

import (
	"testing"
	"time"
)

func TestNewTokenIssuerRequiresKeystore(t *testing.T) {
	_, err := NewTokenIssuer(nil, TokenIssuerConfig{Issuer: "dockery-api", Audience: "dockery", TTL: time.Minute})
	if err == nil {
		t.Fatal("nil keystore should fail validation")
	}
}
