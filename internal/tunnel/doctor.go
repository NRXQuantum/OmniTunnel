package tunnel

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/omnitunnel/omnitunnel/internal/config"
)

// ResolveBinary finds a provider binary in custom path, ~/.omnitunnel/bin, or system PATH.
func ResolveBinary(binName string, cfg *config.Config) (string, bool) {
	if cfg != nil {
		if custom := cfg.GetBinPath(binName); custom != "" {
			if _, err := os.Stat(custom); err == nil {
				return custom, true
			}
		}
	}

	exeSuffix := ""
	if runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}

	localBin := filepath.Join(config.BinDir(), binName+exeSuffix)
	if _, err := os.Stat(localBin); err == nil {
		return localBin, true
	}

	npmBinName := binName
	if runtime.GOOS == "windows" {
		npmBinName += ".cmd"
	}
	npmBin := filepath.Join(config.DefaultDir(), "npm", "node_modules", ".bin", npmBinName)
	if _, err := os.Stat(npmBin); err == nil {
		return npmBin, true
	}

	if path, err := exec.LookPath(binName); err == nil {
		return path, true
	}
	return "", false
}

// CheckAllProviders runs diagnostics on all supported providers and reports any missing binaries or auth.
func CheckAllProviders(cfg *config.Config) []DiagnosticStatus {
	providers := AllProviders()
	results := make([]DiagnosticStatus, 0, len(providers))
	for _, p := range providers {
		results = append(results, CheckProvider(p.ID, cfg))
	}
	return results
}

// CheckProvider diagnoses a single provider's readiness, binary, and authentication status.
func CheckProvider(id ProviderID, cfg *config.Config) DiagnosticStatus {
	spec, ok := GetSpec(id)
	if !ok {
		return DiagnosticStatus{
			Missing: []string{fmt.Sprintf("unknown provider %q", id)},
		}
	}

	info := spec.Info
	diag := DiagnosticStatus{
		Provider: info,
	}

	binPath, found := ResolveBinary(info.Binary, cfg)
	diag.Installed = found
	diag.BinaryPath = binPath
	if found && strings.HasPrefix(binPath, config.DefaultDir()) {
		diag.InstalledLocally = true
	}
	if !found {
		diag.Missing = append(diag.Missing, fmt.Sprintf("binary '%s' not found", info.Binary))
		if info.AutoInstallable {
			diag.Suggestions = append(diag.Suggestions, fmt.Sprintf("Click 'Install' in Dashboard or run: %s", info.InstallHint))
		} else {
			diag.Suggestions = append(diag.Suggestions, info.InstallHint)
		}
	}

	// Check authentication status
	authOK, authMissing, authSuggest := checkAuth(id, cfg)
	diag.Authenticated = authOK
	if !authOK && info.RequiresAuth {
		diag.Missing = append(diag.Missing, authMissing...)
		diag.Suggestions = append(diag.Suggestions, authSuggest...)
	} else if !authOK && info.OptionalAuth && len(authSuggest) > 0 {
		// Not blocking, just informational
		diag.Suggestions = append(diag.Suggestions, authSuggest...)
	}

	diag.Ready = diag.Installed && (!info.RequiresAuth || diag.Authenticated)
	return diag
}

func checkAuth(id ProviderID, cfg *config.Config) (ok bool, missing []string, suggestions []string) {
	hasSaved := cfg != nil && cfg.GetToken(string(id)) != ""
	home, _ := os.UserHomeDir()

	switch id {
	case ProviderNgrok:
		if hasSaved || os.Getenv("NGROK_AUTHTOKEN") != "" {
			return true, nil, nil
		}
		// Check standard ngrok config files
		candidates := []string{
			filepath.Join(home, ".config", "ngrok", "ngrok.yml"),
			filepath.Join(home, ".ngrok2", "ngrok.yml"),
		}
		if runtime.GOOS == "darwin" {
			candidates = append(candidates, filepath.Join(home, "Library", "Application Support", "ngrok", "ngrok.yml"))
		} else if runtime.GOOS == "windows" {
			if appData := os.Getenv("LOCALAPPDATA"); appData != "" {
				candidates = append(candidates, filepath.Join(appData, "ngrok", "ngrok.yml"))
			}
		}
		for _, c := range candidates {
			if data, err := os.ReadFile(c); err == nil && strings.Contains(string(data), "authtoken:") {
				return true, nil, nil
			}
		}
		return false,
			[]string{"ngrok authtoken not configured"},
			[]string{"Set your ngrok authtoken in Auth Settings or run: omnitunnel auth ngrok <YOUR_TOKEN>"}

	case ProviderCloudflared:
		if hasSaved {
			return true, nil, nil
		}
		return false, nil, []string{"Quick tunnels work without auth. Add a token only for named tunnels."}

	case ProviderTailscale:
		if path, err := exec.LookPath("tailscale"); err == nil {
			out, err := exec.Command(path, "status", "--json").Output()
			if err == nil && strings.Contains(string(out), `"BackendState":"Running"`) {
				return true, nil, nil
			}
		}
		return false,
			[]string{"Tailscale is not logged in or daemon is not running"},
			[]string{"Run 'tailscale up' and enable Funnel in your Tailscale admin console."}

	case ProviderPinggy:
		if hasSaved {
			return true, nil, nil
		}
		return false, nil, []string{"Free 60-min tunnels work without a token. Add a Pinggy token for persistent URLs."}

	default:
		return true, nil, nil
	}
}
