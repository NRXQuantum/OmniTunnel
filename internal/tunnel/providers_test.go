package tunnel

import (
	"testing"

	"github.com/omnitunnel/omnitunnel/internal/config"
)

func TestAllProvidersRegistered(t *testing.T) {
	providers := AllProviders()
	if len(providers) < 8 {
		t.Fatalf("expected at least 8 providers, got %d", len(providers))
	}
}

func TestExtractURL(t *testing.T) {
	cases := []struct {
		provider ProviderID
		line     string
		want     string
	}{
		{
			provider: ProviderCloudflared,
			line:     "2026-11-28T10:00:00Z INF |  https://hello-world-123.trycloudflare.com  |",
			want:     "https://hello-world-123.trycloudflare.com",
		},
		{
			provider: ProviderNgrok,
			line:     `t=2026-11-28 lvl=info msg="started tunnel" url=https://abc123.ngrok-free.app`,
			want:     "https://abc123.ngrok-free.app",
		},
		{
			provider: ProviderLocalhostRun,
			line:     "tunneled with tls termination, https://xyz987.lhr.life",
			want:     "https://xyz987.lhr.life",
		},
		{
			provider: ProviderBore,
			line:     "listening at bore.pub:41234",
			want:     "http://bore.pub:41234",
		},
	}

	for _, tc := range cases {
		spec, ok := GetSpec(tc.provider)
		if !ok {
			t.Fatalf("missing spec for %s", tc.provider)
		}
		got := spec.ExtractURL(tc.line)
		if got != tc.want {
			t.Errorf("%s: ExtractURL(%q) = %q, want %q", tc.provider, tc.line, got, tc.want)
		}
	}
}

func TestBuildArgs(t *testing.T) {
	cfg := &config.Config{
		Tokens: map[string]string{"ngrok": "tok_123"},
	}
	spec, _ := GetSpec(ProviderCloudflared)
	bin, args, _, err := spec.BuildArgs(StartRequest{Port: 5000}, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if bin != "cloudflared" || len(args) == 0 {
		t.Fatalf("unexpected build result: bin=%s args=%v", bin, args)
	}
}
