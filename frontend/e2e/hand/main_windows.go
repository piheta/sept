// Command hand does on Windows what a page can't, for windows.ts: it uses the real pointer and
// keyboard, and says which windows there are and what is on the screen.
package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"log"
	"os"
	"runtime"
	"strconv"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

// window is one that someone can see.
type window struct {
	Handle  w32.HWND `json:"handle"`
	Title   string   `json:"title"`
	Class   string   `json:"class"`
	Ours    bool     `json:"ours"` // and not of a program that the app started, such as WebView2
	Left    int32    `json:"left"`
	Top     int32    `json:"top"`
	Width   int32    `json:"width"`
	Height  int32    `json:"height"`
	Inside  [2]int32 `json:"inside"` // its size without a title bar and borders
	OnTop   bool     `json:"onTop"`
	InFront bool     `json:"inFront"`
}

func main() {
	log.SetFlags(0)
	runtime.LockOSThread()
	if err := w32.SetProcessDpiAwarenessContext(w32.DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2); err != nil {
		log.Fatal(err)
	}
	what, args := os.Args[1], os.Args[2:]
	number := func(i int) int {
		n, err := strconv.Atoi(args[i])
		if err != nil {
			log.Fatal(err)
		}
		return n
	}
	var answer any
	switch what {
	case "windows": // of a program and those it started
		answer = windowsOf(uint32(number(0)))
	case "click": // x, y and how often
		move(number(0), number(1))
		for range number(2) {
			press(true)
			press(false)
			time.Sleep(50 * time.Millisecond)
		}
	case "drag": // from x, y to x, y
		drag(number(0), number(1), number(2), number(3))
	case "keys": // by their codes, all at once
		for i := range args {
			w32.KeybdEvent(byte(number(i)), 0, 0, 0)
		}
		for i := range args {
			w32.KeybdEvent(byte(number(i)), 0, w32.KEYEVENTF_KEYUP, 0)
		}
	case "place": // a window at x, y with a width and a height, as other programs can
		w32.MoveWindow(w32.HWND(number(0)), number(1), number(2), number(3), number(4), true)
	case "front": // a window, which Windows only lets someone do who uses the keyboard
		w32.KeybdEvent(w32.VK_MENU, 0, 0, 0)
		w32.SetForegroundWindow(w32.HWND(number(0)))
		w32.KeybdEvent(w32.VK_MENU, 0, w32.KEYEVENTF_KEYUP, 0)
	case "close": // as Alt+F4 does
		w32.PostMessage(w32.HWND(number(0)), w32.WM_CLOSE, 0, 0)
	case "picture": // into a file, and the colours at each x, y
		picture := screen()
		save(args[0], picture)
		colours := [][3]uint8{}
		for i := 1; i < len(args); i += 2 {
			c := picture.RGBAAt(number(i), number(i+1))
			colours = append(colours, [3]uint8{c.R, c.G, c.B})
		}
		answer = colours
	case "green": // fills the screen like another app, until someone ends this
		green()
	default:
		log.Fatal("unknown: ", what)
	}
	if err := json.NewEncoder(os.Stdout).Encode(answer); err != nil {
		log.Fatal(err)
	}
}

func windowsOf(process uint32) []window {
	family := map[uint32]bool{process: true}
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		log.Fatal(err)
	}
	defer windows.CloseHandle(all)
	for before := 0; before != len(family); { // until there are no more children of children
		before = len(family)
		entry := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
		for err := windows.Process32First(all, &entry); err == nil; err = windows.Process32Next(all, &entry) {
			if family[entry.ParentProcessID] {
				family[entry.ProcessID] = true
			}
		}
	}
	found := []window{}
	w32.EnumWindows(windows.NewCallback(func(hwnd w32.HWND, _ uintptr) uintptr {
		_, owner := w32.GetWindowThreadProcessId(hwnd)
		box, inside := w32.GetWindowRect(hwnd), w32.GetClientRect(hwnd)
		if family[uint32(owner)] && w32.IsWindowVisible(hwnd) && box.Right > box.Left {
			found = append(found, window{
				Handle: hwnd, Title: w32.GetWindowText(hwnd), Class: w32.GetClassName(hwnd),
				Ours: uint32(owner) == process,
				Left: box.Left, Top: box.Top, Width: box.Right - box.Left, Height: box.Bottom - box.Top,
				Inside:  [2]int32{inside.Right, inside.Bottom},
				OnTop:   w32.GetWindowLong(hwnd, w32.GWL_EXSTYLE)&w32.WS_EX_TOPMOST != 0,
				InFront: w32.GetForegroundWindow() == hwnd,
			})
		}
		return 1
	}), 0)
	return found
}

var mouseEvent = windows.NewLazySystemDLL("user32.dll").NewProc("mouse_event")

func move(x, y int) {
	w32.SetCursorPos(x, y)
	mouseEvent.Call(1, 0, 0, 0, 0) // moved by nothing, or some programs don't notice
	time.Sleep(15 * time.Millisecond)
}

func press(down bool) {
	what := uintptr(4)
	if down {
		what = 2
	}
	mouseEvent.Call(what, 0, 0, 0, 0)
	time.Sleep(30 * time.Millisecond)
}

// drag goes a little way first, and waits there until the app has noticed.
func drag(x, y, toX, toY int) {
	const steps = 40
	move(x, y)
	time.Sleep(200 * time.Millisecond)
	press(true)
	for i := range steps {
		move(x+(toX-x)*(i+1)/steps, y+(toY-y)*(i+1)/steps)
		if i == 0 {
			time.Sleep(600 * time.Millisecond)
		}
	}
	time.Sleep(300 * time.Millisecond)
	press(false)
	time.Sleep(300 * time.Millisecond)
}

func screen() *image.RGBA {
	width, height := w32.GetSystemMetrics(w32.SM_CXSCREEN), w32.GetSystemMetrics(w32.SM_CYSCREEN)
	from := w32.GetDC(0)
	to := w32.CreateCompatibleDC(from)
	var bits unsafe.Pointer
	var info w32.BITMAPINFO
	info.BmiHeader = w32.BITMAPINFOHEADER{BiWidth: int32(width), BiHeight: -int32(height), BiPlanes: 1, BiBitCount: 32}
	info.BmiHeader.BiSize = uint32(unsafe.Sizeof(info.BmiHeader))
	w32.SelectObject(to, w32.HGDIOBJ(w32.CreateDIBSection(from, &info, w32.DIB_RGB_COLORS, &bits, 0, 0)))
	w32.BitBlt(to, 0, 0, width, height, from, 0, 0, w32.SRCCOPY|w32.CAPTUREBLT)
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for i, c := range unsafe.Slice((*[4]uint8)(bits), width*height) {
		picture.SetRGBA(i%width, i/width, color.RGBA{c[2], c[1], c[0], 255})
	}
	return picture
}

func save(path string, picture image.Image) {
	file, err := os.Create(path)
	if err == nil {
		err = png.Encode(file, picture)
	}
	if err == nil {
		err = file.Close()
	}
	if err != nil {
		log.Fatal(err)
	}
}

func green() {
	name := windows.StringToUTF16Ptr("Green")
	class := w32.WNDCLASSEX{
		WndProc:    windows.NewCallback(w32.DefWindowProc),
		Background: w32.CreateSolidBrush(0x00c800), // blue, green, red
		ClassName:  name,
	}
	class.Size = uint32(unsafe.Sizeof(class))
	w32.RegisterClassEx(&class)
	width, height := w32.GetSystemMetrics(w32.SM_CXSCREEN), w32.GetSystemMetrics(w32.SM_CYSCREEN)
	if w32.CreateWindowEx(0, name, name, w32.WS_POPUP|w32.WS_VISIBLE, 0, 0, width, height, 0, 0, 0, nil) == 0 {
		log.Fatal("no window")
	}
	for message := (w32.MSG{}); w32.GetMessage(&message, 0, 0, 0) > 0; {
		w32.DispatchMessage(&message)
	}
}
