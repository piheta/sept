//go:build server

package desktop

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Builds without a window, for tests, have no icon either.

func startBadge(context.Context, application.ServiceOptions) {}
func setBadge(int) error                                     { return nil }
func hasTray() bool                                          { return false }
func startsHidden() bool                                     { return false }
func whenOpened(func())                                      {}
func showIcon()                                              {}
