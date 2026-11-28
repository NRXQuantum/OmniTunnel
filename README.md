# OmniTunnel

**All-in-One Cross-Platform Tunnel Manager** (Web Dashboard + CLI + Android APK).
Unifies `cloudflared`, `ngrok`, `localhost.run`, `Pinggy`, `Serveo`, `bore`, `LocalTunnel`, `Tailscale Funnel`, and custom `SSH` reverse tunnels into a single tool.

## Features
- **Web Dashboard + CLI + Android APK**: Run `omnitunnel` to open the modern Web Dashboard, or use `omnitunnel up 5000` in your terminal.
- **All Major Providers**: Cloudflare Tunnel (`trycloudflare.com` & named tunnels), ngrok, localhost.run, Pinggy, Serveo, bore, LocalTunnel, Tailscale Funnel, and custom SSH (`user@host`).
- **Smart Diagnostics (`doctor`)**: Detects missing binaries or missing auth tokens and shows exact fix instructions.
- **One-Click Auto-Installer**: Automatically downloads `cloudflared`, `ngrok`, or `bore` into `~/.omnitunnel/bin`.
- **Cross-Platform**: Builds natively for **Android (APK + Termux)**, **macOS (Intel & Apple Silicon)**, **Linux (amd64 & arm64)**, and **Windows (amd64 & arm64)**.

## Quick Start

### Web Dashboard (App Mode)
```bash
omnitunnel
# Opens http://127.0.0.1:4040 automatically
```

### CLI Mode
```bash
# Start Cloudflare quick tunnel on port 5000 (auto-installs cloudflared if missing)
omnitunnel up 5000 -p cloudflared --auto-install

# Start ngrok tunnel
omnitunnel auth ngrok <YOUR_NGROK_TOKEN>
omnitunnel up 5000 -p ngrok

# Start SSH tunnels (no extra binary needed!)
omnitunnel up 5000 -p localhost.run
omnitunnel up 5000 -p pinggy
omnitunnel up 5000 -p serveo

# Check what is installed or missing
omnitunnel doctor
```

## Automated GitHub Releases
Push a version tag (e.g. `v1.0.0`) or run the **Build & Release OmniTunnel** workflow manually from the GitHub Actions tab.
GitHub Actions will automatically:
1. Run unit tests (`go test -v ./...`)
2. Build binaries for Linux, macOS, Windows, and Android/Termux
3. Build `OmniTunnel-android.apk`
4. Publish all artifacts to the **GitHub Releases** page.
