//go:build windows

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// Pure-Go Zero-CGO Win32 Global Hotkey (Alt+Space), System Tray Icon (Shell_NotifyIconW),
// Edge WebView2 App-Mode frameless/clean window host, and 0-KB-font OS Edge Print-to-PDF!

var (
	user32               = syscall.NewLazyDLL("user32.dll")
	shell32              = syscall.NewLazyDLL("shell32.dll")
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procRegisterHotKey   = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32.NewProc("UnregisterHotKey")
	procGetMessageW      = user32.NewProc("GetMessageW")
	procTranslateMessage = user32.NewProc("TranslateMessage")
	procDispatchMessageW = user32.NewProc("DispatchMessageW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procLoadIconW        = user32.NewProc("LoadIconW")
	procCreatePopupMenu  = user32.NewProc("CreatePopupMenu")
	procAppendMenuW      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu   = user32.NewProc("TrackPopupMenu")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procSetForegroundWnd = user32.NewProc("SetForegroundWindow")
	procPostQuitMessage  = user32.NewProc("PostQuitMessage")
	procShellNotifyIconW = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmHotkey    = 0x0312
	wmAppTray   = 0x8001
	wmCommand   = 0x0111
	wmLButtonUp = 0x0202
	wmRButtonUp = 0x0205

	modAlt     = 0x0001
	modNorep   = 0x4000
	vkSpace    = 0x20
	hotkeyID   = 1

	nimAdd    = 0x00000000
	nimDelete = 0x00000002
	nifMsg    = 0x00000001
	nifIcon   = 0x00000002
	nifTip    = 0x00000004

	idiApplication = 32512
	tpmRightButton = 0x0002
	mfString       = 0x00000000

	cmdOpenSearch = 1001
	cmdQuitApp    = 1002
)

type point struct{ x, y int32 }

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
}

func runPlatformDesktopShell(appURL string, onExit func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer onExit()

	// Open clean Edge WebView2 App Window immediately on first start
	openDesktopAppWindow(appURL)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsName, _ := syscall.UTF16PtrFromString("AnchorSeekTrayHostClass")
	hIcon, _, _ := procLoadIconW.Call(0, idiApplication)

	wndProc := syscall.NewCallback(func(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
		switch uMsg {
		case wmHotkey:
			if wParam == hotkeyID {
				openDesktopAppWindow(appURL)
			}
			return 0
		case wmAppTray:
			if lParam == wmLButtonUp {
				openDesktopAppWindow(appURL)
			} else if lParam == wmRButtonUp {
				showTrayContextMenu(hwnd)
			}
			return 0
		case wmCommand:
			switch int(wParam & 0xFFFF) {
			case cmdOpenSearch:
				openDesktopAppWindow(appURL)
			case cmdQuitApp:
				procPostQuitMessage.Call(0)
			}
			return 0
		}
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
		return ret
	})

	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   wndProc,
		hInstance:     hInst,
		hIcon:         hIcon,
		lpszClassName: clsName,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	winTitle, _ := syscall.UTF16PtrFromString("AnchorSeekHost")
	hwnd, _, _ := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(clsName)), uintptr(unsafe.Pointer(winTitle)), 0, 0, 0, 0, 0, 0, 0, hInst, 0)

	// Register Alt+Space Global Hotkey
	procRegisterHotKey.Call(hwnd, hotkeyID, modAlt|modNorep, vkSpace)
	defer procUnregisterHotKey.Call(hwnd, hotkeyID)

	// Add System Tray Anchor Icon
	var nid notifyIconDataW
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	nid.hWnd = hwnd
	nid.uID = 1
	nid.uFlags = nifMsg | nifIcon | nifTip
	nid.uCallbackMessage = wmAppTray
	nid.hIcon = hIcon
	tipUTF16, _ := syscall.UTF16FromString("AnchorSeek · 零广告意图簇搜索 (Alt+Space)")
	copy(nid.szTip[:], tipUTF16)
	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	defer procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func showTrayContextMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	lblOpen, _ := syscall.UTF16PtrFromString("呼出 AnchorSeek 搜索窗 (Alt+Space)")
	lblQuit, _ := syscall.UTF16PtrFromString("退出 AnchorSeek")
	procAppendMenuW.Call(hMenu, mfString, cmdOpenSearch, uintptr(unsafe.Pointer(lblOpen)))
	procAppendMenuW.Call(hMenu, mfString, cmdQuitApp, uintptr(unsafe.Pointer(lblQuit)))

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWnd.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, tpmRightButton, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
}

func openDesktopAppWindow(appURL string) {
	if edgePath := locateWindowsEdgeOrChrome(); edgePath != "" {
		cmd := exec.Command(edgePath, "--app="+appURL, "--window-size=1240,800")
		_ = cmd.Start()
		return
	}
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", appURL).Start()
}

func printHTMLToVectorPDF(ctx context.Context, htmlContent string) ([]byte, error) {
	browser := locateWindowsEdgeOrChrome()
	if browser == "" {
		return nil, os.ErrNotExist
	}
	tmpDir, err := os.MkdirTemp("", "anchorseek_pdf_*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	htmlPath := filepath.Join(tmpDir, "playbook.html")
	pdfPath := filepath.Join(tmpDir, "playbook.pdf")
	if err := os.WriteFile(htmlPath, []byte(htmlContent), 0o600); err != nil {
		return nil, err
	}

	pCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(pCtx, browser, "--headless", "--disable-gpu", "--no-pdf-header-footer", "--print-to-pdf="+pdfPath, htmlPath)
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return os.ReadFile(pdfPath)
}

func locateWindowsEdgeOrChrome() string {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Microsoft\Edge\Application\msedge.exe`),
		filepath.Join(os.Getenv("ProgramFiles"), `Google\Chrome\Application\chrome.exe`),
		filepath.Join(os.Getenv("LOCALAPPDATA"), `Google\Chrome\Application\chrome.exe`),
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("msedge"); err == nil {
		return p
	}
	return ""
}
