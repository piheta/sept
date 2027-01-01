package desktop

import (
	"fmt"
	"reflect"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

// What we need of WebView2, the web view of Windows. Wails has all of it, but keeps it to itself.

// com is an object of WebView2. Its methods are in a table, each at a place that never changes. The
// first three are those of any object. All of it only works on the main thread.
type com struct{ methods *[64]uintptr }

const (
	queryInterface = 0
	addRef         = 1
	release        = 2

	environmentNewController = 3

	controllerPutVisible = 4
	controllerPutBounds  = 6
	controllerMoveFocus  = 12
	controllerMoved      = 23
	controllerClose      = 24
	controllerView       = 25
	controllerPutColour  = 27 // from the second version on

	viewSettings         = 3
	viewOnFailure        = 25
	viewRun              = 29
	viewOnNewWindow      = 44
	viewOnTitle          = 46
	viewTitle            = 48
	viewOnFullScreen     = 52
	viewFullScreen       = 54
	viewOnCloseRequested = 59

	failureKind = 3

	newWindowAddress    = 3
	newWindowPutView    = 4
	newWindowPutHandled = 6
	newWindowDeferral   = 9
	newWindowFeatures   = 10

	deferralComplete = 3
	featuresHeight   = 7
	featuresWidth    = 8

	settingsPutStatusBar = 10
	settingsPutDevTools  = 12
	settingsPutMenus     = 14
	settingsPutZoom      = 18
	settingsPutKeys      = 24 // from the third version on
)

var (
	controller2 = windows.GUID{Data1: 0xc979903e, Data2: 0xd4ca, Data3: 0x4228, Data4: [8]byte{0x92, 0xeb, 0x47, 0xee, 0x3f, 0xa9, 0x6e, 0xab}}
	settings3   = windows.GUID{Data1: 0xfdb5ab74, Data2: 0xaf33, Data3: 0x4854, Data4: [8]byte{0x84, 0xf0, 0x0a, 0x63, 0x1d, 0xeb, 0x5e, 0xba}}
)

//go:uintptrescapes
func (c *com) call(method int, args ...uintptr) error {
	code, _, _ := syscall.SyscallN(c.methods[method], append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)...)
	return failed(code)
}

func failed(code uintptr) error {
	if int32(code) < 0 {
		return syscall.Errno(uint32(code))
	}
	return nil
}

// ask runs a method that answers with one value.
func ask[T any](c *com, method int) (answer T, err error) {
	err = c.call(method, uintptr(unsafe.Pointer(&answer)))
	return answer, err
}

// as returns the same object in a later version, which has more methods.
func (c *com) as(version windows.GUID) (*com, error) {
	var later *com
	err := c.call(queryInterface, uintptr(unsafe.Pointer(&version)), uintptr(unsafe.Pointer(&later)))
	return later, err
}

func (c *com) keep() { _ = c.call(addRef) }

func (c *com) letGo() {
	if c != nil {
		_ = c.call(release)
	}
}

// on runs something at each event of this kind, until the object is gone.
func (c *com) on(event int, run func(about *com)) error {
	h := handle(func(_ uintptr, about *com) { run(about) })
	defer h.letGo()
	var token int64 // to end that earlier
	return c.call(event, uintptr(unsafe.Pointer(h)), uintptr(unsafe.Pointer(&token)))
}

// handler is an object of ours, for WebView2 to call.
type handler struct {
	methods *[4]uintptr
	run     func(first uintptr, second *com)
	uses    int
}

// handlers keeps those that WebView2 has, or Go would clean them up.
var handlers = map[*handler]bool{}

// Go never frees such callbacks. So there is one of each for all handlers.
var handlerMethods = [4]uintptr{
	queryInterface: windows.NewCallback(func(_ *handler, _ *windows.GUID, other *uintptr) uintptr {
		*other = 0
		return uintptr(windows.E_NOINTERFACE)
	}),
	addRef: windows.NewCallback(func(h *handler) uintptr {
		h.uses++
		return uintptr(h.uses)
	}),
	release: windows.NewCallback((*handler).letGo),
	3: windows.NewCallback(func(h *handler, first uintptr, second *com) uintptr {
		h.run(first, second)
		return 0
	}),
}

// handle makes a handler. Whoever passes it on lets go of it afterwards.
func handle(run func(first uintptr, second *com)) *handler {
	h := &handler{methods: &handlerMethods, run: run, uses: 1}
	handlers[h] = true
	return h
}

func (h *handler) letGo() uintptr {
	h.uses--
	if h.uses == 0 {
		delete(handlers, h)
	}
	return uintptr(h.uses)
}

// pageIn finds what shows the page in a window of Wails, which has no other way to it. So this can
// fail with a newer Wails, and TestWailsHasItsWebView says so.
func pageIn(window *application.WebviewWindow) (environment, controller *com, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("this Wails keeps its web view elsewhere: %v", r)
		}
	}()
	view := reflect.ValueOf(window).Elem().FieldByName("impl").Elem().Elem().FieldByName("chromium").Elem()
	find := func(name, kind string) *com {
		field := view.FieldByName(name)
		if is := field.Type().String(); is != kind {
			panic(name + " is a " + is)
		}
		return (*com)(field.UnsafePointer())
	}
	environment = find("environment", "*edge.ICoreWebView2Environment")
	controller = find("controller", "*edge.ICoreWebView2Controller")
	if environment == nil || controller == nil {
		err = fmt.Errorf("the web view isn't there yet")
	}
	return environment, controller, err
}

// whenPageFails runs something each time the page of a window crashes, or hangs and is loaded again.
func whenPageFails(window *application.WebviewWindow, run func()) error {
	_, controller, err := pageIn(window)
	if err != nil {
		return err
	}
	view, err := ask[*com](controller, controllerView)
	if err != nil {
		return err
	}
	defer view.letGo()
	return view.on(viewOnFailure, func(about *com) {
		if kind, err := ask[uint32](about, failureKind); err == nil && kind < 3 { // and not only a part of it
			go run() // not in here, where WebView2 waits for us
		}
	})
}
