//go:build windows

package dialog

import (
	"fmt"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// O seletor moderno do Windows (IFileOpenDialog), chamado por COM direto,
// sem biblioteca: são poucas chamadas, e cada uma é um índice na tabela de
// métodos da interface.
//
// Índices da vtable, na ordem de herança IUnknown → IModalWindow →
// IFileDialog (documentação do shobjidl.h):
const (
	methodRelease        = 2
	methodShow           = 3
	methodSetOptions     = 9
	methodGetOptions     = 10
	methodSetFolder      = 12
	methodSetTitle       = 17
	methodGetResult      = 20
	methodGetDisplayName = 5 // IShellItem
)

const (
	fosPickFolders      = 0x00000020
	fosForceFileSystem  = 0x00000040
	fosPathMustExist    = 0x00000800
	sigdnFileSysPath    = 0x80058000
	clsctxInprocServer  = 0x1
	coinitApartmentThrd = 0x2
	hresultCancelled    = 0x800704C7 // HRESULT_FROM_WIN32(ERROR_CANCELLED)
	rpcEChangedMode     = 0x80010106 // COM já iniciado noutro modo nesta thread
	sFalse              = 0x1        // COM já iniciado nesta thread, no mesmo modo
)

var (
	clsidFileOpenDialog = windows.GUID{Data1: 0xDC1C5A9C, Data2: 0xE88A, Data3: 0x4DDE,
		Data4: [8]byte{0xA5, 0xA1, 0x60, 0xF8, 0x2A, 0x20, 0xAE, 0xF7}}
	iidFileOpenDialog = windows.GUID{Data1: 0xD57C7288, Data2: 0xD4AD, Data3: 0x4768,
		Data4: [8]byte{0xBE, 0x02, 0x9D, 0x96, 0x95, 0x32, 0xD9, 0x60}}
	iidShellItem = windows.GUID{Data1: 0x43826D1E, Data2: 0xE718, Data3: 0x42EE,
		Data4: [8]byte{0xBC, 0x55, 0xA1, 0xE2, 0x61, 0xC3, 0x7B, 0xFE}}

	ole32                           = windows.NewLazySystemDLL("ole32.dll")
	shell32                         = windows.NewLazySystemDLL("shell32.dll")
	user32                          = windows.NewLazySystemDLL("user32.dll")
	procCoCreateInstance            = ole32.NewProc("CoCreateInstance")
	procSHCreateItemFromParsingName = shell32.NewProc("SHCreateItemFromParsingName")
	procGetForegroundWindow         = user32.NewProc("GetForegroundWindow")
)

// comObject é qualquer interface COM: o primeiro campo aponta para a vtable.
type comObject struct {
	vtable *[32]uintptr
}

func (o *comObject) call(method int, args ...uintptr) uintptr {
	result, _, _ := syscall.SyscallN(o.vtable[method], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return result
}

func (o *comObject) release() { o.call(methodRelease) }

func failed(hresult uintptr) bool { return int32(hresult) < 0 }

func pickFolder(title, initial string) (string, error) {
	// COM exige que as chamadas fiquem na mesma thread do sistema.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// O x/sys devolve qualquer HRESULT diferente de zero como erro, inclusive
	// S_FALSE (COM já iniciado nesta thread), que é sucesso e também pede
	// CoUninitialize. RPC_E_CHANGED_MODE (iniciado noutro modo) deixa usar
	// COM, mas sem desinicializar o que não iniciamos.
	switch err := windows.CoInitializeEx(0, coinitApartmentThrd); {
	case err == nil, err == syscall.Errno(sFalse):
		defer windows.CoUninitialize()
	case err == syscall.Errno(rpcEChangedMode):
	default:
		return "", fmt.Errorf("iniciar COM: %w", err)
	}

	var dialog *comObject
	hresult, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidFileOpenDialog)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidFileOpenDialog)), uintptr(unsafe.Pointer(&dialog)))
	if failed(hresult) {
		return "", fmt.Errorf("criar o seletor de pasta: 0x%08X", uint32(hresult))
	}
	defer dialog.release()

	var options uint32
	dialog.call(methodGetOptions, uintptr(unsafe.Pointer(&options)))
	dialog.call(methodSetOptions, uintptr(options|fosPickFolders|fosForceFileSystem|fosPathMustExist))

	if titlePointer, err := windows.UTF16PtrFromString(title); err == nil {
		dialog.call(methodSetTitle, uintptr(unsafe.Pointer(titlePointer)))
	}
	setInitialFolder(dialog, initial)

	// Com o navegador como dono, o diálogo abre na frente dele, e não atrás.
	owner, _, _ := procGetForegroundWindow.Call()
	hresult = dialog.call(methodShow, owner)
	if uint32(hresult) == hresultCancelled {
		return "", ErrCancelled
	}
	if failed(hresult) {
		return "", fmt.Errorf("abrir o seletor de pasta: 0x%08X", uint32(hresult))
	}

	var item *comObject
	if hresult = dialog.call(methodGetResult, uintptr(unsafe.Pointer(&item))); failed(hresult) {
		return "", fmt.Errorf("ler a pasta escolhida: 0x%08X", uint32(hresult))
	}
	defer item.release()

	var name *uint16
	if hresult = item.call(methodGetDisplayName, sigdnFileSysPath, uintptr(unsafe.Pointer(&name))); failed(hresult) {
		return "", fmt.Errorf("ler o caminho da pasta: 0x%08X", uint32(hresult))
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(name))
	return windows.UTF16PtrToString(name), nil
}

func setInitialFolder(dialog *comObject, initial string) {
	info, err := os.Stat(initial)
	if err != nil || !info.IsDir() {
		return
	}
	pathPointer, err := windows.UTF16PtrFromString(initial)
	if err != nil {
		return
	}
	var folder *comObject
	hresult, _, _ := procSHCreateItemFromParsingName.Call(uintptr(unsafe.Pointer(pathPointer)), 0,
		uintptr(unsafe.Pointer(&iidShellItem)), uintptr(unsafe.Pointer(&folder)))
	if failed(hresult) || folder == nil {
		return
	}
	defer folder.release()
	dialog.call(methodSetFolder, uintptr(unsafe.Pointer(folder)))
}
