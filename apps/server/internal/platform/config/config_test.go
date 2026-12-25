package config

import (
	"net/netip"
	"slices"
	"testing"
)

func TestSecretKeyIsRequired(t *testing.T) {
	t.Setenv("ENV_FILE", "")
	t.Setenv("SECRET_KEY", "")
	if _, err := Load(); err == nil {
		t.Fatal("started without SECRET_KEY")
	}
	t.Setenv("SECRET_KEY", "k")
	c, err := Load()
	if err != nil || c.SecretKey != "k" {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestTrustedProxies(t *testing.T) {
	t.Setenv("SECRET_KEY", "k")
	t.Setenv("TRUSTED_PROXIES", "10.0.0.0/8, 192.168.1.2")
	c, err := Load()
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("192.168.1.2/32")}
	if err != nil || !slices.Equal(c.TrustedProxies, want) {
		t.Fatalf("%v %v", c, err)
	}
	t.Setenv("TRUSTED_PROXIES", "caddy")
	if _, err := Load(); err == nil {
		t.Fatal("accepted a host name")
	}
}
