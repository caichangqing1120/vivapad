//go:build !linux && !darwin && !windows

package updater

func detectPackageManager() ManagedInfo { return ManagedInfo{} }
