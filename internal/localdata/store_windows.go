//go:build windows

package localdata

import (
	"bytes"
	"errors"
	"golang.org/x/sys/windows"
	"runtime"
	"unsafe"
)

func Protect(raw []byte, wrap bool) ([]byte, error) {
	if len(raw) == 0 || len(raw) > 64<<20 {
		return nil, errors.New("invalid local data size")
	}
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var out windows.DataBlob
	var err error
	if wrap {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	runtime.KeepAlive(raw)
	if err != nil {
		return nil, errors.New("Protected data unavailable for this Windows user")
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	data := unsafe.Slice(out.Data, int(out.Size))
	defer clear(data)
	return bytes.Clone(data), nil
}
