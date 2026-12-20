//go:build !windows

package main

import "os"

func writeLaunchOutput(text string) error {
	_, err := os.Stdout.WriteString(text)
	return err
}

func writeLaunchUsage() error {
	return writeLaunchOutput(launchUsage)
}
