//go:build !darwin && !server

package desktop

import (
	"os"
	"slices"
)

func startsHidden() bool { return slices.Contains(os.Args[1:], background) }

func whenOpened(func()) {}
