package main

import (
	"os"
	"path/filepath"

	"vivapad/internal/singleinstance"
)

func singleInstanceEndpoint(sessionPath string) string {
	if sessionPath == "" {
		return ""
	}
	return singleinstance.EndpointPath(filepath.Dir(sessionPath))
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

func tryForwardSingleInstance(sessionPath string, args []string, piped string, pipedTruncated bool, hasStdin bool) bool {
	endpoint := singleInstanceEndpoint(sessionPath)
	if endpoint == "" {
		return false
	}
	cwd, _ := os.Getwd()
	forwarded, err := singleinstance.TrySend(endpoint, singleinstance.LaunchRequest{
		Args:           args,
		Cwd:            cwd,
		Stdin:          piped,
		StdinTruncated: pipedTruncated,
		HasStdin:       hasStdin,
	})
	return err == nil && forwarded
}

func (state *model) listenForLaunchRequests(sessionPath string) error {
	endpoint := singleInstanceEndpoint(sessionPath)
	if endpoint == "" {
		return nil
	}
	server, err := singleinstance.Listen(endpoint, state.postLaunchRequest)
	if err != nil {
		return err
	}
	state.launchServer = server
	return nil
}

func (state *model) postLaunchRequest(req singleinstance.LaunchRequest) bool {
	return state.postToWindow(func() { state.applyIncomingLaunchRequest(req) })
}

func (state *model) applyIncomingLaunchRequest(req singleinstance.LaunchRequest) {
	if state.closingAccepted {
		return
	}
	if state.handleIncomingStreamRequest(req) {
		return
	}
	plan := parseLaunchPlanInDir(req.Args, req.Cwd)
	if len(plan.targets) > 0 {
		state.cancelFileCommandComposition(state.space.Current())
		state.openDocumentPaths(plan.paths())
	}
	state.applyLaunchPlan(plan, req.Stdin, req.StdinTruncated)
	state.requestNativeChooserFocus()
	state.invalidator.Invalidate()
}
