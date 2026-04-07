package main

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var version = "dev"

const (
	nodeVersion   = "v22.15.0"
	ollamaVersion = "v0.6.5"
	ollamaModel   = "gemma4:e4"
	opencodePkg   = "opencode-ai"
)

func dataDir() string {
	exe, err := os.Executable()
	if err != nil {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".opencode-gemma4")
	}
	// Store everything next to the .exe so it's fully portable
	return filepath.Join(filepath.Dir(exe), "data")
}

func nodeDir() string { return filepath.Join(dataDir(), "node") }

func nodeExe() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(nodeDir(), "node.exe")
	}
	return filepath.Join(nodeDir(), "bin", "node")
}

func npmExe() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(nodeDir(), "npm.cmd")
	}
	return filepath.Join(nodeDir(), "bin", "npm")
}

func ollamaDir() string { return filepath.Join(dataDir(), "ollama") }

func ollamaExe() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(ollamaDir(), "ollama.exe")
	}
	return filepath.Join(ollamaDir(), "ollama")
}

func opencodeDir() string { return filepath.Join(dataDir(), "opencode") }

func opencodeBin() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(opencodeDir(), "node_modules", ".bin", "opencode.cmd")
	}
	return filepath.Join(opencodeDir(), "node_modules", ".bin", "opencode")
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--launcher-version" {
		fmt.Println("opencode-gemma4 launcher", version)
		return
	}

	if err := ensureSetup(); err != nil {
		fmt.Fprintf(os.Stderr, "Setup failed: %v\n", err)
		os.Exit(1)
	}

	if err := startOllama(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to start Ollama: %v\n", err)
		os.Exit(1)
	}

	if err := pullModel(); err != nil {
		fmt.Fprintf(os.Stderr, "Failed to pull model: %v\n", err)
		os.Exit(1)
	}

	runOpencode()
}

func ensureSetup() error {
	os.MkdirAll(dataDir(), 0755)

	if _, err := os.Stat(nodeExe()); os.IsNotExist(err) {
		fmt.Println("[opencode-gemma4] Downloading Node.js", nodeVersion, "...")
		if err := downloadNode(); err != nil {
			return fmt.Errorf("Node.js download: %w", err)
		}
		fmt.Println("[opencode-gemma4] Node.js ready.")
	}

	if _, err := os.Stat(ollamaExe()); os.IsNotExist(err) {
		fmt.Println("[opencode-gemma4] Downloading Ollama", ollamaVersion, "...")
		if err := downloadOllama(); err != nil {
			return fmt.Errorf("Ollama download: %w", err)
		}
		fmt.Println("[opencode-gemma4] Ollama ready.")
	}

	if _, err := os.Stat(opencodeBin()); os.IsNotExist(err) {
		fmt.Println("[opencode-gemma4] Installing opencode-ai ...")
		if err := installOpencode(); err != nil {
			return fmt.Errorf("opencode install: %w", err)
		}
		fmt.Println("[opencode-gemma4] opencode-ai ready.")
	}

	return nil
}

// startOllama checks if Ollama is running; if not, starts it in the background.
func startOllama() error {
	if ollamaRunning() {
		return nil
	}

	fmt.Println("[opencode-gemma4] Starting Ollama server ...")
	cmd := exec.Command(ollamaExe(), "serve")
	cmd.Env = append(os.Environ(), ollamaEnv()...)
	if err := cmd.Start(); err != nil {
		return err
	}

	// Wait up to 15 seconds for Ollama to be ready
	for i := 0; i < 30; i++ {
		time.Sleep(500 * time.Millisecond)
		if ollamaRunning() {
			return nil
		}
	}
	return fmt.Errorf("Ollama did not become ready in time")
}

func ollamaRunning() bool {
	resp, err := http.Get("http://localhost:11434")
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == 200
}

func pullModel() error {
	fmt.Println("[opencode-gemma4] Pulling model", ollamaModel, "(skip if cached) ...")
	cmd := exec.Command(ollamaExe(), "pull", ollamaModel)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), ollamaEnv()...)
	return cmd.Run()
}

func runOpencode() {
	args := append([]string{"--model", "ollama/" + ollamaModel}, os.Args[1:]...)
	cmd := exec.Command(opencodeBin(), args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = nodeEnv()

	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// ollamaEnv returns PATH env with ollama dir prepended.
func ollamaEnv() []string {
	if runtime.GOOS == "windows" {
		return []string{fmt.Sprintf("PATH=%s;%s", ollamaDir(), os.Getenv("PATH"))}
	}
	return []string{fmt.Sprintf("PATH=%s:%s", ollamaDir(), os.Getenv("PATH"))}
}

// nodeEnv returns PATH env with node dir prepended.
func nodeEnv() []string {
	env := os.Environ()
	if runtime.GOOS == "windows" {
		env = append(env, fmt.Sprintf("PATH=%s;%s", nodeDir(), os.Getenv("PATH")))
	} else {
		env = append(env, fmt.Sprintf("PATH=%s/bin:%s", nodeDir(), os.Getenv("PATH")))
	}
	return env
}

// ── Node.js download ──────────────────────────────────────────────────────────

func downloadNode() error {
	arch := map[string]string{"amd64": "x64", "arm64": "arm64"}[runtime.GOARCH]
	if arch == "" {
		arch = runtime.GOARCH
	}

	var url string
	switch runtime.GOOS {
	case "windows":
		url = fmt.Sprintf("https://nodejs.org/dist/%s/node-%s-win-%s.zip", nodeVersion, nodeVersion, arch)
	case "darwin":
		url = fmt.Sprintf("https://nodejs.org/dist/%s/node-%s-darwin-%s.tar.gz", nodeVersion, nodeVersion, arch)
	case "linux":
		url = fmt.Sprintf("https://nodejs.org/dist/%s/node-%s-linux-%s.tar.gz", nodeVersion, nodeVersion, arch)
	default:
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}

	tmp := filepath.Join(dataDir(), "node-download")
	if err := downloadFile(url, tmp); err != nil {
		return err
	}
	defer os.Remove(tmp)

	os.MkdirAll(nodeDir(), 0755)
	if runtime.GOOS == "windows" {
		return extractZipFlat(tmp, nodeDir())
	}
	return extractTarGzFlat(tmp, nodeDir())
}

// ── Ollama download ───────────────────────────────────────────────────────────

func downloadOllama() error {
	os.MkdirAll(ollamaDir(), 0755)

	var url string
	switch runtime.GOOS {
	case "windows":
		url = fmt.Sprintf("https://github.com/ollama/ollama/releases/download/%s/ollama-windows-amd64.zip", ollamaVersion)
		tmp := filepath.Join(dataDir(), "ollama-download")
		if err := downloadFile(url, tmp); err != nil {
			return err
		}
		defer os.Remove(tmp)
		return extractZipFlat(tmp, ollamaDir())

	case "darwin":
		arch := "darwin"
		if runtime.GOARCH == "arm64" {
			arch = "darwin-arm64"
		}
		url = fmt.Sprintf("https://github.com/ollama/ollama/releases/download/%s/ollama-%s", ollamaVersion, arch)
		dest := ollamaExe()
		if err := downloadFile(url, dest); err != nil {
			return err
		}
		return os.Chmod(dest, 0755)

	case "linux":
		url = fmt.Sprintf("https://github.com/ollama/ollama/releases/download/%s/ollama-linux-amd64.tgz", ollamaVersion)
		tmp := filepath.Join(dataDir(), "ollama-download")
		if err := downloadFile(url, tmp); err != nil {
			return err
		}
		defer os.Remove(tmp)
		return extractTarGzFlat(tmp, ollamaDir())

	default:
		return fmt.Errorf("unsupported OS: %s", runtime.GOOS)
	}
}

// ── opencode-ai install via npm ───────────────────────────────────────────────

func installOpencode() error {
	os.MkdirAll(opencodeDir(), 0755)
	pkgJSON := filepath.Join(opencodeDir(), "package.json")
	os.WriteFile(pkgJSON, []byte(`{"private":true}`), 0644)

	cmd := exec.Command(npmExe(), "install", opencodePkg)
	cmd.Dir = opencodeDir()
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Env = nodeEnv()
	return cmd.Run()
}

// ── Download helper ───────────────────────────────────────────────────────────

func downloadFile(url, dest string) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d for %s", resp.StatusCode, url)
	}

	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer f.Close()

	written, err := io.Copy(f, resp.Body)
	if err != nil {
		return err
	}
	fmt.Printf("[opencode-gemma4] Downloaded %.1f MB\n", float64(written)/1024/1024)
	return nil
}

// ── Archive helpers ───────────────────────────────────────────────────────────

// extractZipFlat extracts a zip stripping the top-level directory.
func extractZipFlat(src, dest string) error {
	r, err := zip.OpenReader(src)
	if err != nil {
		return err
	}
	defer r.Close()

	for _, f := range r.File {
		parts := strings.SplitN(f.Name, "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		fullPath := filepath.Join(dest, parts[1])

		if f.FileInfo().IsDir() {
			os.MkdirAll(fullPath, 0755)
			continue
		}
		os.MkdirAll(filepath.Dir(fullPath), 0755)

		out, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return err
		}
		rc, err := f.Open()
		if err != nil {
			out.Close()
			return err
		}
		io.Copy(out, rc)
		rc.Close()
		out.Close()
	}
	return nil
}

// extractTarGzFlat extracts a tar.gz stripping the top-level directory.
func extractTarGzFlat(src, dest string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()

	gz, err := gzip.NewReader(f)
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

		// Strip top-level directory
		parts := strings.SplitN(hdr.Name, "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		fullPath := filepath.Join(dest, parts[1])

		if hdr.FileInfo().IsDir() {
			os.MkdirAll(fullPath, 0755)
			continue
		}
		os.MkdirAll(filepath.Dir(fullPath), 0755)

		out, err := os.OpenFile(fullPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, hdr.FileInfo().Mode())
		if err != nil {
			return err
		}
		io.Copy(out, tr)
		out.Close()
	}
	return nil
}
