//go:build !windows

package desktop

import "github.com/wailsapp/wails/v3/pkg/application"

// SquareCorners tells whether the system leaves the corners of windows square.
func SquareCorners() bool { return false }

func roundCorners(*application.WebviewWindow, application.RGBA) bool { return false }
