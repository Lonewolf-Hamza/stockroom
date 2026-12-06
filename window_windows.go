//go:build windows

package main

import (
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procMessageBox    = user32.NewProc("MessageBoxW")
	procFindWindow    = user32.NewProc("FindWindowW")
	procShowWindow    = user32.NewProc("ShowWindow")
	procSetForeground = user32.NewProc("SetForegroundWindow")
	instanceMutex     windows.Handle
)

const windowTitle = "Stockroom"

// openWindow shows url in Stockroom's own window and returns when the window is closed.
func openWindow(url, dataPath string) {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		DataPath:  dataPath,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  windowTitle,
			Width:  1280,
			Height: 820,
			IconId: 1, // the Stockroom icon built into the .exe
			Center: true,
		},
	})
	if w == nil {
		messageBox("Stockroom needs the Microsoft Edge WebView2 Runtime, which comes with Windows 10 and 11 "+
			"but is missing on this computer.\n\nStockroom will open in your web browser this time. To get its own "+
			"window, install the \"Evergreen Bootstrapper\" from:\nhttps://developer.microsoft.com/microsoft-edge/webview2/\n\n"+
			"Click OK to continue. Stockroom keeps running until you close the next message.", false)
		openBrowser(url)
		messageBox("Stockroom is running in your web browser.\n\nClick OK to stop Stockroom.", false)
		return
	}
	defer w.Destroy()
	w.Navigate(url)
	w.Run()
}

// singleInstance returns false when Stockroom is already open, after bringing that window to the front.
func singleInstance() bool {
	name, _ := windows.UTF16PtrFromString(`Local\StockroomDesktop`)
	h, err := windows.CreateMutex(nil, false, name)
	if err == windows.ERROR_ALREADY_EXISTS {
		title, _ := windows.UTF16PtrFromString(windowTitle)
		if hwnd, _, _ := procFindWindow.Call(0, uintptr(unsafe.Pointer(title))); hwnd != 0 {
			procShowWindow.Call(hwnd, 9) // SW_RESTORE
			procSetForeground.Call(hwnd)
		}
		return false
	}
	instanceMutex = h
	return true
}

func messageBox(text string, isError bool) {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString("Stockroom")
	flags := uintptr(0x40) // MB_ICONINFORMATION
	if isError {
		flags = 0x10 // MB_ICONERROR
	}
	procMessageBox.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
}
