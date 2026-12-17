//go:build windows

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package keyring

import (
	"strings"
	"syscall"
	"unsafe"
)

var (
	dllCrypt32         = syscall.NewLazyDLL("crypt32.dll")
	dllKernel32        = syscall.NewLazyDLL("kernel32.dll")
	procCryptProtect   = dllCrypt32.NewProc("CryptProtectData")
	procCryptUnprotect = dllCrypt32.NewProc("CryptUnprotectData")
	procLocalFree      = dllKernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func newBlob(d []byte) *dataBlob {
	if len(d) == 0 {
		return &dataBlob{}
	}
	return &dataBlob{
		cbData: uint32(len(d)),
		pbData: &d[0],
	}
}

func (b *dataBlob) bytes() []byte {
	if b.cbData == 0 || b.pbData == nil {
		return nil
	}
	out := make([]byte, b.cbData)
	src := unsafe.Slice(b.pbData, b.cbData)
	copy(out, src)
	return out
}

// protectBytes encrypts API keys using native Windows DPAPI (CryptProtectData)
// bound to the logged-in Windows user account with zero CGO dependencies.
func protectBytes(_ string, plain []byte) ([]byte, error) {
	var outBlob dataBlob
	r, _, err := procCryptProtect.Call(
		uintptr(unsafe.Pointer(newBlob(plain))),
		0, 0, 0, 0,
		0x1, // CRYPTPROTECT_UI_FORBIDDEN
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
	return outBlob.bytes(), nil
}

func unprotectBytes(_ string, enc []byte) ([]byte, error) {
	var outBlob dataBlob
	r, _, err := procCryptUnprotect.Call(
		uintptr(unsafe.Pointer(newBlob(enc))),
		0, 0, 0, 0,
		0x1, // CRYPTPROTECT_UI_FORBIDDEN
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return nil, err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
	return outBlob.bytes(), nil
}

// suppress unused import warning check helper
var _ = strings.Contains
