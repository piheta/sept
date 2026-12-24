//go:build !darwin && !server

package desktop

func startsHidden() bool { return false } // the system passes update.Background

func whenOpened(func()) {}
func showIcon()         {}
