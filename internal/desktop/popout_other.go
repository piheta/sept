//go:build !darwin && !windows

package desktop

// WebKitGTK opens no windows for the page.

func (d *Desktop) prepareWindows() {}

func (d *Desktop) keepOnTop(bool) {}

func (d *Desktop) movePopout(string) {}

func (d *Desktop) shapePopouts() {}
