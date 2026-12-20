package singleinstance

import (
	"errors"
)

// MaxPayloadBytes bounds single-instance IPC JSON requests (supports 16 MiB piped stdin + args).
const MaxPayloadBytes = 16<<20 + 64<<10

// ErrAlreadyRunning is returned by Listen when an active peer already owns the endpoint.
var ErrAlreadyRunning = errors.New("singleinstance: active instance already listening")

// LaunchRequest carries CLI invocation arguments and optional piped stdin to a running VivaPad window.
type LaunchRequest struct {
	Args           []string `json:"args,omitempty"`
	Cwd            string   `json:"cwd,omitempty"`
	Stdin          string   `json:"stdin,omitempty"`
	StdinTruncated bool     `json:"stdin_truncated,omitempty"`
	HasStdin       bool     `json:"has_stdin,omitempty"`
	StreamID       string   `json:"stream_id,omitempty"`
	StreamKind     string   `json:"stream_kind,omitempty"` // "start", "chunk", or "end"
	StreamTitle    string   `json:"stream_title,omitempty"`
	Wait           bool     `json:"wait,omitempty"`
}

// EndpointPath returns the OS-appropriate IPC endpoint inside configDir.
func EndpointPath(configDir string) string {
	if configDir == "" {
		return ""
	}
	return platformEndpointPath(configDir)
}
