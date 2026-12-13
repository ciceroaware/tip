// SPDX-License-Identifier: MIT

package win32

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// Internal hidden flags used exclusively for UAC self-elevation IPC.
	ElevatedOutFlag = "--__elevated-out"
	ElevatedErrFlag = "--__elevated-err"
)

var (
	modShell32          = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = modShell32.NewProc("ShellExecuteExW")
)

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
)

type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.Handle
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIconOrMon   windows.Handle
	hProcess     windows.Handle
}

// ErrElevationCanceled is returned when the user declines the UAC prompt.
var ErrElevationCanceled = errors.New("UAC elevation was canceled by user")

// IsElevated reports whether the current process is running with elevated
// (administrator) privileges.
func IsElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// CanWriteDirectory checks whether the current process can create and delete
// files in dir without requiring elevation.
func CanWriteDirectory(dir string) bool {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".tip-write-probe-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// StripAndAttachElevatedPipes checks args for internal UAC IPC flags, attaches
// stdout/stderr to the parent's named pipes if present, and returns the
// remaining CLI arguments along with a cleanup function to flush and close the
// pipes before exit.
func StripAndAttachElevatedPipes(args []string) (cleanArgs []string, outWriter, errWriter io.Writer, cleanup func(), err error) {
	outWriter = os.Stdout
	errWriter = os.Stderr
	cleanup = func() {}

	var outPipe, errPipe string
	cleanArgs = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case ElevatedOutFlag:
			if i+1 < len(args) {
				outPipe = args[i+1]
				i++
			}
		case ElevatedErrFlag:
			if i+1 < len(args) {
				errPipe = args[i+1]
				i++
			}
		default:
			cleanArgs = append(cleanArgs, args[i])
		}
	}

	if outPipe == "" && errPipe == "" {
		return cleanArgs, outWriter, errWriter, cleanup, nil
	}

	var closers []*os.File
	if outPipe != "" {
		f, openErr := os.OpenFile(outPipe, os.O_WRONLY, 0)
		if openErr != nil {
			return nil, nil, nil, nil, fmt.Errorf("connect elevated stdout pipe: %w", openErr)
		}
		os.Stdout = f
		outWriter = f
		closers = append(closers, f)
	}
	if errPipe != "" {
		f, openErr := os.OpenFile(errPipe, os.O_WRONLY, 0)
		if openErr != nil {
			for _, c := range closers {
				_ = c.Close()
			}
			return nil, nil, nil, nil, fmt.Errorf("connect elevated stderr pipe: %w", openErr)
		}
		os.Stderr = f
		errWriter = f
		closers = append(closers, f)
	}

	cleanup = func() {
		for _, c := range closers {
			_ = c.Sync()
			_ = c.Close()
		}
	}
	return cleanArgs, outWriter, errWriter, cleanup, nil
}

// RunElevated re-launches the current executable via UAC ("runas") with the
// given arguments, relays its stdout and stderr back to stdout/stderr over
// restricted Named Pipes, and returns the elevated child's exit code.
func RunElevated(args []string, stdout, stderr io.Writer) (int, error) {
	exePath, err := os.Executable()
	if err != nil {
		return 1, fmt.Errorf("resolve current executable: %w", err)
	}
	exePath, _ = filepath.Abs(exePath)

	cwd, err := os.Getwd()
	if err != nil {
		cwd = filepath.Dir(exePath)
	}

	nonce, err := randomHex(16)
	if err != nil {
		return 1, fmt.Errorf("generate IPC nonce: %w", err)
	}

	outPipeName := fmt.Sprintf(`\\.\pipe\tip-uac-%s-out`, nonce)
	errPipeName := fmt.Sprintf(`\\.\pipe\tip-uac-%s-err`, nonce)

	sa, err := restrictedPipeSecurityAttributes()
	if err != nil {
		return 1, fmt.Errorf("build IPC pipe security attributes: %w", err)
	}

	outPipe, err := createInboundPipe(outPipeName, sa)
	if err != nil {
		return 1, fmt.Errorf("create stdout IPC pipe: %w", err)
	}
	errPipe, err := createInboundPipe(errPipeName, sa)
	if err != nil {
		_ = windows.CloseHandle(outPipe)
		return 1, fmt.Errorf("create stderr IPC pipe: %w", err)
	}

	var wg sync.WaitGroup
	outDone := startPipeRelay(outPipe, outPipeName, stdout, &wg)
	errDone := startPipeRelay(errPipe, errPipeName, stderr, &wg)

	childArgs := make([]string, 0, len(args)+4)
	childArgs = append(childArgs, ElevatedOutFlag, outPipeName, ElevatedErrFlag, errPipeName)
	childArgs = append(childArgs, args...)

	hProc, execErr := shellExecuteRunAs(exePath, windows.ComposeCommandLine(childArgs), cwd)
	if execErr != nil {
		outDone.unblock()
		errDone.unblock()
		wg.Wait()
		if errors.Is(execErr, windows.ERROR_CANCELLED) {
			return 3, ErrElevationCanceled
		}
		return 1, fmt.Errorf("launch elevated process: %w", execErr)
	}
	defer windows.CloseHandle(hProc)

	if _, waitErr := windows.WaitForSingleObject(hProc, windows.INFINITE); waitErr != nil {
		outDone.unblock()
		errDone.unblock()
		wg.Wait()
		return 1, fmt.Errorf("wait for elevated process: %w", waitErr)
	}

	var exitCode uint32
	if err := windows.GetExitCodeProcess(hProc, &exitCode); err != nil {
		outDone.unblock()
		errDone.unblock()
		wg.Wait()
		return 1, fmt.Errorf("read elevated process exit code: %w", err)
	}

	// Ensure relays terminate cleanly even if the child exited without connecting.
	outDone.unblock()
	errDone.unblock()
	wg.Wait()

	return int(exitCode), nil
}

type pipeRelay struct {
	name      string
	connected atomic.Bool
}

func (r *pipeRelay) unblock() {
	if r.connected.Load() {
		return
	}
	// Open and immediately close a dummy client handle to wake ConnectNamedPipe.
	namePtr, err := windows.UTF16PtrFromString(r.name)
	if err != nil {
		return
	}
	h, err := windows.CreateFile(
		namePtr,
		windows.GENERIC_WRITE,
		0,
		nil,
		windows.OPEN_EXISTING,
		0,
		0,
	)
	if err == nil {
		_ = windows.CloseHandle(h)
	}
}

func startPipeRelay(h windows.Handle, pipeName string, dst io.Writer, wg *sync.WaitGroup) *pipeRelay {
	relay := &pipeRelay{name: pipeName}
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer windows.CloseHandle(h)

		err := windows.ConnectNamedPipe(h, nil)
		if err != nil && !errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			return
		}
		relay.connected.Store(true)

		buf := make([]byte, 4096)
		for {
			var n uint32
			rErr := windows.ReadFile(h, buf, &n, nil)
			if n > 0 && dst != nil {
				_, _ = dst.Write(buf[:n])
			}
			if rErr != nil {
				break
			}
		}
	}()
	return relay
}

func createInboundPipe(name string, sa *windows.SecurityAttributes) (windows.Handle, error) {
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, err
	}
	h, err := windows.CreateNamedPipe(
		namePtr,
		windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
		1,
		0,
		16384,
		0,
		sa,
	)
	if err != nil {
		return windows.InvalidHandle, err
	}
	return h, nil
}

func restrictedPipeSecurityAttributes() (*windows.SecurityAttributes, error) {
	tokUser, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	// Allow only the current user SID and BUILTIN\Administrators (for OTS UAC).
	sddl := fmt.Sprintf("D:(A;;GA;;;%s)(A;;GA;;;BA)", tokUser.User.Sid.String())
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil, err
	}
	return &windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
	}, nil
}

func shellExecuteRunAs(file, params, dir string) (windows.Handle, error) {
	verbPtr, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return 0, err
	}
	filePtr, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return 0, err
	}
	paramsPtr, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return 0, err
	}
	dirPtr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}

	sei := shellExecuteInfo{
		cbSize:       uint32(unsafe.Sizeof(shellExecuteInfo{})),
		fMask:        seeMaskNoCloseProcess | seeMaskNoAsync,
		lpVerb:       verbPtr,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		lpDirectory:  dirPtr,
		nShow:        windows.SW_HIDE,
	}

	r1, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r1 == 0 {
		if callErr != nil && callErr != windows.ERROR_SUCCESS {
			return 0, callErr
		}
		return 0, fmt.Errorf("ShellExecuteExW failed")
	}
	return sei.hProcess, nil
}

func randomHex(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
