package tunnel

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/omnitunnel/omnitunnel/internal/config"
)

// ProviderSpec holds metadata, URL extraction regexes, and command builder.
type ProviderSpec struct {
	Info       ProviderInfo
	URLRegexes []*regexp.Regexp
	ErrHints   map[string]string
	BuildArgs  func(req StartRequest, cfg *config.Config) (bin string, args []string, env []string, err error)
}

var registry = map[ProviderID]*ProviderSpec{}

func init() {
	registerAll()
}

// AllProviders returns metadata for every supported provider in display order.
func AllProviders() []ProviderInfo {
	order := []ProviderID{
		ProviderCloudflared,
		ProviderNgrok,
		ProviderLocalhostRun,
		ProviderPinggy,
		ProviderServeo,
		ProviderBore,
		ProviderLocalTunnel,
		ProviderTailscale,
		ProviderCustomSSH,
	}
	out := make([]ProviderInfo, 0, len(order))
	for _, id := range order {
		if spec, ok := registry[id]; ok {
			out = append(out, spec.Info)
		}
	}
	return out
}

// GetSpec returns the ProviderSpec for a given ProviderID.
func GetSpec(id ProviderID) (*ProviderSpec, bool) {
	spec, ok := registry[id]
	return spec, ok
}

func registerAll() {
	registry[ProviderCloudflared] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderCloudflared,
			Name:            "Cloudflare Tunnel",
			Description:     "Fast, free HTTPS quick tunnels via trycloudflare.com or named tunnels with token.",
			Binary:          "cloudflared",
			SupportsHTTP:    true,
			SupportsTCP:     false,
			RequiresAuth:    false,
			OptionalAuth:    true,
			AuthHint:        "Optional: paste Cloudflare Tunnel token for named/persistent tunnels. Quick tunnels need no auth.",
			AutoInstallable: true,
			InstallHint:     "omnitunnel install cloudflared",
			Website:         "https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`https://[a-zA-Z0-9-]+\.trycloudflare\.com`),
		},
		ErrHints: map[string]string{
			"Provided Tunnel token is not valid": "Your Cloudflare Tunnel token is invalid. Update it in Auth Settings.",
			"connection refused":                 "Local service on the target port is not responding (still starting or wrong port).",
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			tok := req.Token
			if tok == "" {
				tok = cfg.GetToken(string(ProviderCloudflared))
			}
			if tok != "" {
				return "cloudflared", []string{"tunnel", "--no-autoupdate", "run", "--token", tok}, nil, nil
			}
			host := req.Host
			if host == "" {
				host = "localhost"
			}
			proto := req.Protocol
			if proto == "" || proto == "tcp" {
				proto = "http"
			}
			target := fmt.Sprintf("%s://%s:%d", proto, host, req.Port)
			return "cloudflared", []string{"tunnel", "--no-autoupdate", "--url", target}, nil, nil
		},
	}

	registry[ProviderNgrok] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderNgrok,
			Name:            "ngrok",
			Description:     "Popular HTTP/HTTPS/TCP tunnel with inspector and custom domain support.",
			Binary:          "ngrok",
			SupportsHTTP:    true,
			SupportsTCP:     true,
			RequiresAuth:    true,
			OptionalAuth:    false,
			AuthHint:        "Requires free ngrok authtoken from https://dashboard.ngrok.com/get-started/your-authtoken",
			AutoInstallable: true,
			InstallHint:     "omnitunnel install ngrok",
			Website:         "https://ngrok.com",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`url=(https?://[^\s"]+|tcp://[^\s"]+)`),
			regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.ngrok(-free)?\.(app|io|dev)`),
		},
		ErrHints: map[string]string{
			"ERR_NGROK_4018": "ngrok authtoken is missing or invalid. Run: omnitunnel auth ngrok <TOKEN>",
			"ERR_NGROK_105":  "ngrok authentication failed. Check your authtoken.",
			"ERR_NGROK_108":  "Another ngrok agent session is active on your free plan.",
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			proto := req.Protocol
			if proto == "" {
				proto = "http"
			}
			host := req.Host
			if host == "" {
				host = "localhost"
			}
			addr := fmt.Sprintf("%s:%d", host, req.Port)
			args := []string{proto, addr, "--log=stdout"}
			if req.Subdomain != "" && proto == "http" {
				args = append(args, "--domain", req.Subdomain)
			}
			tok := req.Token
			if tok == "" {
				tok = cfg.GetToken(string(ProviderNgrok))
			}
			var env []string
			if tok != "" {
				env = append(env, "NGROK_AUTHTOKEN="+tok)
			}
			return "ngrok", args, env, nil
		},
	}

	registry[ProviderLocalhostRun] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderLocalhostRun,
			Name:            "localhost.run (SSH)",
			Description:     "Zero-install SSH reverse tunnel. Works anywhere OpenSSH is available.",
			Binary:          "ssh",
			SupportsHTTP:    true,
			SupportsTCP:     false,
			RequiresAuth:    false,
			OptionalAuth:    true,
			AuthHint:        "No account needed for free tunnels. Uses SSH key if present.",
			AutoInstallable: false,
			InstallHint:     "Install OpenSSH client (pkg install openssh / apt install openssh-client)",
			Website:         "https://localhost.run",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`https://[a-zA-Z0-9-]+\.lhr\.life`),
			regexp.MustCompile(`https://[a-zA-Z0-9-]+\.localhost\.run`),
		},
		ErrHints: map[string]string{
			"Permission denied": "SSH key authentication issue; try generating an SSH key with ssh-keygen.",
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			host := req.Host
			if host == "" {
				host = "localhost"
			}
			return "ssh", []string{
				"-o", "StrictHostKeyChecking=no",
				"-o", "UserKnownHostsFile=/dev/null",
				"-o", "ServerAliveInterval=30",
				"-R", fmt.Sprintf("80:%s:%d", host, req.Port),
				"nokey@localhost.run",
			}, nil, nil
		},
	}

	registry[ProviderPinggy] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderPinggy,
			Name:            "Pinggy (SSH)",
			Description:     "Fast SSH tunnel over port 443 (works behind restrictive firewalls).",
			Binary:          "ssh",
			SupportsHTTP:    true,
			SupportsTCP:     true,
			RequiresAuth:    false,
			OptionalAuth:    true,
			AuthHint:        "Optional: Pinggy Pro token for persistent URLs. Free 60-min tunnels need no token.",
			AutoInstallable: false,
			InstallHint:     "Install OpenSSH client",
			Website:         "https://pinggy.io",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.a\.free\.pinggy\.link`),
			regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.pinggy\.(link|io|online)`),
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			host := req.Host
			if host == "" {
				host = "localhost"
			}
			tok := req.Token
			if tok == "" {
				tok = cfg.GetToken(string(ProviderPinggy))
			}
			target := "a.pinggy.io"
			if tok != "" {
				target = tok + "@a.pinggy.io"
			}
			if req.Protocol == "tcp" {
				target = "tcp@" + target
				if tok != "" {
					target = tok + "+tcp@a.pinggy.io"
				}
			}
			return "ssh", []string{
				"-p", "443",
				"-o", "StrictHostKeyChecking=no",
				"-o", "UserKnownHostsFile=/dev/null",
				"-o", "ServerAliveInterval=30",
				"-R", fmt.Sprintf("0:%s:%d", host, req.Port),
				target,
			}, nil, nil
		},
	}

	registry[ProviderServeo] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderServeo,
			Name:            "Serveo (SSH)",
			Description:     "Classic SSH reverse tunnel supporting custom subdomains.",
			Binary:          "ssh",
			SupportsHTTP:    true,
			SupportsTCP:     true,
			RequiresAuth:    false,
			OptionalAuth:    false,
			AuthHint:        "No authentication required.",
			AutoInstallable: false,
			InstallHint:     "Install OpenSSH client",
			Website:         "https://serveo.net",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.serveo\.net`),
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			host := req.Host
			if host == "" {
				host = "localhost"
			}
			forward := fmt.Sprintf("80:%s:%d", host, req.Port)
			if req.Subdomain != "" {
				forward = fmt.Sprintf("%s:80:%s:%d", req.Subdomain, host, req.Port)
			}
			return "ssh", []string{
				"-o", "StrictHostKeyChecking=no",
				"-o", "UserKnownHostsFile=/dev/null",
				"-o", "ServerAliveInterval=30",
				"-R", forward,
				"serveo.net",
			}, nil, nil
		},
	}

	registry[ProviderBore] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderBore,
			Name:            "bore",
			Description:     "Minimalist, ultra-fast Rust TCP tunnel (bore.pub).",
			Binary:          "bore",
			SupportsHTTP:    true,
			SupportsTCP:     true,
			RequiresAuth:    false,
			OptionalAuth:    true,
			AuthHint:        "No auth required for public bore.pub; optional secret for private bore servers.",
			AutoInstallable: true,
			InstallHint:     "omnitunnel install bore",
			Website:         "https://github.com/ekzhang/bore",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`listening at ([a-zA-Z0-9.-]+:\d+)`),
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			args := []string{"local", fmt.Sprintf("%d", req.Port), "--to", "bore.pub"}
			if req.SSHHost != "" {
				args[3] = req.SSHHost
			}
			if req.SSHPort > 0 {
				args = append(args, "--port", fmt.Sprintf("%d", req.SSHPort))
			}
			tok := req.Token
			if tok == "" {
				tok = cfg.GetToken(string(ProviderBore))
			}
			if tok != "" {
				args = append(args, "--secret", tok)
			}
			return "bore", args, nil, nil
		},
	}

	registry[ProviderLocalTunnel] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderLocalTunnel,
			Name:            "LocalTunnel (lt)",
			Description:     "Node.js HTTP tunnel with custom subdomain support.",
			Binary:          "lt",
			SupportsHTTP:    true,
			SupportsTCP:     false,
			RequiresAuth:    false,
			OptionalAuth:    false,
			AuthHint:        "No auth required.",
			AutoInstallable: true,
			InstallHint:     "omnitunnel install localtunnel (or: npm install -g localtunnel)",
			Website:         "https://theboroer.github.io/localtunnel-www/",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.loca\.lt`),
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			args := []string{"--port", fmt.Sprintf("%d", req.Port)}
			if req.Subdomain != "" {
				args = append(args, "--subdomain", req.Subdomain)
			}
			if req.Host != "" {
				args = append(args, "--local-host", req.Host)
			}
			return "lt", args, nil, nil
		},
	}

	registry[ProviderTailscale] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderTailscale,
			Name:            "Tailscale Funnel",
			Description:     "Expose local services via your Tailscale tailnet.",
			Binary:          "tailscale",
			SupportsHTTP:    true,
			SupportsTCP:     false,
			RequiresAuth:    true,
			OptionalAuth:    false,
			AuthHint:        "Requires Tailscale daemon running and logged in (`tailscale up`).",
			AutoInstallable: false,
			InstallHint:     "Install Tailscale from https://tailscale.com/download",
			Website:         "https://tailscale.com/kb/1223/funnel",
		},
		URLRegexes: []*regexp.Regexp{
			regexp.MustCompile(`https://[a-zA-Z0-9.-]+\.ts\.net[^\s]*`),
		},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			return "tailscale", []string{"funnel", fmt.Sprintf("%d", req.Port)}, nil, nil
		},
	}

	registry[ProviderCustomSSH] = &ProviderSpec{
		Info: ProviderInfo{
			ID:              ProviderCustomSSH,
			Name:            "Custom SSH Tunnel",
			Description:     "Forward local port to your own VPS / Railway / remote SSH server.",
			Binary:          "ssh",
			SupportsHTTP:    true,
			SupportsTCP:     true,
			RequiresAuth:    false,
			OptionalAuth:    true,
			AuthHint:        "Provide your SSH host (e.g. user@your-vps.com) and remote port.",
			AutoInstallable: false,
			InstallHint:     "Install OpenSSH client",
			Website:         "https://www.openssh.com",
		},
		URLRegexes: []*regexp.Regexp{},
		BuildArgs: func(req StartRequest, cfg *config.Config) (string, []string, []string, error) {
			if req.SSHHost == "" {
				return "", nil, nil, fmt.Errorf("ssh_host is required for custom ssh tunnel (e.g. user@server.com)")
			}
			remotePort := req.SSHPort
			if remotePort == 0 {
				remotePort = 8080
			}
			host := req.Host
			if host == "" {
				host = "localhost"
			}
			return "ssh", []string{
				"-N",
				"-o", "StrictHostKeyChecking=no",
				"-o", "ServerAliveInterval=30",
				"-R", fmt.Sprintf("%d:%s:%d", remotePort, host, req.Port),
				req.SSHHost,
			}, nil, nil
		},
	}
}

// ExtractURL inspects a log line and returns the public URL if matched.
func (s *ProviderSpec) ExtractURL(line string) string {
	for _, re := range s.URLRegexes {
		m := re.FindStringSubmatch(line)
		if len(m) > 0 {
			url := m[0]
			if len(m) > 1 && strings.HasPrefix(url, "url=") {
				url = m[1]
			}
			if len(m) > 1 && strings.HasPrefix(url, "listening at ") {
				url = "http://" + m[1]
			}
			return strings.TrimRight(url, ".,;)")
		}
	}
	return ""
}
