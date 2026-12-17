package main

import (
	"slices"
	"strings"
	"testing"
)

func TestRequestSettings(t *testing.T) {
	t.Setenv("HTTP_TRUSTED_PROXIES", " cloudflared , ")
	t.Setenv("HTTP_MONITORS", "203.0.113.50,198.51.100.0/24")
	t.Setenv("HTTP_HOSTS", "dispute.example.com")
	t.Setenv("HTTP_DIRECT_CLIENTS", "false")
	r, err := requestSettings()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.TrustedProxies, []string{"cloudflared"}) || len(r.Monitors) != 2 || r.Hosts[0] != "dispute.example.com" || r.DirectClients {
		t.Fatalf("settings: %+v", r)
	}

	t.Setenv("HTTP_DIRECT_CLIENTS", "sometimes")
	if _, err := requestSettings(); err == nil || !strings.Contains(err.Error(), "HTTP_DIRECT_CLIENTS") {
		t.Fatalf("a bad HTTP_DIRECT_CLIENTS: %v", err)
	}
}
