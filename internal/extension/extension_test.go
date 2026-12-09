package extension

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	if os.Getenv("VIVAPAD_EXT_TEST_HELPER") == "1" {
		runHelperProcess()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runHelperProcess() {
	mode := os.Getenv("EXT_MODE")
	if mode == "child_sleep" {
		if os.Getenv("EXT_IS_GRANDCHILD") == "1" {
			marker := os.Getenv("EXT_READY_FILE")
			_ = os.WriteFile(marker, []byte(fmt.Sprintf("%d\n", os.Getpid())), 0600)
			time.Sleep(30 * time.Second)
			return
		}
		exe, _ := os.Executable()
		child := exec.Command(exe)
		child.Env = append(os.Environ(), "EXT_IS_GRANDCHILD=1")
		_ = child.Start()
		time.Sleep(30 * time.Second)
		return
	}

	line, err := bufio.NewReader(os.Stdin).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		os.Exit(2)
	}
	var req InvokeRequest
	if err := json.Unmarshal(line, &req); err != nil {
		os.Exit(3)
	}

	switch mode {
	case "echo_edit":
		out := InvokeResult{
			V:       ProtocolVersion,
			Type:    "result",
			ID:      req.ID,
			Status:  "ok",
			Edits:   []TextEdit{{Start: 0, End: len(req.Input.Text), Text: strings.ToUpper(req.Input.Text) + "\nnext"}},
			Message: "Uppercased\nline",
		}
		b, _ := json.Marshal(out)
		_, _ = os.Stdout.Write(append(b, '\n'))
	case "replace_all":
		repl := "line1\nline2"
		out := InvokeResult{V: 1, Type: "result", ID: req.ID, Status: "ok", ReplaceAll: &repl}
		b, _ := json.Marshal(out)
		_, _ = os.Stdout.Write(append(b, '\n'))
	case "noop":
		out := InvokeResult{V: 1, Type: "result", ID: req.ID, Status: "noop"}
		b, _ := json.Marshal(out)
		_, _ = os.Stdout.Write(append(b, '\n'))
	case "invalid_utf8":
		_, _ = os.Stdout.WriteString(`{"v":1,"type":"result","id":"` + req.ID + `","status":"ok","replace_all":"ok` + "\xff" + `"}` + "\n")
	case "oversize_stdout":
		_, _ = io.WriteString(os.Stdout, strings.Repeat("x", 4096)+"\n")
	case "result_sleep", "result_sleep_closed_pipes", "result_stdout_tail":
		_, _ = fmt.Fprintf(os.Stdout, "{\"v\":1,\"type\":\"result\",\"id\":%q,\"status\":\"noop\"}\n", req.ID)
		_, _ = io.WriteString(os.Stderr, "last diagnostic\n")
		if mode == "result_stdout_tail" {
			// Ensure a runner that stops reading stdout cannot hang this test.
			time.AfterFunc(3*time.Second, func() { os.Exit(4) })
			_, _ = io.WriteString(os.Stdout, os.Getenv("EXT_TAIL"))
			if os.Getenv("EXT_LARGE_TAIL") == "1" {
				_, _ = io.WriteString(os.Stdout, strings.Repeat("x", 256<<10))
			}
			return
		}
		if mode == "result_sleep_closed_pipes" {
			_ = os.Stdout.Close()
			_ = os.Stderr.Close()
		}
		if marker := os.Getenv("EXT_READY_FILE"); marker != "" {
			_ = os.WriteFile(marker, nil, 0600)
		}
		time.Sleep(3 * time.Second)
	}
}

func stageTestExtension(t *testing.T, id, mode string, extraEnv map[string]string) (string, LoadedExtension) {
	t.Helper()
	root := t.TempDir()
	extDir := filepath.Join(root, id)
	binDir := filepath.Join(extDir, "bin")
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	selfExe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	exeName := "helper"
	if runtime.GOOS == "windows" {
		exeName = "helper.exe"
	}
	data, err := os.ReadFile(selfExe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(binDir, exeName), data, 0755); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"VIVAPAD_EXT_TEST_HELPER": "1",
		"EXT_MODE":                mode,
	}
	for k, v := range extraEnv {
		env[k] = v
	}
	manifest := Manifest{
		Schema:  1,
		ID:      id,
		Name:    "Test Ext",
		Version: "1.0.0",
		Runtime: RuntimeConfig{
			Command: []string{"./bin/" + exeName},
			Env:     env,
		},
		Commands: []CommandSpec{{
			ID:          "run",
			Title:       LocalizedTitle{EN: "Run Test", ZH: "运行测试"},
			Permissions: []string{"read_selection", "write_selection"},
			TimeoutMS:   2000,
		}},
	}
	raw, _ := json.Marshal(manifest)
	if err := os.WriteFile(filepath.Join(extDir, "manifest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	exts, errs := Discover(root)
	if len(errs) != 0 || len(exts) != 1 {
		t.Fatalf("Discover = exts=%d errs=%+v", len(exts), errs)
	}
	return root, exts[0]
}

func TestManifestRejectsTraversalAndSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	extDir := filepath.Join(root, "com.bad.traversal")
	if err := os.MkdirAll(extDir, 0755); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(root, "outside")
	if err := os.WriteFile(outside, []byte("x"), 0755); err != nil {
		t.Fatal(err)
	}
	raw := []byte(`{"schema":1,"id":"com.bad.traversal","name":"Bad","version":"1","runtime":{"command":["../outside"]},"commands":[{"id":"c","title":"C"}]}`)
	if err := os.WriteFile(filepath.Join(extDir, "manifest.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(extDir); err == nil {
		t.Fatal("expected .. path traversal to be rejected")
	}

	// Symlink escape
	linkDir := filepath.Join(root, "com.bad.symlink")
	if err := os.MkdirAll(filepath.Join(linkDir, "bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(linkDir, "bin", "run")); err != nil {
		t.Skip(err)
	}
	rawLink := []byte(`{"schema":1,"id":"com.bad.symlink","name":"BadLink","version":"1","runtime":{"command":["./bin/run"]},"commands":[{"id":"c","title":"C"}]}`)
	if err := os.WriteFile(filepath.Join(linkDir, "manifest.json"), rawLink, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDir(linkDir); err == nil {
		t.Fatal("expected symlink escape outside extension dir to be rejected")
	}
}

func TestApplyEditsValidationAndCRLFNormalization(t *testing.T) {
	// Valid CRLF normalization + replace_all
	repl := "a\nb"
	got, changed, err := ApplyEdits("x", InvokeResult{V: 1, Type: "result", Status: "ok", ReplaceAll: &repl}, "\r\n")
	if err != nil || !changed || got != "a\r\nb" {
		t.Fatalf("CRLF replace_all = %q changed=%v err=%v", got, changed, err)
	}

	// Reject overlapping edits
	if _, _, err := ApplyEdits("abcdef", InvokeResult{
		V: 1, Type: "result", Status: "ok",
		Edits: []TextEdit{{Start: 0, End: 4, Text: "x"}, {Start: 3, End: 5, Text: "y"}},
	}, "\n"); err == nil {
		t.Fatal("expected overlapping edits error")
	}

	// Reject mid-UTF8-rune offset
	utf := "汉a" // '汉' is 3 bytes
	if _, _, err := ApplyEdits(utf, InvokeResult{
		V: 1, Type: "result", Status: "ok",
		Edits: []TextEdit{{Start: 1, End: 2, Text: "x"}},
	}, "\n"); err == nil {
		t.Fatal("expected mid-UTF8 boundary error")
	}

	// Reject NUL byte
	nul := "ab\x00cd"
	if _, _, err := ApplyEdits("x", InvokeResult{V: 1, Type: "result", Status: "ok", ReplaceAll: &nul}, "\n"); err == nil {
		t.Fatal("expected NUL byte rejection")
	}
}

func TestGrantsInvalidateOnManifestOrBinaryChange(t *testing.T) {
	_, ext := stageTestExtension(t, "com.test.grants", "noop", nil)
	store, err := LoadGrants(filepath.Join(t.TempDir(), "grants.json"))
	if err != nil {
		t.Fatal(err)
	}
	if store.Check(ext, "run") {
		t.Fatal("should not be granted initially")
	}
	if err := store.GrantAlways(ext, ext.Manifest.Commands[0]); err != nil {
		t.Fatal(err)
	}
	if !store.Check(ext, "run") {
		t.Fatal("grant should be active")
	}
	modified := ext
	modified.ManifestHash = "changed"
	if store.Check(modified, "run") {
		t.Fatal("grant should invalidate on manifest hash change")
	}
	modified = ext
	modified.BinaryHash = "changed"
	if store.Check(modified, "run") {
		t.Fatal("grant should invalidate on binary hash change")
	}
}

func TestRunnerInvokeOutputLimitAndProcessTreeKill(t *testing.T) {
	runner := NewRunner()
	defer runner.Close()

	_, echoExt := stageTestExtension(t, "com.test.echo", "echo_edit", nil)
	res, _, err := runner.Invoke(context.Background(), echoExt, echoExt.Manifest.Commands[0], InvokeRequest{
		V: 1, Type: "invoke", ID: "c1", Command: "run",
		Input: InvokeInput{Kind: "selection", Text: "hello"},
	})
	if err != nil {
		t.Fatalf("echo Invoke failed: %v", err)
	}
	out, changed, err := ApplyEdits("hello", res, "\r\n")
	if err != nil || !changed || out != "HELLO\r\nnext" {
		t.Fatalf("ApplyEdits = %q changed=%v err=%v", out, changed, err)
	}
	if SanitizeMessage(res.Message) != "Uppercasedline" {
		t.Fatalf("SanitizeMessage = %q", SanitizeMessage(res.Message))
	}

	// Bounded stdout termination
	origMax := maxOutputBytes
	maxOutputBytes = 1024
	t.Cleanup(func() { maxOutputBytes = origMax })
	_, bigExt := stageTestExtension(t, "com.test.big", "oversize_stdout", nil)
	if _, _, err := runner.Invoke(context.Background(), bigExt, bigExt.Manifest.Commands[0], InvokeRequest{
		V: 1, Type: "invoke", ID: "c2", Command: "run",
	}); !errors.Is(err, ErrOutputTooBig) {
		t.Fatalf("expected ErrOutputTooBig, got %v", err)
	}

	// Deterministic grandchild process-tree kill using readiness marker file
	readyFile := filepath.Join(t.TempDir(), "ready.pid")
	_, sleepExt := stageTestExtension(t, "com.test.sleep", "child_sleep", map[string]string{
		"EXT_READY_FILE": readyFile,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, _, err := runner.Invoke(ctx, sleepExt, sleepExt.Manifest.Commands[0], InvokeRequest{
			V: 1, Type: "invoke", ID: "c3", Command: "run",
		})
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, statErr := os.Stat(readyFile); statErr == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, statErr := os.Stat(readyFile); statErr != nil {
		cancel()
		t.Fatalf("grandchild did not write readiness marker: %v", statErr)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Invoke did not return promptly after cancel / process tree kill")
	}
}

func TestRunnerTimeoutAfterResult(t *testing.T) {
	for _, mode := range []string{"result_sleep", "result_sleep_closed_pipes"} {
		t.Run(mode, func(t *testing.T) {
			_, ext := stageTestExtension(t, "com.test.late", mode, nil)
			cmd := ext.Manifest.Commands[0]
			cmd.TimeoutMS = 1000
			_, stderr, err := NewRunner().Invoke(context.Background(), ext, cmd, InvokeRequest{ID: "late"})
			if !errors.Is(err, ErrTimedOut) || !strings.Contains(stderr, "last diagnostic") {
				t.Fatalf("Invoke error = %v, stderr = %q, want timeout with diagnostic", err, stderr)
			}
		})
	}
}

func TestRunnerCloseAfterResult(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "result-written")
	_, ext := stageTestExtension(t, "com.test.close", "result_sleep_closed_pipes", map[string]string{
		"EXT_READY_FILE": marker,
	})
	runner := NewRunner()
	t.Cleanup(runner.Close)
	cmd := ext.Manifest.Commands[0]
	cmd.TimeoutMS = 6000
	done := make(chan error, 1)
	go func() {
		_, _, err := runner.Invoke(context.Background(), ext, cmd, InvokeRequest{ID: "close"})
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(marker); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("helper did not write its result: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	runner.Close()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Invoke error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Invoke did not stop after Runner.Close")
	}
}

func TestRunnerDrainsStdoutAfterResult(t *testing.T) {
	_, ext := stageTestExtension(t, "com.test.drain", "result_stdout_tail", map[string]string{
		"EXT_LARGE_TAIL": "1",
	})
	cmd := ext.Manifest.Commands[0]
	cmd.TimeoutMS = 4000
	result, stderr, err := NewRunner().Invoke(context.Background(), ext, cmd, InvokeRequest{ID: "drain"})
	if err != nil || result.ID != "drain" || !strings.Contains(stderr, "last diagnostic") {
		t.Fatalf("Invoke result = %+v, stderr = %q, err = %v", result, stderr, err)
	}
}

func TestRunnerStdoutLimitIncludesBytesAfterResult(t *testing.T) {
	original := maxOutputBytes
	maxOutputBytes = 512
	t.Cleanup(func() { maxOutputBytes = original })
	_, ext := stageTestExtension(t, "com.test.total", "result_stdout_tail", map[string]string{
		"EXT_TAIL": strings.Repeat("x", 1024),
	})
	_, _, err := NewRunner().Invoke(context.Background(), ext, ext.Manifest.Commands[0], InvokeRequest{ID: "total"})
	if !errors.Is(err, ErrOutputTooBig) {
		t.Fatalf("Invoke error = %v, want ErrOutputTooBig", err)
	}
}
