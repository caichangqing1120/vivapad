package updater

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/update"
)

func TestNativeBetaPackageDelta(t *testing.T) {
	oldArchive, newArchive := os.Getenv("VIVAPAD_BETA_OLD_ARCHIVE"), os.Getenv("VIVAPAD_BETA_NEW_ARCHIVE")
	if oldArchive == "" && newArchive == "" {
		t.Skip("native package archives are supplied by the CI package job")
	}
	if oldArchive == "" || newArchive == "" {
		t.Fatal("both native package archives are required")
	}
	oldArchive, newArchive = absoluteBetaArchive(t, oldArchive), absoluteBetaArchive(t, newArchive)
	directory := t.TempDir()
	release := filepath.Join(directory, "release")
	if err := os.Mkdir(release, 0700); err != nil {
		t.Fatal(err)
	}
	newName := filepath.Base(newArchive)
	copyBetaFile(t, newArchive, filepath.Join(release, newName))
	if installer := os.Getenv("VIVAPAD_BETA_INSTALLER_ARCHIVE"); installer != "" {
		installer = absoluteBetaArchive(t, installer)
		copyBetaFile(t, installer, filepath.Join(release, filepath.Base(installer)))
	}

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(directory, "feed.key")
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(privateKey)), 0600); err != nil {
		t.Fatal(err)
	}
	var fullRequests, patchRequests atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, ".patch") {
			patchRequests.Add(1)
		} else if strings.Contains(request.URL.Path, "-darwin-") || strings.Contains(request.URL.Path, "-windows-") || strings.Contains(request.URL.Path, "-linux-") {
			fullRequests.Add(1)
		}
		http.FileServer(http.Dir(release)).ServeHTTP(writer, request)
	}))
	defer server.Close()

	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	root = filepath.Clean(filepath.Join(root, "../.."))
	command := exec.Command("go", "tool", "viva", "feed", "--key", keyPath, "--dir", release,
		"--out", filepath.Join(release, "latest.json"), "--app", AppID, "--version", "1.2.0-beta.1",
		"--channel", "beta", "--base-url", server.URL, "--patch-max-ratio", "0.6",
		"--patch-from", runtime.GOOS+"/"+runtime.GOARCH+"=0.1.0-beta.4="+oldArchive)
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("generate native beta feed: %v\n%s", err, output)
	}
	oldRoot := extractBetaPayload(t, oldArchive, filepath.Join(directory, "old"))
	newRoot := extractBetaPayload(t, newArchive, filepath.Join(directory, "new"))
	engine, err := New(directory, "0.1.0-beta.4", "beta", server.URL+"/latest.json", base64.StdEncoding.EncodeToString(publicKey), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	engine.installed = func() (string, string, error) { return oldRoot, payloadKind(), nil }
	candidate, err := engine.Check(t.Context())
	if err != nil || candidate == nil || candidate.PatchFrom() != "0.1.0-beta.4" {
		t.Fatalf("native beta feed omitted the real delta: %v %v", candidate, err)
	}
	prepared, err := engine.Prepare(t.Context(), candidate, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	if !prepared.IsDelta() || prepared.FellBack() || patchRequests.Load() == 0 || fullRequests.Load() != 0 {
		t.Fatalf("native beta did not apply the delta: %+v, patch=%d full=%d", prepared, patchRequests.Load(), fullRequests.Load())
	}
	if betaBinaryDigest(t, prepared.options.Payload) != betaBinaryDigest(t, newRoot) {
		t.Fatal("patched executable differs from the packaged new executable")
	}
	if runtime.GOOS == "darwin" {
		staged := filepath.Join(directory, "staged.app")
		command = exec.Command("ditto", prepared.options.Payload, staged)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("stage patched bundle: %v\n%s", err, output)
		}
		command = exec.Command("codesign", "--verify", "--deep", "--strict", staged)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("patched bundle signature: %v\n%s", err, output)
		}
	}
	exerciseNativeBetaInstall(t, prepared.options.Payload, newRoot)

	other, err := New(directory, "0.1.0-beta.4", "stable", server.URL+"/latest.json", base64.StdEncoding.EncodeToString(publicKey), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	if wrong, err := other.Check(t.Context()); wrong != nil || !errors.Is(err, update.ErrManifest) {
		t.Fatalf("stable channel accepted beta feed: %v %v", wrong, err)
	}
	corrupt := betaExecutablePath(oldRoot)
	if err := os.WriteFile(corrupt, []byte("corrupt base"), 0755); err != nil {
		t.Fatal(err)
	}
	fallback, err := engine.Prepare(context.Background(), candidate, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fallback.Close()
	if !fallback.FellBack() || fallback.IsDelta() || fullRequests.Load() == 0 {
		t.Fatalf("corrupt base did not fall back to full: %+v, full=%d", fallback, fullRequests.Load())
	}
}

func TestNativeBetaInstallChild(t *testing.T) {
	payload := os.Getenv("VIVAPAD_BETA_INSTALL_PAYLOAD")
	if payload == "" {
		t.Skip("launched only from the native beta package test")
	}
	engine := &Engine{channel: "beta", install: update.Install}
	format := update.FormatZIP
	app := AppID
	if runtime.GOOS == "linux" {
		format = update.FormatTarGz
		app = "vivapad"
	} else if runtime.GOOS == "windows" {
		app = ""
	}
	prepared := &Prepared{engine: engine, options: update.InstallOptions{
		Version: "1.2.0-beta.1", App: app, Asset: update.Asset{Format: format},
		Payload: payload, Args: []string{"--help"},
	}}
	if err := engine.Install(prepared, func() { os.Exit(0) }); err != nil {
		t.Fatal(err)
	}
	t.Fatal("installer returned without closing the old process")
}

func exerciseNativeBetaInstall(t *testing.T, payload, newRoot string) {
	t.Helper()
	root := t.TempDir()
	executable := betaExecutablePath(root)
	if runtime.GOOS == "darwin" {
		executable = betaExecutablePath(filepath.Join(root, "VivaPad.app"))
	}
	if err := os.MkdirAll(filepath.Dir(executable), 0755); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyBetaFile(t, self, executable)
	if err := os.Chmod(executable, 0755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		bundle := filepath.Join(root, "VivaPad.app")
		copyBetaFile(t, filepath.Join(newRoot, "Contents", "Info.plist"), filepath.Join(bundle, "Contents", "Info.plist"))
		command := exec.Command("codesign", "--force", "--deep", "--sign", "-", bundle)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("sign temporary test bundle: %v\n%s", err, output)
		}
	}
	context, cancel := context.WithTimeout(t.Context(), 35*time.Second)
	defer cancel()
	command := exec.CommandContext(context, executable, "-test.run=^TestNativeBetaInstallChild$", "-test.v")
	command.Env = append(os.Environ(), "VIVAPAD_BETA_INSTALL_PAYLOAD="+payload)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("start native beta installer: %v\n%s", err, output)
	}
	want := betaBinaryDigest(t, newRoot)
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(executable)
		if err == nil && sha256.Sum256(data) == want {
			time.Sleep(2 * time.Second)
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("native update helper did not replace the temporary application")
}

func absoluteBetaArchive(t *testing.T, path string) string {
	t.Helper()
	absolute, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	return absolute
}

func copyBetaFile(t *testing.T, source, destination string) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := os.Create(destination)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(output, input); err != nil {
		output.Close()
		t.Fatal(err)
	}
	if err := output.Close(); err != nil {
		t.Fatal(err)
	}
}

func extractBetaPayload(t *testing.T, archive, destination string) string {
	t.Helper()
	if err := os.MkdirAll(destination, 0700); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		command := exec.Command("ditto", "-xk", archive, destination)
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("extract app: %v\n%s", err, output)
		}
		return filepath.Join(destination, "VivaPad.app")
	}
	if runtime.GOOS == "windows" {
		reader, err := zip.OpenReader(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		for _, entry := range reader.File {
			if entry.FileInfo().IsDir() {
				continue
			}
			path := filepath.Join(destination, filepath.FromSlash(entry.Name))
			if !strings.HasPrefix(path, destination+string(os.PathSeparator)) {
				t.Fatalf("unsafe ZIP entry: %q", entry.Name)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			input, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			output, err := os.Create(path)
			if err != nil {
				input.Close()
				t.Fatal(err)
			}
			_, copyErr := io.Copy(output, input)
			closeErr := output.Close()
			input.Close()
			if copyErr != nil || closeErr != nil {
				t.Fatalf("extract ZIP entry: %v %v", copyErr, closeErr)
			}
		}
		return destination
	}
	input, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	compressed, err := gzip.NewReader(input)
	if err != nil {
		t.Fatal(err)
	}
	defer compressed.Close()
	reader := tar.NewReader(compressed)
	for {
		entry, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(entry.Name) != "vivapad" || entry.Typeflag != tar.TypeReg {
			continue
		}
		path := filepath.Join(destination, "vivapad")
		output, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
		if err != nil {
			t.Fatal(err)
		}
		_, copyErr := io.Copy(output, reader)
		closeErr := output.Close()
		if copyErr != nil || closeErr != nil {
			t.Fatalf("extract tar executable: %v %v", copyErr, closeErr)
		}
		return destination
	}
	t.Fatal("Linux archive has no executable")
	return ""
}

func betaExecutablePath(root string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(root, "Contents", "MacOS", "vivapad")
	case "windows":
		return filepath.Join(root, "vivapad.exe")
	default:
		return filepath.Join(root, "vivapad")
	}
}

func betaBinaryDigest(t *testing.T, root string) [32]byte {
	t.Helper()
	data, err := os.ReadFile(betaExecutablePath(root))
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(data)
}
