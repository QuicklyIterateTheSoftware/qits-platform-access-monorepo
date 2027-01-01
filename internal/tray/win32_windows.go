//go:build windows

package tray

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modUser32   = windows.NewLazySystemDLL("user32.dll")
	modShell32  = windows.NewLazySystemDLL("shell32.dll")
	modGDI32    = windows.NewLazySystemDLL("gdi32.dll")
	modKernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procGetModuleHandleW   = modKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW   = modUser32.NewProc("RegisterClassExW")
	procCreateWindowExW    = modUser32.NewProc("CreateWindowExW")
	procDestroyWindow      = modUser32.NewProc("DestroyWindow")
	procDefWindowProcW     = modUser32.NewProc("DefWindowProcW")
	procGetMessageW        = modUser32.NewProc("GetMessageW")
	procTranslateMessage   = modUser32.NewProc("TranslateMessage")
	procDispatchMessageW   = modUser32.NewProc("DispatchMessageW")
	procPostMessageW       = modUser32.NewProc("PostMessageW")
	procPostQuitMessage    = modUser32.NewProc("PostQuitMessage")
	procSetForegroundWin   = modUser32.NewProc("SetForegroundWindow")
	procCreatePopupMenu    = modUser32.NewProc("CreatePopupMenu")
	procDestroyMenu        = modUser32.NewProc("DestroyMenu")
	procAppendMenuW        = modUser32.NewProc("AppendMenuW")
	procTrackPopupMenuEx   = modUser32.NewProc("TrackPopupMenuEx")
	procGetCursorPos       = modUser32.NewProc("GetCursorPos")
	procSetTimer           = modUser32.NewProc("SetTimer")
	procKillTimer          = modUser32.NewProc("KillTimer")
	procLoadIconW          = modUser32.NewProc("LoadIconW")
	procDestroyIcon        = modUser32.NewProc("DestroyIcon")
	procCreateIconIndirect = modUser32.NewProc("CreateIconIndirect")
	procGetDC              = modUser32.NewProc("GetDC")
	procReleaseDC          = modUser32.NewProc("ReleaseDC")
	procShowWindow         = modUser32.NewProc("ShowWindow")
	procUpdateWindow       = modUser32.NewProc("UpdateWindow")
	procGetWindowTextW     = modUser32.NewProc("GetWindowTextW")
	procGetWindowTextLenW  = modUser32.NewProc("GetWindowTextLengthW")
	procSendMessageW       = modUser32.NewProc("SendMessageW")
	procMessageBoxW        = modUser32.NewProc("MessageBoxW")
	procGetSystemMetrics   = modUser32.NewProc("GetSystemMetrics")
	procEnableWindow       = modUser32.NewProc("EnableWindow")

	procShellNotifyIconW = modShell32.NewProc("Shell_NotifyIconW")

	procCreateDIBSection = modGDI32.NewProc("CreateDIBSection")
	procCreateBitmap     = modGDI32.NewProc("CreateBitmap")
	procDeleteObject     = modGDI32.NewProc("DeleteObject")
	procGetStockObject   = modGDI32.NewProc("GetStockObject")
)

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmCommand     = 0x0111
	wmTimer       = 0x0113
	wmSetFont     = 0x0030
	wmLButtonDbl  = 0x0203
	wmRButtonUp   = 0x0205
	wmContextMenu = 0x007B
	wmApp         = 0x8000

	wmTrayIcon       = wmApp + 1
	wmRefreshDone    = wmApp + 2
	wmActionFeedback = wmApp + 3
	wmQuitRequested  = wmApp + 4

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010

	niifInfo  = 0x00000001
	niifError = 0x00000003

	mfString    = 0x00000000
	mfSeparator = 0x00000800
	mfChecked   = 0x00000008
	mfGrayed    = 0x00000001
	mfPopup     = 0x00000010

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020
	tpmReturnCmd   = 0x0100

	wsOverlappedWindow = 0x00CF0000
	wsCaption          = 0x00C00000
	wsSysMenu          = 0x00080000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsBorder           = 0x00800000
	wsTabStop          = 0x00010000
	wsVScroll          = 0x00200000
	esAutoHScroll      = 0x0080
	esMultiline        = 0x0004
	esWantReturn       = 0x1000
	bsPushButton       = 0x00000000
	bsDefPushButton    = 0x00000001
	wsExClientEdge     = 0x00000200
	wsExTopmost        = 0x00000008

	swShow = 5

	mbOK        = 0x00000000
	mbIconError = 0x00000010

	defaultGUIFont = 17
	smCXScreen     = 0
	smCYScreen     = 1

	refreshTimerID = 1
	refreshEveryMs = 15000
	actionTimeout  = 45 * time.Second
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type point struct {
	X int32
	Y int32
}

type msg struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
}

type trayApp struct {
	ctrl   *Controller
	guard  *InstanceGuard
	hInst  uintptr
	hwnd   uintptr
	hIcon  uintptr
	nid    notifyIconDataW
	closed bool

	mu         sync.Mutex
	snap       Snapshot
	refreshing bool
	busy       bool
	balloonMsg string
	balloonErr bool
	settings   *settingsDialog
}

var activeTrayApp *trayApp

// Run starts the Windows system tray message loop until Exit or --quit.
func Run(ctrl *Controller) error {
	guard, err := AcquireInstance()
	if err != nil {
		return err
	}
	defer guard.Close()

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	hIcon := createTrayIcon()
	defer func() {
		if hIcon != 0 {
			procDestroyIcon.Call(hIcon)
		}
	}()

	app := &trayApp{
		ctrl:  ctrl,
		guard: guard,
		hInst: hInst,
		hIcon: hIcon,
		snap: Snapshot{
			Distro: ctrl.Config.Distro,
			Node:   ctrl.Config.Node,
		},
	}
	activeTrayApp = app
	defer func() { activeTrayApp = nil }()

	className, err := windows.UTF16PtrFromString("QitsTrayMessageWindow")
	if err != nil {
		return err
	}
	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:   syscall.NewCallback(trayWndProc),
		Instance:  hInst,
		ClassName: className,
	}
	if atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		return fmt.Errorf("RegisterClassExW failed: %w", callErr)
	}

	windowName, _ := windows.UTF16PtrFromString("QITS Tray")
	hwnd, _, callErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(windowName)),
		0,
		0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return fmt.Errorf("CreateWindowExW failed: %w", callErr)
	}
	app.hwnd = hwnd

	app.nid = notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:             hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: wmTrayIcon,
		HIcon:            hIcon,
	}
	copyUTF16(app.nid.SzTip[:], Tooltip(app.snap))
	if ok, _, callErr := procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&app.nid))); ok == 0 {
		procDestroyWindow.Call(hwnd)
		return fmt.Errorf("Shell_NotifyIconW(NIM_ADD) failed: %w", callErr)
	}
	defer app.removeIcon()

	procSetTimer.Call(hwnd, refreshTimerID, refreshEveryMs, 0)
	defer procKillTimer.Call(hwnd, refreshTimerID)

	guard.WatchStop(func() {
		procPostMessageW.Call(hwnd, wmQuitRequested, 0, 0)
	})

	app.triggerRefresh()

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	return nil
}

func trayWndProc(hwnd uintptr, umsg uint32, wparam, lparam uintptr) uintptr {
	app := activeTrayApp
	if app == nil {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(umsg), wparam, lparam)
		return ret
	}
	switch umsg {
	case wmTrayIcon:
		switch uint32(lparam) {
		case wmRButtonUp, wmContextMenu:
			app.showMenu()
		case wmLButtonDbl:
			app.openSettings()
		}
		return 0
	case wmTimer:
		if wparam == refreshTimerID {
			app.triggerRefresh()
		}
		return 0
	case wmRefreshDone:
		app.updateTooltip()
		return 0
	case wmActionFeedback:
		app.showPendingBalloon()
		app.updateTooltip()
		return 0
	case wmQuitRequested:
		app.closeSettings()
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		app.removeIcon()
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(umsg), wparam, lparam)
	return ret
}

func (a *trayApp) removeIcon() {
	if !a.closed && a.hwnd != 0 {
		a.closed = true
		procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&a.nid)))
	}
}

func (a *trayApp) updateTooltip() {
	a.mu.Lock()
	tip := Tooltip(a.snap)
	a.mu.Unlock()
	a.nid.UFlags = nifTip
	copyUTF16(a.nid.SzTip[:], tip)
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&a.nid)))
}

func (a *trayApp) postBalloon(title, body string, isErr bool) {
	a.mu.Lock()
	a.balloonMsg = body
	a.balloonErr = isErr
	a.mu.Unlock()
	if title != "" {
		copyUTF16(a.nid.SzInfoTitle[:], title)
	}
	procPostMessageW.Call(a.hwnd, wmActionFeedback, 0, 0)
}

func (a *trayApp) showPendingBalloon() {
	a.mu.Lock()
	body := a.balloonMsg
	isErr := a.balloonErr
	a.balloonMsg = ""
	a.mu.Unlock()
	if body == "" {
		return
	}
	a.nid.UFlags = nifInfo
	copyUTF16(a.nid.SzInfo[:], body)
	if isErr {
		copyUTF16(a.nid.SzInfoTitle[:], "QITS Tray Error")
		a.nid.DwInfoFlags = niifError
	} else {
		copyUTF16(a.nid.SzInfoTitle[:], "QITS Tray")
		a.nid.DwInfoFlags = niifInfo
	}
	procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&a.nid)))
}

func (a *trayApp) triggerRefresh() {
	a.mu.Lock()
	if a.refreshing {
		a.mu.Unlock()
		return
	}
	a.refreshing = true
	a.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
		defer cancel()
		snap := a.ctrl.Refresh(ctx)
		a.mu.Lock()
		a.snap = snap
		a.refreshing = false
		a.mu.Unlock()
		procPostMessageW.Call(a.hwnd, wmRefreshDone, 0, 0)
	}()
}

func (a *trayApp) runAsyncAction(fn func(context.Context) error) {
	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		a.postBalloon("QITS Tray", "Another action is already in progress.", false)
		return
	}
	a.busy = true
	a.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), actionTimeout)
		defer cancel()
		err := fn(ctx)
		snap := a.ctrl.Refresh(ctx)
		a.mu.Lock()
		a.snap = snap
		a.busy = false
		if err != nil {
			a.balloonMsg = err.Error()
			a.balloonErr = true
		}
		a.mu.Unlock()
		procPostMessageW.Call(a.hwnd, wmActionFeedback, 0, 0)
	}()
}

func (a *trayApp) showMenu() {
	// Refresh asynchronously for next open while showing current state immediately
	// so the Win32 message loop never freezes on WSL I/O.
	a.triggerRefresh()

	a.mu.Lock()
	snap := a.snap
	a.mu.Unlock()

	model := BuildMenu(snap)
	hMenu := buildWin32Menu(model.Items)
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWin.Call(a.hwnd)
	cmd, _, _ := procTrackPopupMenuEx.Call(
		hMenu,
		tpmRightButton|tpmBottomAlign|tpmReturnCmd,
		uintptr(pt.X),
		uintptr(pt.Y),
		a.hwnd,
		0,
	)
	procPostMessageW.Call(a.hwnd, 0, 0, 0)
	a.handleCommand(CommandID(cmd))
}

func buildWin32Menu(items []MenuItem) uintptr {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return 0
	}
	for _, item := range items {
		if item.Separator {
			procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
			continue
		}
		labelPtr, _ := windows.UTF16PtrFromString(item.Label)
		if len(item.Submenu) > 0 {
			sub := buildWin32Menu(item.Submenu)
			if sub == 0 {
				continue
			}
			procAppendMenuW.Call(hMenu, mfPopup|mfString, sub, uintptr(unsafe.Pointer(labelPtr)))
			continue
		}
		flags := uintptr(mfString)
		if item.Checked {
			flags |= mfChecked
		}
		if item.Disabled {
			flags |= mfGrayed
		}
		procAppendMenuW.Call(hMenu, flags, uintptr(item.ID), uintptr(unsafe.Pointer(labelPtr)))
	}
	return hMenu
}

func (a *trayApp) handleCommand(id CommandID) {
	a.mu.Lock()
	snap := a.snap
	a.mu.Unlock()

	switch id {
	case CmdSettings:
		a.openSettings()
	case CmdToggleQuotas:
		target := !snap.QuotasActive
		a.runAsyncAction(func(ctx context.Context) error {
			return a.ctrl.SetQuotasActive(ctx, target)
		})
	case CmdToggleMaintenance:
		target := !snap.MaintenanceActive
		a.runAsyncAction(func(ctx context.Context) error {
			return a.ctrl.SetMaintenance(ctx, target)
		})
	case CmdWSLStart:
		a.runAsyncAction(a.ctrl.StartWSL)
	case CmdWSLStop:
		a.runAsyncAction(a.ctrl.StopWSL)
	case CmdWSLShutdown:
		a.runAsyncAction(a.ctrl.ShutdownWSL)
	case CmdNodeAgentStart:
		a.runAsyncAction(a.ctrl.StartNodeAgent)
	case CmdNodeAgentStop:
		a.runAsyncAction(a.ctrl.StopNodeAgent)
	case CmdExit:
		a.closeSettings()
		procDestroyWindow.Call(a.hwnd)
	}
}

func copyUTF16(dst []uint16, s string) {
	for i := range dst {
		dst[i] = 0
	}
	u16, err := windows.UTF16FromString(s)
	if err != nil {
		return
	}
	maxLen := len(dst) - 1
	if len(u16) > maxLen {
		u16 = u16[:maxLen]
	}
	copy(dst, u16)
}
