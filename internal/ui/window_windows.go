//go:build windows

package ui

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

const WindowTitle = "NetMerge VPN — Управление сетями"

var (
	user32                  = windows.NewLazySystemDLL("user32.dll")
	advapi32                = windows.NewLazySystemDLL("advapi32.dll")
	dwmapi                  = windows.NewLazySystemDLL("dwmapi.dll")
	pFindWindowW            = user32.NewProc("FindWindowW")
	pShowWindow             = user32.NewProc("ShowWindow")
	pSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	pSetProcessDpiCtx       = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetShellWindow         = user32.NewProc("GetShellWindow")
	pGetWindowThreadProcID  = user32.NewProc("GetWindowThreadProcessId")
	pCreateProcessWithToken = advapi32.NewProc("CreateProcessWithTokenW")
	pDwmSetWindowAttr       = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	swRestore                = 9
	dwmaUseImmersiveDarkMode = 20
	dpiAwarenessPMv2         = ^uintptr(3)
)

func focusExistingWindow() bool {
	title, _ := windows.UTF16PtrFromString(WindowTitle)
	hwnd, _, _ := pFindWindowW.Call(0, uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		return false
	}
	pShowWindow.Call(hwnd, swRestore)
	pSetForegroundWindow.Call(hwnd)
	return true
}

// OpenWindow opens the Russian dashboard window (or brings the already open window to focus).
// When called from an elevated tray daemon, it spawns _ui using the desktop shell's non-elevated
// Medium-IL token so Edge WebView2's GPU compositor is not blocked by Windows UIPI.
func OpenWindow(url string) error {
	if focusExistingWindow() {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if windows.GetCurrentProcessToken().IsElevated() {
		if err := startUnelevated(exe, "_ui", url); err == nil {
			return nil
		}
		return launchAppFallback(url, true)
	}
	cmd := exec.Command(exe, "_ui", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// startUnelevated launches exe with the Medium-IL token of explorer.exe (the desktop shell).
func startUnelevated(exe string, args ...string) error {
	shellHWND, _, _ := pGetShellWindow.Call()
	if shellHWND == 0 {
		return fmt.Errorf("no shell window")
	}
	var shellPID uint32
	pGetWindowThreadProcID.Call(shellHWND, uintptr(unsafe.Pointer(&shellPID)))
	if shellPID == 0 {
		return fmt.Errorf("no shell pid")
	}
	hProc, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION, false, shellPID)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(hProc)

	var hShellToken windows.Token
	if err := windows.OpenProcessToken(hProc, windows.TOKEN_DUPLICATE, &hShellToken); err != nil {
		return err
	}
	defer hShellToken.Close()

	var hPrimary windows.Token
	const access = windows.TOKEN_QUERY | windows.TOKEN_ASSIGN_PRIMARY | windows.TOKEN_DUPLICATE |
		windows.TOKEN_ADJUST_DEFAULT | windows.TOKEN_ADJUST_SESSIONID
	if err := windows.DuplicateTokenEx(hShellToken, access, nil, windows.SecurityImpersonation, windows.TokenPrimary, &hPrimary); err != nil {
		return err
	}
	defer hPrimary.Close()

	var cmdParts []string
	cmdParts = append(cmdParts, windows.EscapeArg(exe))
	for _, a := range args {
		cmdParts = append(cmdParts, windows.EscapeArg(a))
	}
	appPtr, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	cmdPtr, err := windows.UTF16PtrFromString(strings.Join(cmdParts, " "))
	if err != nil {
		return err
	}
	dirPtr, _ := windows.UTF16PtrFromString(filepath.Dir(exe))

	var si windows.StartupInfo
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation

	r, _, callErr := pCreateProcessWithToken.Call(
		uintptr(hPrimary),
		0,
		uintptr(unsafe.Pointer(appPtr)),
		uintptr(unsafe.Pointer(cmdPtr)),
		windows.CREATE_NEW_PROCESS_GROUP,
		0,
		uintptr(unsafe.Pointer(dirPtr)),
		uintptr(unsafe.Pointer(&si)),
		uintptr(unsafe.Pointer(&pi)),
	)
	if r == 0 {
		return fmt.Errorf("CreateProcessWithTokenW: %w", callErr)
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return nil
}

// RunWindowProcess runs the native WebView2 window loop until the user closes it.
func RunWindowProcess(url string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if focusExistingWindow() {
		return nil
	}
	// Never host WebView2 inside an elevated HWND (Medium-IL GPU child is blocked by UIPI -> white screen).
	if windows.GetCurrentProcessToken().IsElevated() {
		if exe, err := os.Executable(); err == nil {
			if startUnelevated(exe, "_ui", url) == nil {
				return nil
			}
		}
		return launchAppFallback(url, true)
	}

	pSetProcessDpiCtx.Call(dpiAwarenessPMv2)

	// Fresh user-owned profile folder (separate from any earlier admin-owned webview2 folder).
	dataDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "NetMergeVPN", "ui_profile")
	_ = os.MkdirAll(dataDir, 0o755)

	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		DataPath:  dataDir,
		WindowOptions: webview2.WindowOptions{
			Title:  WindowTitle,
			Width:  1120,
			Height: 760,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		return launchAppFallback(url, false)
	}
	defer w.Destroy()

	if hwnd := uintptr(w.Window()); hwnd != 0 {
		dark := int32(1)
		pDwmSetWindowAttr.Call(hwnd, dwmaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&dark)), unsafe.Sizeof(dark))
	}
	w.SetSize(1120, 760, webview2.HintNone)
	w.Navigate(url)
	w.Dispatch(func() {
		w.SetSize(1120, 760, webview2.HintNone)
	})
	w.Run()
	return nil
}

func launchAppFallback(url string, elevated bool) error {
	for _, edge := range []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
	} {
		if _, err := os.Stat(edge); err == nil {
			userDir := filepath.Join(os.Getenv("LOCALAPPDATA"), "NetMergeVPN", "edge_app")
			if elevated {
				if err := startUnelevated(edge, "--app="+url, "--user-data-dir="+userDir, "--window-size=1120,760"); err == nil {
					return nil
				}
			} else {
				cmd := exec.Command(edge, "--app="+url, "--user-data-dir="+userDir, "--window-size=1120,760")
				cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
				return cmd.Start()
			}
		}
	}
	cmd := exec.Command("explorer.exe", url)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd.Start()
}
