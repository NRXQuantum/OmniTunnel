package tunnel

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/omnitunnel/omnitunnel/internal/config"
)

func newHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	// On Android (outside Termux), /etc/resolv.conf does not exist, so Go's default
	// DNS resolver falls back to 127.0.0.1:53. Use public DNS if resolv.conf is absent.
	if _, err := os.Stat("/etc/resolv.conf"); err != nil {
		dialer.Resolver = &net.Resolver{
			PreferGo: true,
			Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
				d := net.Dialer{Timeout: 5 * time.Second}
				return d.DialContext(ctx, "udp", "1.1.1.1:53")
			},
		}
	}
	return &http.Client{
		Timeout: 5 * time.Minute,
		Transport: &http.Transport{
			DialContext: dialer.DialContext,
		},
	}
}

// InstallProvider downloads and installs a supported provider binary into ~/.omnitunnel/bin.
func InstallProvider(id ProviderID) (string, error) {
	if id == ProviderLocalTunnel {
		return installLocalTunnel()
	}

	url, archiveType, binName, err := downloadSpec(id, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}

	destDir := config.BinDir()
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", err
	}

	client := newHTTPClient()
	resp, err := client.Get(url)
	if err != nil {
		return "", fmt.Errorf("download failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed: HTTP %d from %s", resp.StatusCode, url)
	}

	exeSuffix := ""
	if runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}
	destPath := filepath.Join(destDir, binName+exeSuffix)

	switch archiveType {
	case "raw":
		if err := writeExecutable(destPath, resp.Body); err != nil {
			return "", err
		}
	case "tgz":
		if err := extractFromTarGz(resp.Body, binName+exeSuffix, destPath); err != nil {
			return "", err
		}
	case "zip":
		tmpFile, err := os.CreateTemp("", "omnitunnel-dl-*.zip")
		if err != nil {
			return "", err
		}
		tmpName := tmpFile.Name()
		defer os.Remove(tmpName)
		if _, err := io.Copy(tmpFile, resp.Body); err != nil {
			tmpFile.Close()
			return "", err
		}
		tmpFile.Close()
		if err := extractFromZip(tmpName, binName+exeSuffix, destPath); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("unsupported archive type: %s", archiveType)
	}

	return destPath, nil
}

func downloadSpec(id ProviderID, goos, goarch string) (url, archiveType, binName string, err error) {
	// Android Termux runs Linux ELF binaries
	if goos == "android" {
		goos = "linux"
	}

	switch id {
	case ProviderCloudflared:
		base := "https://github.com/cloudflare/cloudflared/releases/latest/download/"
		switch goos {
		case "linux":
			switch goarch {
			case "amd64":
				return base + "cloudflared-linux-amd64", "raw", "cloudflared", nil
			case "arm64":
				return base + "cloudflared-linux-arm64", "raw", "cloudflared", nil
			case "arm":
				return base + "cloudflared-linux-arm", "raw", "cloudflared", nil
			}
		case "darwin":
			if goarch == "arm64" {
				return base + "cloudflared-darwin-arm64.tgz", "tgz", "cloudflared", nil
			}
			return base + "cloudflared-darwin-amd64.tgz", "tgz", "cloudflared", nil
		case "windows":
			return base + "cloudflared-windows-amd64.exe", "raw", "cloudflared", nil
		}

	case ProviderNgrok:
		base := "https://bin.equinox.io/c/bNyj1mQVY4c/"
		switch goos {
		case "linux":
			switch goarch {
			case "amd64":
				return base + "ngrok-v3-stable-linux-amd64.tgz", "tgz", "ngrok", nil
			case "arm64":
				return base + "ngrok-v3-stable-linux-arm64.tgz", "tgz", "ngrok", nil
			case "arm":
				return base + "ngrok-v3-stable-linux-arm.tgz", "tgz", "ngrok", nil
			}
		case "darwin":
			if goarch == "arm64" {
				return base + "ngrok-v3-stable-darwin-arm64.zip", "zip", "ngrok", nil
			}
			return base + "ngrok-v3-stable-darwin-amd64.zip", "zip", "ngrok", nil
		case "windows":
			return base + "ngrok-v3-stable-windows-amd64.zip", "zip", "ngrok", nil
		}

	case ProviderBore:
		ver := "v0.5.2"
		base := "https://github.com/ekzhang/bore/releases/download/" + ver + "/"
		switch goos {
		case "linux":
			if goarch == "arm64" {
				return base + "bore-" + ver + "-aarch64-unknown-linux-musl.tar.gz", "tgz", "bore", nil
			}
			return base + "bore-" + ver + "-x86_64-unknown-linux-musl.tar.gz", "tgz", "bore", nil
		case "darwin":
			if goarch == "arm64" {
				return base + "bore-" + ver + "-aarch64-apple-darwin.tar.gz", "tgz", "bore", nil
			}
			return base + "bore-" + ver + "-x86_64-apple-darwin.tar.gz", "tgz", "bore", nil
		case "windows":
			return base + "bore-" + ver + "-x86_64-pc-windows-msvc.zip", "zip", "bore", nil
		}
	}

	return "", "", "", fmt.Errorf("auto-install is not supported for %s on %s/%s", id, goos, goarch)
}

func writeExecutable(dest string, r io.Reader) error {
	tmp := dest + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	f.Close()
	return os.Rename(tmp, dest)
}

func extractFromTarGz(r io.Reader, targetName, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer gz.Close()

	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if filepath.Base(hdr.Name) == targetName && hdr.Typeflag == tar.TypeReg {
			return writeExecutable(dest, tr)
		}
	}
	return fmt.Errorf("%s not found in tar.gz archive", targetName)
}

func extractFromZip(zipPath, targetName, dest string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	for _, f := range zr.File {
		if strings.EqualFold(filepath.Base(f.Name), targetName) && !f.FileInfo().IsDir() {
			rc, err := f.Open()
			if err != nil {
				return err
			}
			defer rc.Close()
			return writeExecutable(dest, rc)
		}
	}
	return fmt.Errorf("%s not found in zip archive", targetName)
}

func installLocalTunnel() (string, error) {
	npmPath, err := exec.LookPath("npm")
	if err != nil {
		return "", fmt.Errorf("npm is required to auto-install localtunnel (install Node.js/npm first)")
	}
	npmDir := filepath.Join(config.DefaultDir(), "npm")
	if err := os.MkdirAll(npmDir, 0755); err != nil {
		return "", err
	}
	cmd := exec.Command(npmPath, "install", "--prefix", npmDir, "--no-audit", "--no-fund", "localtunnel")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("npm install localtunnel failed: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	binName := "lt"
	if runtime.GOOS == "windows" {
		binName = "lt.cmd"
	}
	binPath := filepath.Join(npmDir, "node_modules", ".bin", binName)
	if _, err := os.Stat(binPath); err != nil {
		return "", fmt.Errorf("localtunnel installed but binary not found at %s", binPath)
	}
	return binPath, nil
}

// UninstallProvider removes an OmniTunnel-downloaded provider binary from ~/.omnitunnel.
func UninstallProvider(id ProviderID) error {
	if id == ProviderLocalTunnel {
		npmDir := filepath.Join(config.DefaultDir(), "npm")
		if _, err := os.Stat(npmDir); os.IsNotExist(err) {
			return fmt.Errorf("localtunnel is not installed locally in OmniTunnel")
		}
		return os.RemoveAll(npmDir)
	}
	spec, ok := GetSpec(id)
	if !ok {
		return fmt.Errorf("unknown provider: %s", id)
	}
	exeSuffix := ""
	if runtime.GOOS == "windows" {
		exeSuffix = ".exe"
	}
	binPath := filepath.Join(config.BinDir(), spec.Info.Binary+exeSuffix)
	if _, err := os.Stat(binPath); os.IsNotExist(err) {
		return fmt.Errorf("%s is not installed in %s", id, config.BinDir())
	}
	return os.Remove(binPath)
}
