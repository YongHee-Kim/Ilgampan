package main

import (
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	whMouseLL   = 14
	wmXButtonUp = 0x020C
	gaRoot      = 2
)

type msllHookStruct struct {
	x           int32
	y           int32
	mouseData   uint32
	flags       uint32
	time        uint32
	_pad        uint32
	dwExtraInfo uintptr
}

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procWindowFromPoint     = user32.NewProc("WindowFromPoint")
	procGetAncestor         = user32.NewProc("GetAncestor")

	mouseHookMu     sync.Mutex
	mouseHookHandle uintptr
	mouseHookTarget func() uintptr
	mouseHookNav    func(dir int)
	mouseHookCB     = syscall.NewCallback(mouseNavHookProc)
)

// installMouseNavHook installs a low-level Windows mouse hook on the calling
// UI thread so XBUTTON1/XBUTTON2 (mouse Back/Forward side buttons) work inside
// WebView2, whose child HWND belongs to msedgewebview2.exe and otherwise
// swallows mouse side-button clicks before the host window's WndProc sees them.
func installMouseNavHook(targetHWND func() uintptr, onNav func(dir int)) {
	mouseHookMu.Lock()
	defer mouseHookMu.Unlock()
	if mouseHookHandle != 0 {
		return
	}
	mouseHookTarget = targetHWND
	mouseHookNav = onNav
	h, _, _ := procSetWindowsHookExW.Call(whMouseLL, mouseHookCB, 0, 0)
	mouseHookHandle = h
}

func uninstallMouseNavHook() {
	mouseHookMu.Lock()
	h := mouseHookHandle
	mouseHookHandle = 0
	mouseHookTarget = nil
	mouseHookNav = nil
	mouseHookMu.Unlock()
	if h != 0 {
		_, _, _ = procUnhookWindowsHookEx.Call(h)
	}
}

func mouseNavHookProc(nCode int32, wParam, lParam uintptr) uintptr {
	if nCode >= 0 && wParam == wmXButtonUp && lParam != 0 {
		target := mouseHookTarget
		nav := mouseHookNav
		if target != nil && nav != nil {
			hwnd := target()
			if hwnd != 0 {
				fg, _, _ := procGetForegroundWindow.Call()
				if fg == hwnd {
					info := (*msllHookStruct)(unsafe.Pointer(lParam))
					packedPt := uintptr(uint32(info.x)) | (uintptr(uint32(info.y)) << 32)
					under, _, _ := procWindowFromPoint.Call(packedPt)
					root, _, _ := procGetAncestor.Call(under, gaRoot)
					if root == hwnd {
						btn := (info.mouseData >> 16) & 0xFFFF
						if btn == 1 {
							nav(-1)
							return 1
						}
						if btn == 2 {
							nav(1)
							return 1
						}
					}
				}
			}
		}
	}
	ret, _, _ := procCallNextHookEx.Call(0, uintptr(nCode), wParam, lParam)
	return ret
}
