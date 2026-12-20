package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vivapad/internal/buildinfo"
	"vivapad/internal/document"
	"vivapad/internal/singleinstance"
)

func TestCLIFlagsVersionNewWindowAndLiteralTerminator(t *testing.T) {
	plan := parseLaunchPlan([]string{"--version"}, func(string) bool { return false })
	if !plan.version {
		t.Fatal("--version was not parsed")
	}
	plan = parseLaunchPlan([]string{"-V"}, func(string) bool { return false })
	if !plan.version {
		t.Fatal("-V was not parsed")
	}
	if !strings.Contains(launchVersion(), strings.TrimPrefix(buildinfo.Version, "v")) {
		t.Fatalf("launchVersion = %q, want build version", launchVersion())
	}

	plan = parseLaunchPlan([]string{"notes.txt", "--new-window", "--json"}, func(p string) bool { return p == "notes.txt" })
	if !plan.newWindow || !plan.formatJSON || len(plan.targets) != 1 || plan.targets[0].path != "notes.txt" {
		t.Fatalf("--new-window in middle position = %+v", plan)
	}

	lit := parseLaunchPlan([]string{"--", "--new-window", "file with spaces.txt", "--json"}, func(string) bool { return false })
	if lit.newWindow || lit.formatJSON || len(lit.targets) != 3 || lit.targets[1].path != "file with spaces.txt" {
		t.Fatalf("literal terminator plan = %+v", lit)
	}

	dir := t.TempDir()
	spaced := filepath.Join(dir, "my notes.txt")
	if err := os.WriteFile(spaced, []byte("line1\nline2 abcdef\n"), 0600); err != nil {
		t.Fatal(err)
	}
	spacedPlan := parseLaunchPlan([]string{spaced + ":2:5"}, fileExistsOnDisk)
	if len(spacedPlan.targets) != 1 || spacedPlan.targets[0].path != spaced || spacedPlan.targets[0].line != 2 || spacedPlan.targets[0].col != 5 {
		t.Fatalf("spaced file:line:col plan = %+v", spacedPlan)
	}

	for _, want := range []string{"--version", "-w, --wait", "--new-window", "directory"} {
		if !strings.Contains(launchUsage, want) {
			t.Errorf("launchUsage missing %q", want)
		}
	}
}

func TestCLIOpenArgumentsDirectoryNewFileAndSpaces(t *testing.T) {
	state, _ := startDriver(t)
	dir := t.TempDir()
	folder := filepath.Join(dir, "workspace")
	if err := os.MkdirAll(folder, 0700); err != nil {
		t.Fatal(err)
	}
	state.openArguments([]string{folder}, nil)
	if len(state.folderRoots) != 1 || !state.folderVisible {
		t.Fatalf("directory argument did not open folder workspace: roots=%v visible=%v notice=%q", state.folderRoots, state.folderVisible, state.notice)
	}

	newPath := filepath.Join(dir, "fresh.md")
	state.openArguments([]string{newPath}, nil)
	doc := state.space.Current()
	if doc == nil || doc.Name != "fresh.md" || filepath.Clean(doc.Path) != filepath.Clean(newPath) || doc.Dirty() {
		t.Fatalf("non-existent target did not open bound untitled tab: doc=%+v notice=%q", doc, state.notice)
	}
	if _, err := os.Stat(newPath); !os.IsNotExist(err) {
		t.Fatalf("bound tab should not create the file on disk yet: %v", err)
	}

	spaced := filepath.Join(dir, "my notes.txt")
	if err := os.WriteFile(spaced, []byte("hello\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state.openArguments([]string{spaced}, nil)
	if cur := state.space.Current(); cur == nil || cur.Path == "" || filepath.Base(cur.Path) != "my notes.txt" {
		t.Fatalf("spaced existing path did not open: %+v", cur)
	}

	missingParent := filepath.Join(dir, "no-such-parent", "child.txt")
	state.notice = ""
	state.openArguments([]string{missingParent}, nil)
	if !strings.Contains(state.notice, "Cannot open") {
		t.Fatalf("missing parent notice = %q", state.notice)
	}
}

func TestCLIColumnPositioningAndLargeFileJump(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	if err := os.WriteFile(file, []byte("line1\nline2 abcdef\nline3\n"), 0600); err != nil {
		t.Fatal(err)
	}
	state, driver := startDriver(t)
	state.openDocumentPaths([]string{file})
	plan := parseLaunchPlan([]string{file + ":2:7"}, fileExistsOnDisk)
	state.applyLaunchPlan(plan, "", false)
	doc := state.space.Current()
	if line, col := doc.Position(); line != 2 || col != 7 {
		t.Fatalf("column jump position = (%d,%d), want (2,7)", line, col)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}

	// Large file line/column jump via the large view target fields.
	largePath := filepath.Join(dir, "big.log")
	content := strings.Repeat("0123456789\n", 100)
	if err := os.WriteFile(largePath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	large, err := document.OpenLarge(largePath)
	if err != nil {
		t.Fatal(err)
	}
	state.space.Documents = append(state.space.Documents, large)
	state.space.Select(len(state.space.Documents) - 1)
	state.showInActivePane(large)
	largePlan := parseLaunchPlan([]string{largePath + ":3:4"}, fileExistsOnDisk)
	state.applyLaunchPlan(largePlan, "", false)
	view := state.largeView(large, state.activePane)
	if view.targetLine != 3 || view.targetColumn != 4 {
		t.Fatalf("large file jump target = (%d,%d), want (3,4)", view.targetLine, view.targetColumn)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !large.LargeProgress().Done {
		_ = driver.Pump()
		time.Sleep(5 * time.Millisecond)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
}

func TestCLIStdinFileRedirectDetection(t *testing.T) {
	old := os.Stdin
	defer func() { os.Stdin = old }()

	tmp, err := os.CreateTemp(t.TempDir(), "stdin-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.WriteString(`{"a":1}`); err != nil {
		t.Fatal(err)
	}
	if _, err := tmp.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	os.Stdin = tmp
	if !stdinIsPiped() {
		t.Fatal("file redirection stdin should be detected as piped input")
	}
	_ = tmp.Close()

	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = reader
	if !stdinIsPiped() {
		t.Fatal("named pipe stdin should be detected as piped input")
	}
	_ = reader.Close()
	_ = writer.Close()

	devNull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin = devNull
	if stdinIsPiped() {
		t.Fatal("character device stdin must not be treated as piped input")
	}
	_ = devNull.Close()
}

func pumpUntil(t *testing.T, driver interface{ Pump() error }, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() && time.Now().Before(deadline) {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !cond() {
		t.Fatal("timed out waiting for condition")
	}
}

func TestSingleInstanceWaitExistingInstanceAndDiff(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "config", "session.json")
	if err := state.listenForLaunchRequests(sessionPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if state.launchServer != nil {
			_ = state.launchServer.Close()
			state.launchServer = nil
		}
	})
	endpoint := singleInstanceEndpoint(sessionPath)
	fileA := filepath.Join(dir, "a.txt")
	fileB := filepath.Join(dir, "b.txt")
	for _, p := range []string{fileA, fileB} {
		if err := os.WriteFile(p, []byte(filepath.Base(p)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	// Two wait clients block until the shared target tab closes.
	results := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		go func() {
			ok, err := singleinstance.TrySendWait(endpoint, singleinstance.LaunchRequest{Args: []string{fileA}, Cwd: dir})
			if err != nil {
				t.Errorf("TrySendWait: %v", err)
			}
			results <- ok
		}()
	}
	pumpUntil(t, driver, 3*time.Second, func() bool { return len(state.launchWaiters) == 2 })
	select {
	case ok := <-results:
		t.Fatalf("wait client returned before target closed: %t", ok)
	case <-time.After(80 * time.Millisecond):
	}
	doc := state.findLaunchDocument(fileA, nil)
	if doc == nil {
		t.Fatal("incoming wait launch did not open target")
	}
	state.closeTab(state.documentIndex(doc))
	for i := 0; i < 2; i++ {
		select {
		case ok := <-results:
			if !ok {
				t.Fatal("wait client was not accepted")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("wait client did not return after tab close")
		}
	}

	// --diff -w waits for one of the diff tabs to close.
	diffResult := make(chan bool, 1)
	go func() {
		ok, err := singleinstance.TrySendWait(endpoint, singleinstance.LaunchRequest{Args: []string{"--diff", "-w", fileA, fileB}, Cwd: dir})
		if err != nil {
			t.Errorf("diff TrySendWait: %v", err)
		}
		diffResult <- ok
	}()
	pumpUntil(t, driver, 3*time.Second, func() bool { return state.comparison != nil && len(state.launchWaiters) == 1 })
	docs := state.space.Documents
	if len(docs) < 2 {
		t.Fatalf("diff did not open two tabs: %d", len(docs))
	}
	state.closeTab(state.documentIndex(docs[len(docs)-1]))
	select {
	case ok := <-diffResult:
		if !ok {
			t.Fatal("diff wait client was not accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("diff wait client did not return")
	}
}

func TestSingleInstanceWaitColdStartWindowClose(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "cold.txt")
	if err := os.WriteFile(file, []byte("cold start\n"), 0600); err != nil {
		t.Fatal(err)
	}
	plan := parseLaunchPlan([]string{"-w", file}, fileExistsOnDisk)
	if !plan.wait {
		t.Fatalf("-w not parsed: %+v", plan)
	}
	state.openDocumentPaths([]string{file})
	state.applyLaunchPlan(plan, "", false)
	closed := 0
	state.closeWindow = func() { closed++ }
	state.registerColdStartWait(plan, nil)
	if len(state.launchWaiters) != 1 || !state.waitCloseWindowOnDone {
		t.Fatalf("cold start waiter not registered: waiters=%d closeOnDone=%v", len(state.launchWaiters), state.waitCloseWindowOnDone)
	}
	doc := state.findLaunchDocument(file, nil)
	if doc == nil {
		t.Fatal("cold start target not found")
	}
	state.closeTab(state.documentIndex(doc))
	pumpUntil(t, driver, 2*time.Second, func() bool { return closed == 1 })
	if len(state.launchWaiters) != 0 {
		t.Fatalf("cold start waiters not cleared: %d", len(state.launchWaiters))
	}
}

func swapStdinPipe(t *testing.T, content string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString(content); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = old
		_ = r.Close()
	})
}

func TestCLIWaitStdinExistingInstanceAndColdStart(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "config", "session.json")
	if err := state.listenForLaunchRequests(sessionPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if state.launchServer != nil {
			_ = state.launchServer.Close()
			state.launchServer = nil
		}
	})
	endpoint := singleInstanceEndpoint(sessionPath)

	for _, tc := range []struct {
		name string
		args []string
		body string
	}{
		{"dash", []string{"-w", "-"}, "stdin via dash wait\n"},
		{"implicit", []string{"-w"}, "stdin via implicit wait\n"},
	} {
		t.Run("existing-"+tc.name, func(t *testing.T) {
			swapStdinPipe(t, tc.body)
			plan := parseLaunchPlan(tc.args, fileExistsOnDisk)
			input, err := resolveLaunchStdin(plan, os.Stdin)
			if err != nil {
				t.Fatal(err)
			}
			if input.liveCold || input.piped != tc.body {
				t.Fatalf("wait stdin input = %+v, want buffered %q", input, tc.body)
			}
			result := make(chan bool, 1)
			go func() {
				ok, err := singleinstance.TrySendWait(endpoint, singleinstance.LaunchRequest{
					Args:     tc.args,
					Cwd:      dir,
					Stdin:    input.piped,
					HasStdin: plan.readStdin || input.piped != "",
				})
				if err != nil {
					t.Errorf("TrySendWait: %v", err)
				}
				result <- ok
			}()
			pumpUntil(t, driver, 3*time.Second, func() bool {
				return len(state.launchWaiters) == 1 && state.space.Current() != nil &&
					state.space.Current().Name == "stdin" && state.space.Current().Editor.String() == tc.body
			})
			doc := state.space.Current()
			select {
			case ok := <-result:
				t.Fatalf("wait client returned before stdin tab closed: %t", ok)
			case <-time.After(80 * time.Millisecond):
			}
			state.closeTab(state.documentIndex(doc))
			if state.pendingClose >= 0 {
				state.finishClose(true)
			}
			select {
			case ok := <-result:
				if !ok {
					t.Fatal("wait client was not accepted")
				}
			case <-time.After(2 * time.Second):
				t.Fatal("wait client did not return after stdin tab close")
			}
		})
	}

	for _, tc := range []struct {
		name string
		args []string
		body string
	}{
		{"dash", []string{"-w", "-"}, "cold dash stdin"},
		{"implicit", []string{"-w"}, "cold implicit stdin"},
	} {
		t.Run("cold-"+tc.name, func(t *testing.T) {
			swapStdinPipe(t, tc.body)
			plan := parseLaunchPlan(tc.args, fileExistsOnDisk)
			input, err := resolveLaunchStdin(plan, os.Stdin)
			if err != nil {
				t.Fatal(err)
			}
			if input.liveCold || input.piped != tc.body {
				t.Fatalf("cold wait stdin input = %+v, want buffered %q", input, tc.body)
			}
			cold, coldDriver := startDriver(t)
			closed := 0
			cold.closeWindow = func() { closed++ }
			stdinDoc := cold.applyLaunchPlan(plan, input.piped, input.pipedTruncated)
			if stdinDoc == nil || stdinDoc.Editor.String() != tc.body {
				t.Fatalf("cold stdin doc = %v content=%q", stdinDoc, tc.body)
			}
			cold.registerColdStartWait(plan, stdinDoc)
			if len(cold.launchWaiters) != 1 || !cold.waitCloseWindowOnDone {
				t.Fatalf("cold stdin waiter not registered: waiters=%d closeOnDone=%v", len(cold.launchWaiters), cold.waitCloseWindowOnDone)
			}
			cold.closeTab(cold.documentIndex(stdinDoc))
			if cold.pendingClose >= 0 {
				cold.finishClose(true)
			}
			pumpUntil(t, coldDriver, 2*time.Second, func() bool { return closed == 1 })
			if len(cold.launchWaiters) != 0 {
				t.Fatalf("cold stdin waiters not cleared: %d", len(cold.launchWaiters))
			}
		})
	}
}

func TestSingleInstanceWaitMultiFileCloseOrder(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "config", "session.json")
	if err := state.listenForLaunchRequests(sessionPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if state.launchServer != nil {
			_ = state.launchServer.Close()
			state.launchServer = nil
		}
	})
	endpoint := singleInstanceEndpoint(sessionPath)
	fileA := filepath.Join(dir, "a.txt")
	fileB := filepath.Join(dir, "b.txt")
	for _, p := range []string{fileA, fileB} {
		if err := os.WriteFile(p, []byte(filepath.Base(p)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	result := make(chan bool, 1)
	go func() {
		ok, err := singleinstance.TrySendWait(endpoint, singleinstance.LaunchRequest{Args: []string{"-w", fileA, fileB}, Cwd: dir})
		if err != nil {
			t.Errorf("TrySendWait: %v", err)
		}
		result <- ok
	}()
	pumpUntil(t, driver, 3*time.Second, func() bool { return len(state.launchWaiters) == 1 })
	docA := state.findLaunchDocumentByPath(fileA)
	docB := state.findLaunchDocumentByPath(fileB)
	if docA == nil || docB == nil || docA == docB {
		t.Fatalf("multi-file targets not resolved: A=%v B=%v", docA, docB)
	}
	if len(state.launchWaiters[0].docs) != 2 {
		t.Fatalf("waiter targets = %d, want 2", len(state.launchWaiters[0].docs))
	}
	state.closeTab(state.documentIndex(docA))
	if len(state.launchWaiters) != 1 || len(state.launchWaiters[0].docs) != 1 {
		t.Fatalf("after first close: waiters=%d targets=%v", len(state.launchWaiters), state.launchWaiters)
	}
	select {
	case ok := <-result:
		t.Fatalf("wait client returned after first target closed: %t", ok)
	case <-time.After(100 * time.Millisecond):
	}
	state.closeTab(state.documentIndex(docB))
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("wait client was not accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait client did not return after all targets closed")
	}

	// Cold start waits for every target before closing the window.
	cold, coldDriver := startDriver(t)
	fileC := filepath.Join(dir, "c.txt")
	fileD := filepath.Join(dir, "d.txt")
	for _, p := range []string{fileC, fileD} {
		if err := os.WriteFile(p, []byte(filepath.Base(p)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	cold.openDocumentPaths([]string{fileC, fileD})
	closed := 0
	cold.closeWindow = func() { closed++ }
	plan := parseLaunchPlan([]string{"-w", fileC, fileD}, fileExistsOnDisk)
	cold.registerColdStartWait(plan, nil)
	docC := cold.findLaunchDocumentByPath(fileC)
	docD := cold.findLaunchDocumentByPath(fileD)
	if docC == nil || docD == nil {
		t.Fatalf("cold multi-file targets not resolved: C=%v D=%v", docC, docD)
	}
	cold.closeTab(cold.documentIndex(docC))
	if closed != 0 || len(cold.launchWaiters) != 1 {
		t.Fatalf("cold wait ended after first close: closed=%d waiters=%d", closed, len(cold.launchWaiters))
	}
	cold.closeTab(cold.documentIndex(docD))
	pumpUntil(t, coldDriver, 2*time.Second, func() bool { return closed == 1 })
	if len(cold.launchWaiters) != 0 {
		t.Fatalf("cold waiters not cleared: %d", len(cold.launchWaiters))
	}
}

func TestSingleInstanceDiffWaitUsesRequestedDocuments(t *testing.T) {
	state, driver := startDriver(t)
	dir := t.TempDir()
	sessionPath := filepath.Join(dir, "config", "session.json")
	if err := state.listenForLaunchRequests(sessionPath); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if state.launchServer != nil {
			_ = state.launchServer.Close()
			state.launchServer = nil
		}
	})
	endpoint := singleInstanceEndpoint(sessionPath)
	fileA := filepath.Join(dir, "a.txt")
	fileB := filepath.Join(dir, "b.txt")
	fileC := filepath.Join(dir, "c.txt")
	for _, p := range []string{fileA, fileB, fileC} {
		if err := os.WriteFile(p, []byte(filepath.Base(p)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	state.openDocumentPaths([]string{fileA, fileB, fileC})
	docA := state.findLaunchDocumentByPath(fileA)
	docB := state.findLaunchDocumentByPath(fileB)
	docC := state.findLaunchDocumentByPath(fileC)
	if docA == nil || docB == nil || docC == nil {
		t.Fatalf("pre-opened docs missing: A=%v B=%v C=%v", docA, docB, docC)
	}
	result := make(chan bool, 1)
	go func() {
		ok, err := singleinstance.TrySendWait(endpoint, singleinstance.LaunchRequest{Args: []string{"--diff", "-w", fileA, fileB}, Cwd: dir})
		if err != nil {
			t.Errorf("diff TrySendWait: %v", err)
		}
		result <- ok
	}()
	pumpUntil(t, driver, 3*time.Second, func() bool { return state.comparison != nil && len(state.launchWaiters) == 1 })
	if state.comparison.docs[0] != docA || state.comparison.docs[1] != docB {
		t.Fatalf("diff compared wrong documents: got A=%v B=%v C=%v", state.comparison.docs[0] == docA, state.comparison.docs[1] == docB, state.comparison.docs[0] == docC || state.comparison.docs[1] == docC)
	}
	waiter := state.launchWaiters[0]
	if len(waiter.docs) != 2 || waiter.docs[0] != docA || waiter.docs[1] != docB {
		t.Fatalf("diff waiter targets = %v, want requested A/B", waiter.docs)
	}
	state.closeTab(state.documentIndex(docA))
	select {
	case ok := <-result:
		if !ok {
			t.Fatal("diff wait client was not accepted")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("diff wait client did not return")
	}
}
