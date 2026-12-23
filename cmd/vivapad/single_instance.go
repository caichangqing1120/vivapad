package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"vivapad/internal/document"
	"vivapad/internal/singleinstance"
)

type launchWaiter struct {
	docs []*document.Document
	diff bool
	done chan struct{}
	once sync.Once
}

func (w *launchWaiter) fire() {
	w.once.Do(func() { close(w.done) })
}

func (w *launchWaiter) matchesDoc(doc *document.Document) bool {
	for _, candidate := range w.docs {
		if candidate == doc {
			return true
		}
	}
	return false
}

// removeDoc drops doc from the waiter targets and reports whether every target
// has now closed.
func (w *launchWaiter) removeDoc(doc *document.Document) bool {
	matched := false
	kept := w.docs[:0]
	for _, candidate := range w.docs {
		if candidate == doc {
			matched = true
			continue
		}
		kept = append(kept, candidate)
	}
	w.docs = kept
	return matched && len(w.docs) == 0
}

func sameLaunchPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

func singleInstanceEndpoint(runtimeDir string) string {
	if runtimeDir == "" {
		return ""
	}
	return singleinstance.EndpointPath(runtimeDir)
}

func parseLaunchPlanInDir(args []string, cwd string) launchPlan {
	exists := func(p string) bool {
		if p == "" {
			return false
		}
		if cwd != "" && !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		return fileExistsOnDisk(p)
	}
	plan := parseLaunchPlan(args, exists)
	if cwd != "" {
		for i := range plan.targets {
			if plan.targets[i].path != "" && !filepath.IsAbs(plan.targets[i].path) {
				plan.targets[i].path = filepath.Join(cwd, plan.targets[i].path)
			}
		}
	}
	return plan
}

func tryForwardSingleInstance(runtimeDir string, args []string, piped string, pipedTruncated bool, hasStdin bool) bool {
	return tryForwardSingleInstanceWait(runtimeDir, args, piped, pipedTruncated, hasStdin, false)
}

func tryForwardSingleInstanceWait(runtimeDir string, args []string, piped string, pipedTruncated bool, hasStdin bool, wait bool) bool {
	endpoint := singleInstanceEndpoint(runtimeDir)
	if endpoint == "" {
		return false
	}
	cwd, _ := os.Getwd()
	req := singleinstance.LaunchRequest{
		Args:           args,
		Cwd:            cwd,
		Stdin:          piped,
		StdinTruncated: pipedTruncated,
		HasStdin:       hasStdin,
	}
	var forwarded bool
	var err error
	if wait {
		forwarded, err = singleinstance.TrySendWait(endpoint, req)
	} else {
		forwarded, err = singleinstance.TrySend(endpoint, req)
	}
	return err == nil && forwarded
}

func (state *model) listenForLaunchRequests(runtimeDir string) error {
	endpoint := singleInstanceEndpoint(runtimeDir)
	if endpoint == "" {
		return nil
	}
	server, err := singleinstance.ListenWait(endpoint, state.postLaunchRequestWait)
	if err != nil {
		return err
	}
	state.launchServer = server
	return nil
}

func (state *model) postLaunchRequest(req singleinstance.LaunchRequest) bool {
	return state.postToWindow(func() { state.applyIncomingLaunchRequest(req) })
}

// Folder-only and no-operand invocations may wait for the window itself.
func (plan launchPlan) hasFileOperand() bool {
	for _, target := range plan.targets {
		if info, err := os.Stat(target.path); err != nil || !info.IsDir() {
			return true
		}
	}
	return false
}

func (state *model) postLaunchRequestWait(req singleinstance.LaunchRequest) (bool, <-chan struct{}) {
	if !req.Wait {
		return state.postLaunchRequest(req), nil
	}
	done := make(chan struct{})
	accepted := state.postToWindow(func() {
		if state.closingAccepted {
			close(done)
			return
		}
		targets := state.applyIncomingLaunchRequestTargets(req)
		plan := parseLaunchPlanInDir(req.Args, req.Cwd)
		if len(targets) == 0 && (plan.hasFileOperand() || req.HasStdin) {
			close(done)
			return
		}
		state.registerLaunchWaiter(done, targets, plan.diff)
	})
	if !accepted {
		return false, nil
	}
	return true, done
}

func (state *model) registerLaunchWaiter(done chan struct{}, targets []*document.Document, diff bool) {
	if done == nil {
		return
	}
	state.launchWaiters = append(state.launchWaiters, &launchWaiter{docs: targets, diff: diff, done: done})
}

func (state *model) fireLaunchWaitersForDoc(doc *document.Document) {
	if len(state.launchWaiters) == 0 || doc == nil {
		return
	}
	remaining := state.launchWaiters[:0]
	fired := false
	for _, waiter := range state.launchWaiters {
		if !waiter.matchesDoc(doc) {
			remaining = append(remaining, waiter)
			continue
		}
		if waiter.diff || waiter.removeDoc(doc) {
			waiter.fire()
			fired = true
			continue
		}
		remaining = append(remaining, waiter)
	}
	state.launchWaiters = remaining
	if fired {
		state.maybeCloseWindowForWait()
	}
}

func (state *model) fireDiffLaunchWaiters() {
	if len(state.launchWaiters) == 0 {
		return
	}
	remaining := state.launchWaiters[:0]
	fired := false
	for _, waiter := range state.launchWaiters {
		if waiter.diff {
			waiter.fire()
			fired = true
			continue
		}
		remaining = append(remaining, waiter)
	}
	state.launchWaiters = remaining
	if fired {
		state.maybeCloseWindowForWait()
	}
}

func (state *model) fireAllLaunchWaiters() {
	for _, waiter := range state.launchWaiters {
		waiter.fire()
	}
	state.launchWaiters = nil
}

func (state *model) maybeCloseWindowForWait() {
	if !state.waitCloseWindowOnDone || len(state.launchWaiters) != 0 || state.closeWindow == nil {
		return
	}
	state.waitCloseWindowOnDone = false
	state.postToWindow(func() {
		if state.closeWindow != nil {
			state.closeWindow()
		}
	})
}

func (state *model) findLaunchDocumentByPath(path string) *document.Document {
	if path == "" {
		return nil
	}
	abs, _ := filepath.Abs(path)
	for _, doc := range state.space.Documents {
		if sameLaunchPath(doc.Path, path) || sameLaunchPath(doc.Path, abs) {
			return doc
		}
	}
	return nil
}

func (state *model) findLaunchDocument(path string, before []*document.Document) *document.Document {
	abs, _ := filepath.Abs(path)
	for _, doc := range state.space.Documents {
		if sameLaunchPath(doc.Path, path) || sameLaunchPath(doc.Path, abs) {
			return doc
		}
	}
	for _, doc := range state.space.Documents {
		if doc.Path == "" {
			continue
		}
		seen := false
		for _, prev := range before {
			if prev == doc {
				seen = true
				break
			}
		}
		if !seen {
			return doc
		}
	}
	return nil
}

func (state *model) registerColdStartWait(plan launchPlan, stdinDoc *document.Document) {
	var targets []*document.Document
	if plan.diff && len(plan.targets) >= 2 {
		if left, right := state.resolveDiffLaunchDocs(plan, nil); left != nil && right != nil {
			targets = []*document.Document{left, right}
		}
	} else {
		for _, target := range plan.targets {
			if target.path == "" {
				continue
			}
			if doc := state.findLaunchDocumentByPath(target.path); doc != nil {
				targets = append(targets, doc)
			}
		}
	}
	if stdinDoc != nil {
		targets = append(targets, stdinDoc)
	}
	if len(targets) == 0 {
		return
	}
	done := make(chan struct{})
	state.registerLaunchWaiter(done, targets, plan.diff)
	state.waitCloseWindowOnDone = true
}

func (state *model) applyIncomingLaunchRequest(req singleinstance.LaunchRequest) {
	state.applyIncomingLaunchRequestTargets(req)
}

func (state *model) applyIncomingLaunchRequestTargets(req singleinstance.LaunchRequest) []*document.Document {
	if state.closingAccepted {
		return nil
	}
	state.showNotesWindow()
	if state.handleIncomingStreamRequest(req) {
		return nil
	}
	plan := parseLaunchPlanInDir(req.Args, req.Cwd)
	var targets []*document.Document
	if len(plan.targets) > 0 {
		state.cancelFileCommandComposition(state.space.Current())
		for _, target := range plan.targets {
			if target.path == "" {
				continue
			}
			if info, err := os.Stat(target.path); err == nil && info.IsDir() {
				if err := state.addFolderRoot(target.path); err != nil {
					state.notice = "Folder unavailable: " + err.Error()
				}
				continue
			}
			if _, err := os.Stat(target.path); errors.Is(err, os.ErrNotExist) {
				if doc := state.openBoundNewDocument(target.path); doc != nil {
					targets = append(targets, doc)
				} else {
					state.notice = "Cannot open " + target.path
				}
				continue
			}
			before := append([]*document.Document(nil), state.space.Documents...)
			state.openDocumentPaths([]string{target.path})
			if doc := state.findLaunchDocument(target.path, before); doc != nil {
				targets = append(targets, doc)
			}
		}
	}
	stdinDoc := state.applyLaunchPlanWithTargets(plan, req.Stdin, req.StdinTruncated, targets)
	if stdinDoc != nil {
		targets = append(targets, stdinDoc)
	}
	state.requestNativeChooserFocus()
	state.invalidator.Invalidate()
	return targets
}
