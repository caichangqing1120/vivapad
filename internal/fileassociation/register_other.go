//go:build !windows

package fileassociation

func Register() error   { return nil }
func Unregister() error { return nil }
