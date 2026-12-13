package watch

import (
	"bytes"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Bind new removal archives to the signed-in Windows user. No machine-wide
// key, interactive credential prompts or plaintext fallback.
const protectedArchives = true

func protectArchive(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 || uint64(len(data)) > 1<<32-1 {
		return nil, errors.New("备份内容大小异常。")
	}
	src := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&src, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, errors.New("Windows 无法处理这份备份，请使用移除时的 Windows 账号。")
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return bytes.Clone(unsafe.Slice(out.Data, out.Size)), nil
}
