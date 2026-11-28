package tunnel

import "time"

// TunnelStatus represents the lifecycle state of a tunnel.
type TunnelStatus string

const (
	StatusStarting TunnelStatus = "starting"
	StatusOnline   TunnelStatus = "online"
	StatusError    TunnelStatus = "error"
	StatusStopped  TunnelStatus = "stopped"
)

// ProviderID identifies a supported tunneling backend.
type ProviderID string

const (
	ProviderCloudflared  ProviderID = "cloudflared"
	ProviderNgrok        ProviderID = "ngrok"
	ProviderLocalhostRun ProviderID = "localhost.run"
	ProviderServeo       ProviderID = "serveo"
	ProviderPinggy       ProviderID = "pinggy"
	ProviderBore         ProviderID = "bore"
	ProviderLocalTunnel  ProviderID = "localtunnel"
	ProviderTailscale    ProviderID = "tailscale"
	ProviderCustomSSH    ProviderID = "ssh"
)

// ProviderInfo describes a tunneling provider, its requirements, and auth needs.
type ProviderInfo struct {
	ID              ProviderID `json:"id"`
	Name            string     `json:"name"`
	Description     string     `json:"description"`
	Binary          string     `json:"binary"`
	SupportsHTTP    bool       `json:"supports_http"`
	SupportsTCP     bool       `json:"supports_tcp"`
	RequiresAuth    bool       `json:"requires_auth"`
	OptionalAuth    bool       `json:"optional_auth"`
	AuthHint        string     `json:"auth_hint"`
	AutoInstallable bool       `json:"auto_installable"`
	InstallHint     string     `json:"install_hint"`
	Website         string     `json:"website"`
}

// DiagnosticStatus reports whether a provider is ready to run or what is missing.
type DiagnosticStatus struct {
	Provider         ProviderInfo `json:"provider"`
	Installed        bool         `json:"installed"`
	InstalledLocally bool         `json:"installed_locally"`
	BinaryPath       string       `json:"binary_path,omitempty"`
	Authenticated    bool         `json:"authenticated"`
	Ready            bool         `json:"ready"`
	Missing          []string     `json:"missing,omitempty"`
	Suggestions      []string     `json:"suggestions,omitempty"`
}

// StartRequest defines the parameters to launch a tunnel.
type StartRequest struct {
	Provider  ProviderID `json:"provider"`
	Port      int        `json:"port"`
	Host      string     `json:"host,omitempty"`      // defaults to localhost / 127.0.0.1
	Protocol  string     `json:"protocol,omitempty"`  // http, https, tcp
	Subdomain string     `json:"subdomain,omitempty"` // optional custom subdomain
	Token     string     `json:"token,omitempty"`     // optional one-off token override
	SSHHost   string     `json:"ssh_host,omitempty"`  // for custom ssh
	SSHPort   int        `json:"ssh_port,omitempty"`  // remote port for ssh/bore
	Name      string     `json:"name,omitempty"`      // friendly label
}

// LogEntry is a single line of output from a tunnel process.
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Stream    string    `json:"stream"` // stdout | stderr | system
	Message   string    `json:"message"`
}

// TunnelInstance represents an active or recently stopped tunnel.
type TunnelInstance struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Provider   ProviderID   `json:"provider"`
	LocalAddr  string       `json:"local_addr"`
	Protocol   string       `json:"protocol"`
	PublicURL  string       `json:"public_url"`
	Status     TunnelStatus `json:"status"`
	Error      string       `json:"error,omitempty"`
	Missing    []string     `json:"missing,omitempty"`
	StartedAt  time.Time    `json:"started_at"`
	StoppedAt  *time.Time   `json:"stopped_at,omitempty"`
	Command    string       `json:"command"`
	Logs       []LogEntry   `json:"logs,omitempty"`
}

// Event is pushed over SSE to connected Web Dashboard / CLI clients.
type Event struct {
	Type     string          `json:"type"` // tunnel_update | tunnel_log | tunnel_removed
	TunnelID string          `json:"tunnel_id"`
	Tunnel   *TunnelInstance `json:"tunnel,omitempty"`
	Log      *LogEntry       `json:"log,omitempty"`
}
