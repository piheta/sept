//go:build !linux && !server

package desktop

import (
	"context"
	"log/slog"
	"runtime"
	"strconv"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/dock"
)

var icon = dock.New()

func startBadge(ctx context.Context, options application.ServiceOptions) {
	if err := icon.ServiceStartup(ctx, options); err != nil {
		slog.Info("no number on the icon", "error", err)
	}
}

func setBadge(count int) error {
	most := 99
	if runtime.GOOS == "windows" {
		most = 9 // a circle of 16 pixels
	}
	switch {
	case count == 0:
		return icon.RemoveBadge()
	case count > most:
		return icon.SetBadge(strconv.Itoa(most) + "+")
	}
	return icon.SetBadge(strconv.Itoa(count))
}
