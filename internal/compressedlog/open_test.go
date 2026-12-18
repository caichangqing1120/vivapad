package compressedlog

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpenToTempGzipAndCleanup(t *testing.T) {
	dir := t.TempDir()
	gzPath := filepath.Join(dir, "payment-service.log.gz")

	f, err := os.Create(gzPath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(f)
	content := "2026-12-05 12:00:01 INFO startup ok\n2026-12-05 12:00:02 ERROR order failed\n"
	if _, err := gw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	if !IsCompressedLogPath(gzPath) {
		t.Fatal("expected .log.gz to be recognized")
	}
	if !IsCompressedLogPath(filepath.Join(dir, "bundle.tar.gz")) || !IsCompressedLogPath(filepath.Join(dir, "bundle.tgz")) {
		t.Fatal("expected .tar.gz and .tgz to be recognized")
	}

	ext, err := OpenToTemp(gzPath, MaxDecompressedBytes)
	if err != nil {
		t.Fatal(err)
	}
	if ext.DisplayName != "payment-service.log.gz" || ext.InnerName != "payment-service.log" {
		t.Fatalf("unexpected names: %+v", ext)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Fatalf("source dir polluted: %v, err=%v", entries, err)
	}
	got, err := os.ReadFile(ext.TempPath)
	if err != nil || string(got) != content {
		t.Fatalf("decompressed content = %q, err=%v", string(got), err)
	}
	tempDir := filepath.Dir(ext.TempPath)
	if err := ext.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(tempDir); !os.IsNotExist(err) {
		t.Fatalf("expected temp dir removed after Cleanup, stat err=%v", err)
	}
}

func TestOpenToTempZipAndTarGzMultiEntry(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "diag-bundle.zip")

	zf, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(zf)
	w1, _ := zw.Create("readme.txt")
	_, _ = w1.Write([]byte("bundle info\n"))
	w2, _ := zw.Create("logs/gateway.jsonl")
	_, _ = w2.Write([]byte(`{"level":"ERROR","msg":"upstream timeout"}` + "\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	_ = zf.Close()

	ext, err := OpenToTemp(zipPath, 1024)
	if err != nil {
		t.Fatal(err)
	}
	defer ext.Cleanup()
	if ext.InnerName != "gateway.jsonl" || !strings.Contains(ext.DisplayName, "gateway.jsonl") || len(ext.Entries) != 2 {
		t.Fatalf("expected gateway.jsonl selected with 2 entries, got %+v", ext)
	}

	extReadme, err := OpenEntryToTemp(zipPath, "readme.txt", 1024)
	if err != nil {
		t.Fatal(err)
	}
	defer extReadme.Cleanup()
	if extReadme.InnerName != "readme.txt" {
		t.Fatalf("expected readme.txt, got %+v", extReadme)
	}

	if _, err := OpenToTemp(zipPath, 10); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("expected ErrArchiveTooLarge, got %v", err)
	}

	// Verify .tar.gz bundle extraction & entry selection.
	tgzPath := filepath.Join(dir, "k8s-logs.tar.gz")
	tf, err := os.Create(tgzPath)
	if err != nil {
		t.Fatal(err)
	}
	gw := gzip.NewWriter(tf)
	tw := tar.NewWriter(gw)
	writeTarEntry := func(name, body string) {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	writeTarEntry("meta/config.yaml", "replicas: 3\n")
	writeTarEntry("pods/api-server.log", "2026-12-05 23:00:00 ERROR panic recovered\n")
	_ = tw.Close()
	_ = gw.Close()
	_ = tf.Close()

	tgzExt, err := OpenToTemp(tgzPath, 4096)
	if err != nil {
		t.Fatal(err)
	}
	defer tgzExt.Cleanup()
	if tgzExt.InnerName != "api-server.log" || len(tgzExt.Entries) != 2 {
		t.Fatalf("unexpected tar.gz result: %+v", tgzExt)
	}

	tgzBatch, tgzBatchCleanup, err := ExtractEntriesToTemp(tgzPath, []string{"pods/api-server.log", "meta/config.yaml"}, MaxDecompressedBytes)
	if err != nil {
		t.Fatalf("ExtractEntriesToTemp tar.gz: %v", err)
	}
	if len(tgzBatch) != 2 || tgzBatch[0].InnerName != "api-server.log" || tgzBatch[1].InnerName != "config.yaml" {
		t.Fatalf("unexpected tar.gz batch extraction: %+v", tgzBatch)
	}
	_ = tgzBatchCleanup()

	filtered := FilterEntries(tgzExt.EntryInfos, "api-server")
	if len(filtered) != 1 || filtered[0].Name != "api-server.log" {
		t.Fatalf("FilterEntries = %+v", filtered)
	}
	if got := FormatEntrySize(2048); got != "2.0K" {
		t.Fatalf("FormatEntrySize(2048) = %q, want 2.0K", got)
	}

	// Aggregate extraction budget must reject batches whose combined bytes exceed the limit,
	// even when each individual entry fits under the limit.
	if _, _, err := ExtractEntriesToTemp(tgzPath, []string{"pods/api-server.log", "meta/config.yaml"}, 45); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("expected ErrArchiveTooLarge for aggregate tar.gz batch budget, got %v", err)
	}
	if _, _, err := ExtractEntriesToTemp(zipPath, []string{"logs/gateway.jsonl", "readme.txt"}, 45); !errors.Is(err, ErrArchiveTooLarge) {
		t.Fatalf("expected ErrArchiveTooLarge for aggregate zip batch budget, got %v", err)
	}
}
