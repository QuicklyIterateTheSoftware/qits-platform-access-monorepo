//go:build windows

package tray

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	ctrlNodeEdit       = 101
	ctrlMemEdit        = 102
	ctrlAllotmentsEdit = 103
	ctrlSaveBtn        = 104
	ctrlCancelBtn      = 105
)

type settingsDialog struct {
	app          *trayApp
	hwnd         uintptr
	nodeEdit     uintptr
	memEdit      uintptr
	allotEdit    uintptr
	saveBtn      uintptr
	prevServices []string
}

var (
	settingsClassRegistered bool
	activeSettingsDialog    *settingsDialog
)

func (a *trayApp) openSettings() {
	if a.settings != nil && a.settings.hwnd != 0 {
		procSetForegroundWin.Call(a.settings.hwnd)
		return
	}

	className, _ := windows.UTF16PtrFromString("QitsTraySettingsWindow")
	if !settingsClassRegistered {
		wc := wndClassExW{
			Size:       uint32(unsafe.Sizeof(wndClassExW{})),
			WndProc:    syscall.NewCallback(settingsWndProc),
			Instance:   a.hInst,
			Background: 16, // COLOR_BTNFACE + 1
			ClassName:  className,
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			settingsClassRegistered = true
		}
	}

	const width, height = 380, 310
	screenW, _, _ := procGetSystemMetrics.Call(smCXScreen)
	screenH, _, _ := procGetSystemMetrics.Call(smCYScreen)
	x := (int32(screenW) - width) / 2
	y := (int32(screenH) - height) / 2

	title, _ := windows.UTF16PtrFromString("QITS Workstation Settings")
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsCaption|wsSysMenu|wsVisible,
		uintptr(x), uintptr(y), width, height,
		a.hwnd, 0, a.hInst, 0,
	)
	if hwnd == 0 {
		return
	}

	a.mu.Lock()
	snap := a.snap
	cfg := a.ctrl.Config.Clone()
	a.mu.Unlock()

	font, _, _ := procGetStockObject.Call(defaultGUIFont)
	createChild := func(cls, text string, style, exStyle uintptr, cx, cy, cw, ch, id int32) uintptr {
		clsPtr, _ := windows.UTF16PtrFromString(cls)
		txtPtr, _ := windows.UTF16PtrFromString(text)
		h, _, _ := procCreateWindowExW.Call(
			exStyle,
			uintptr(unsafe.Pointer(clsPtr)),
			uintptr(unsafe.Pointer(txtPtr)),
			wsChild|wsVisible|style,
			uintptr(cx), uintptr(cy), uintptr(cw), uintptr(ch),
			hwnd, uintptr(id), a.hInst, 0,
		)
		if h != 0 && font != 0 {
			procSendMessageW.Call(h, wmSetFont, font, 1)
		}
		return h
	}

	memText := ""
	if cfg.UsableMemoryMB != nil {
		memText = strconv.Itoa(*cfg.UsableMemoryMB)
	} else if snap.UsableMemoryMB != nil {
		memText = strconv.Itoa(*snap.UsableMemoryMB)
	}

	allotText := FormatAllotmentsText(cfg.Allotments, snap.DiscoveredServices)

	createChild("STATIC", "Target node:", 0, 0, 14, 14, 120, 18, 0)
	nodeEdit := createChild("EDIT", cfg.Node, wsBorder|wsTabStop|esAutoHScroll, wsExClientEdge, 14, 34, 336, 24, ctrlNodeEdit)

	createChild("STATIC", "Usable memory (MiB, blank = default):", 0, 0, 14, 68, 280, 18, 0)
	memEdit := createChild("EDIT", memText, wsBorder|wsTabStop|esAutoHScroll, wsExClientEdge, 14, 88, 336, 24, ctrlMemEdit)

	createChild("STATIC", "Service allotments (service=percent, one per line):", 0, 0, 14, 122, 336, 18, 0)
	allotEdit := createChild("EDIT", allotText, wsBorder|wsTabStop|wsVScroll|esMultiline|esWantReturn, wsExClientEdge, 14, 142, 336, 86, ctrlAllotmentsEdit)

	saveBtn := createChild("BUTTON", "Save", wsTabStop|bsDefPushButton, 0, 174, 240, 84, 26, ctrlSaveBtn)
	createChild("BUTTON", "Cancel", wsTabStop|bsPushButton, 0, 266, 240, 84, 26, ctrlCancelBtn)

	dlg := &settingsDialog{
		app:          a,
		hwnd:         hwnd,
		nodeEdit:     nodeEdit,
		memEdit:      memEdit,
		allotEdit:    allotEdit,
		saveBtn:      saveBtn,
		prevServices: snap.DiscoveredServices,
	}
	a.settings = dlg
	activeSettingsDialog = dlg

	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)
	procSetForegroundWin.Call(hwnd)
}

func (a *trayApp) closeSettings() {
	if a.settings != nil && a.settings.hwnd != 0 {
		procDestroyWindow.Call(a.settings.hwnd)
	}
}

func settingsWndProc(hwnd uintptr, umsg uint32, wparam, lparam uintptr) uintptr {
	dlg := activeSettingsDialog
	if dlg == nil || dlg.hwnd != hwnd {
		ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(umsg), wparam, lparam)
		return ret
	}
	switch umsg {
	case wmCommand:
		switch uint16(wparam & 0xFFFF) {
		case ctrlSaveBtn:
			dlg.onSave()
			return 0
		case ctrlCancelBtn:
			procDestroyWindow.Call(hwnd)
			return 0
		}
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		dlg.app.settings = nil
		activeSettingsDialog = nil
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(umsg), wparam, lparam)
	return ret
}

func (d *settingsDialog) onSave() {
	node := strings.TrimSpace(getWindowText(d.nodeEdit))
	if node == "" {
		showErrorBox(d.hwnd, "Target node must not be empty.")
		return
	}

	memRaw := strings.TrimSpace(getWindowText(d.memEdit))
	var usableMem *int
	if memRaw != "" {
		mb, err := strconv.Atoi(memRaw)
		if err != nil || mb <= 0 {
			showErrorBox(d.hwnd, "Usable memory must be a positive integer (MiB) or blank.")
			return
		}
		usableMem = &mb
	}

	allotments, err := ParseAllotmentsText(getWindowText(d.allotEdit))
	if err != nil {
		showErrorBox(d.hwnd, err.Error())
		return
	}

	next := d.app.ctrl.Config.Clone()
	next.Node = node
	next.UsableMemoryMB = usableMem
	next.Allotments = allotments
	if err := next.Validate(); err != nil {
		showErrorBox(d.hwnd, err.Error())
		return
	}

	prev := d.prevServices
	procEnableWindow.Call(d.saveBtn, 0)
	procDestroyWindow.Call(d.hwnd)

	d.app.runAsyncAction(func(ctx context.Context) error {
		if err := d.app.ctrl.ApplySettings(ctx, next, prev); err != nil {
			return fmt.Errorf("apply settings: %w", err)
		}
		return nil
	})
}

func getWindowText(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLenW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, length+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), length+1)
	return windows.UTF16ToString(buf)
}

func showErrorBox(hwnd uintptr, message string) {
	msgPtr, _ := windows.UTF16PtrFromString(message)
	titlePtr, _ := windows.UTF16PtrFromString("QITS Tray Settings")
	procMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(msgPtr)), uintptr(unsafe.Pointer(titlePtr)), mbOK|mbIconError)
}
