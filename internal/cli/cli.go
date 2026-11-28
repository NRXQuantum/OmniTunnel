package cli

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/omnitunnel/omnitunnel/internal/config"
	"github.com/omnitunnel/omnitunnel/internal/server"
	"github.com/omnitunnel/omnitunnel/internal/tunnel"
)

// Version is overridden at build time via -ldflags.
var Version = "dev"

// Run executes the CLI or launches the Web Dashboard if no subcommand is given.
func Run(args []string) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error loading config: %v\n", err)
		return 1
	}

	if len(args) == 0 {
		return runUI(cfg, nil)
	}

	cmd := args[0]
	rest := args[1:]

	switch cmd {
	case "ui", "web", "dashboard":
		return runUI(cfg, rest)
	case "up", "start":
		return runStart(cfg, rest)
	case "doctor", "status", "check":
		return runDoctor(cfg)
	case "install":
		return runInstall(cfg, rest)
	case "uninstall", "remove":
		return runUninstall(rest)
	case "auth":
		return runAuth(cfg, rest)
	case "providers", "list-providers":
		return runProviders()
	case "version", "-v", "--version":
		fmt.Printf("OmniTunnel %s (%s/%s)\n", Version, runtime.GOOS, runtime.GOARCH)
		return 0
	case "help", "-h", "--help":
		printUsage()
		return 0
	default:
		// Allow shorthand: `omnitunnel 5000` -> `omnitunnel up 5000`
		if p, err := strconv.Atoi(cmd); err == nil && p > 0 && p <= 65535 {
			return runStart(cfg, args)
		}
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", cmd)
		printUsage()
		return 1
	}
}

func runUI(cfg *config.Config, args []string) int {
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	port := fs.Int("port", cfg.DashboardPort, "Dashboard HTTP port")
	host := fs.String("host", "127.0.0.1", "Dashboard bind host")
	noOpen := fs.Bool("no-open", false, "Do not open browser automatically")
	if err := fs.Parse(args); err != nil {
		return 1
	}

	mgr := tunnel.NewManager(cfg)
	srv := server.New(mgr)

	addr := fmt.Sprintf("%s:%d", *host, *port)
	url := fmt.Sprintf("http://%s", addr)
	fmt.Printf("OmniTunnel Dashboard running at %s\n", url)
	fmt.Println("Press Ctrl+C to stop all tunnels and exit.")

	if !*noOpen {
		go func() {
			time.Sleep(350 * time.Millisecond)
			openBrowser(url)
		}()
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe(addr)
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	select {
	case <-sigCh:
		fmt.Println("\nShutting down active tunnels...")
		mgr.StopAll()
		return 0
	case err := <-errCh:
		if err != nil {
			fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
			return 1
		}
		return 0
	}
}

func runStart(cfg *config.Config, args []string) int {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	provider := fs.String("provider", cfg.DefaultProvider, "Tunnel provider (cloudflared, ngrok, localhost.run, pinggy, serveo, bore, localtunnel, tailscale, ssh)")
	fs.StringVar(provider, "p", cfg.DefaultProvider, "Tunnel provider (shorthand)")
	proto := fs.String("proto", "http", "Protocol (http, https, tcp)")
	host := fs.String("host", "localhost", "Local target host")
	subdomain := fs.String("subdomain", "", "Custom subdomain/domain")
	token := fs.String("token", "", "One-off auth token")
	sshHost := fs.String("ssh-host", "", "Remote SSH host (for ssh/bore)")
	sshPort := fs.Int("ssh-port", 0, "Remote port (for ssh/bore)")
	autoInstall := fs.Bool("auto-install", false, "Auto-download provider binary if missing")

	// Extract positional port before flags if provided: `omnitunnel up 5000 -p ngrok`
	var port int
	var flagArgs []string
	for _, a := range args {
		if port == 0 && !strings.HasPrefix(a, "-") {
			if p, err := strconv.Atoi(a); err == nil {
				port = p
				continue
			}
		}
		flagArgs = append(flagArgs, a)
	}
	if err := fs.Parse(flagArgs); err != nil {
		return 1
	}
	if port == 0 && fs.NArg() > 0 {
		if p, err := strconv.Atoi(fs.Arg(0)); err == nil {
			port = p
		}
	}
	if port <= 0 || port > 65535 {
		fmt.Fprintln(os.Stderr, "Error: please specify a valid port (1-65535), e.g.: omnitunnel up 5000")
		return 1
	}

	pid := tunnel.ProviderID(*provider)
	if *autoInstall {
		diag := tunnel.CheckProvider(pid, cfg)
		if !diag.Installed && diag.Provider.AutoInstallable {
			fmt.Printf("Installing %s...\n", pid)
			if path, err := tunnel.InstallProvider(pid); err != nil {
				fmt.Fprintf(os.Stderr, "Auto-install failed: %v\n", err)
				return 1
			} else {
				fmt.Printf("Installed %s at %s\n", pid, path)
			}
		}
	}

	mgr := tunnel.NewManager(cfg)
	ch := mgr.Subscribe()
	defer mgr.Unsubscribe(ch)

	inst, err := mgr.Start(tunnel.StartRequest{
		Provider:  pid,
		Port:      port,
		Host:      *host,
		Protocol:  *proto,
		Subdomain: *subdomain,
		Token:     *token,
		SSHHost:   *sshHost,
		SSHPort:   *sshPort,
	})
	if err != nil {
		var missingErr *tunnel.MissingRequirementError
		if errors.As(err, &missingErr) {
			fmt.Fprintf(os.Stderr, "\n[MISSING REQUIREMENTS] %s\n", missingErr.Error())
			for _, m := range missingErr.Missing {
				fmt.Fprintf(os.Stderr, "  - %s\n", m)
			}
			if len(missingErr.Suggestions) > 0 {
				fmt.Fprintln(os.Stderr, "\nHow to fix:")
				for _, s := range missingErr.Suggestions {
					fmt.Fprintf(os.Stderr, "  -> %s\n", s)
				}
			}
			return 1
		}
		fmt.Fprintf(os.Stderr, "Error starting tunnel: %v\n", err)
		return 1
	}

	fmt.Printf("Starting %s tunnel to %s...\n", inst.Provider, inst.LocalAddr)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)

	urlPrinted := false
	for {
		select {
		case <-sigCh:
			fmt.Println("\nStopping tunnel...")
			mgr.StopAll()
			return 0
		case ev, ok := <-ch:
			if !ok {
				return 0
			}
			if ev.TunnelID != inst.ID {
				continue
			}
			switch ev.Type {
			case "tunnel_log":
				if ev.Log != nil {
					fmt.Printf("[%s] %s\n", ev.Log.Stream, ev.Log.Message)
				}
			case "tunnel_update":
				if ev.Tunnel != nil {
					if ev.Tunnel.PublicURL != "" && !urlPrinted {
						urlPrinted = true
						fmt.Printf("\n========================================\n")
						fmt.Printf("  PUBLIC URL: %s\n", ev.Tunnel.PublicURL)
						fmt.Printf("  FORWARDING: %s\n", ev.Tunnel.LocalAddr)
						fmt.Printf("========================================\n\n")
					}
					if ev.Tunnel.Status == tunnel.StatusError {
						fmt.Fprintf(os.Stderr, "Tunnel error: %s\n", ev.Tunnel.Error)
						return 1
					}
					if ev.Tunnel.Status == tunnel.StatusStopped {
						return 0
					}
				}
			}
		}
	}
}

func runDoctor(cfg *config.Config) int {
	diags := tunnel.CheckAllProviders(cfg)
	fmt.Printf("OmniTunnel Diagnostics (%s/%s)\n", runtime.GOOS, runtime.GOARCH)
	fmt.Printf("Config dir: %s\n\n", config.DefaultDir())

	for _, d := range diags {
		status := "READY"
		if !d.Installed {
			status = "MISSING"
		} else if !d.Ready {
			status = "NEEDS AUTH"
		}
		fmt.Printf("[%-10s] %-16s (%s)\n", status, d.Provider.ID, d.Provider.Name)
		if d.BinaryPath != "" {
			fmt.Printf("             Binary: %s\n", d.BinaryPath)
		}
		for _, m := range d.Missing {
			fmt.Printf("             Missing: %s\n", m)
		}
		for _, s := range d.Suggestions {
			fmt.Printf("             Hint: %s\n", s)
		}
	}
	return 0
}

func runInstall(cfg *config.Config, args []string) int {
	var targets []tunnel.ProviderID
	if len(args) > 0 {
		for _, a := range args {
			targets = append(targets, tunnel.ProviderID(a))
		}
	} else {
		// Interactive selection so the user downloads only what they want
		var installable []tunnel.DiagnosticStatus
		for _, d := range tunnel.CheckAllProviders(cfg) {
			if d.Provider.AutoInstallable {
				installable = append(installable, d)
			}
		}
		fmt.Println("Select providers to download (nothing is pre-installed):")
		for i, d := range installable {
			state := "Not Installed"
			if d.Installed {
				state = "Installed"
			}
			fmt.Printf("  %d) %-14s %-20s [%s]\n", i+1, d.Provider.ID, d.Provider.Name, state)
		}
		fmt.Print("Enter numbers separated by space/comma (e.g. 1 3) or 'all': ")
		reader := bufio.NewReader(os.Stdin)
		line, _ := reader.ReadString('\n')
		line = strings.TrimSpace(line)
		if line == "" {
			fmt.Println("No provider selected.")
			return 0
		}
		if strings.EqualFold(line, "all") {
			for _, d := range installable {
				targets = append(targets, d.Provider.ID)
			}
		} else {
			fields := strings.FieldsFunc(line, func(r rune) bool {
				return r == ' ' || r == ',' || r == '\t'
			})
			for _, f := range fields {
				if idx, err := strconv.Atoi(f); err == nil && idx >= 1 && idx <= len(installable) {
					targets = append(targets, installable[idx-1].Provider.ID)
				} else {
					targets = append(targets, tunnel.ProviderID(f))
				}
			}
		}
	}

	if len(targets) == 0 {
		fmt.Println("No valid providers selected.")
		return 1
	}

	exitCode := 0
	for _, id := range targets {
		fmt.Printf("Downloading and installing %s...\n", id)
		path, err := tunnel.InstallProvider(id)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Install failed (%s): %v\n", id, err)
			exitCode = 1
			continue
		}
		fmt.Printf("Successfully installed %s to %s\n", id, path)
	}
	return exitCode
}

func runUninstall(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: omnitunnel uninstall <provider>...")
		return 1
	}
	exitCode := 0
	for _, a := range args {
		id := tunnel.ProviderID(a)
		if err := tunnel.UninstallProvider(id); err != nil {
			fmt.Fprintf(os.Stderr, "Remove failed (%s): %v\n", id, err)
			exitCode = 1
			continue
		}
		fmt.Printf("Removed %s.\n", id)
	}
	return exitCode
}

func runAuth(cfg *config.Config, args []string) int {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "Usage: omnitunnel auth <provider> <token>")
		return 1
	}
	provider := args[0]
	token := args[1]
	if err := cfg.SetToken(provider, token); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to save token: %v\n", err)
		return 1
	}
	fmt.Printf("Saved auth token for %s.\n", provider)
	return 0
}

func runProviders() int {
	for _, p := range tunnel.AllProviders() {
		fmt.Printf("%-15s %-22s %s\n", p.ID, p.Name, p.Description)
	}
	return 0
}

func openBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "android":
		if _, err := exec.LookPath("termux-open-url"); err == nil {
			cmd = exec.Command("termux-open-url", url)
		}
	default:
		if _, err := exec.LookPath("xdg-open"); err == nil {
			cmd = exec.Command("xdg-open", url)
		}
	}
	if cmd != nil {
		_ = cmd.Start()
	}
}

func printUsage() {
	fmt.Printf(`OmniTunnel %s — All-in-One Tunnel Manager

Usage:
  omnitunnel                       Launch the Web Dashboard UI
  omnitunnel ui [--port 4040]      Launch Web Dashboard on a custom port
  omnitunnel up <port> [flags]     Start a tunnel to a local port
  omnitunnel <port> [flags]        Shorthand for 'omnitunnel up <port>'
  omnitunnel doctor                  Check installed providers, auth & missing items
  omnitunnel install [providers...]  Interactively choose & download providers
  omnitunnel uninstall <providers>   Remove downloaded providers
  omnitunnel auth <provider> <tok>   Save an authentication token
  omnitunnel providers             List all supported tunnel providers
  omnitunnel version               Show version info

Examples:
  omnitunnel up 5000 -p cloudflared --auto-install
  omnitunnel up 5000 -p ngrok
  omnitunnel up 3000 -p localhost.run
  omnitunnel up 8000 -p pinggy
  omnitunnel up 5000 -p ssh --ssh-host user@my-vps.com --ssh-port 9000
`, Version)
}
