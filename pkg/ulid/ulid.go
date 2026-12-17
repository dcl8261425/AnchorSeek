// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package ulid

import (
	"crypto/rand"
	"encoding/binary"
	"strings"
	"sync"
	"time"
)

const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var (
	mu       sync.Mutex
	lastMS   uint64
	lastEntr [10]byte
)

// New generates a lexicographically sortable, monotonic 26-char ULID string
// from the current UTC millisecond timestamp.
func New() string {
	return NewAt(time.Now().UTC())
}

// NewAt generates a monotonic 26-char ULID for a given timestamp.
func NewAt(t time.Time) string {
	ms := uint64(t.UnixMilli())

	mu.Lock()
	var entr [10]byte
	if ms == lastMS {
		entr = lastEntr
		incrementEntropy(&entr)
		lastEntr = entr
	} else {
		_, _ = rand.Read(entr[:])
		lastMS = ms
		lastEntr = entr
	}
	mu.Unlock()

	return encode(ms, entr)
}

func incrementEntropy(b *[10]byte) {
	for i := 9; i >= 0; i-- {
		b[i]++
		if b[i] != 0 {
			return
		}
	}
}

func encode(ms uint64, entr [10]byte) string {
	var out [26]byte
	// 48-bit timestamp -> 10 base32 chars
	out[0] = crockfordAlphabet[(ms>>45)&0x1F]
	out[1] = crockfordAlphabet[(ms>>40)&0x1F]
	out[2] = crockfordAlphabet[(ms>>35)&0x1F]
	out[3] = crockfordAlphabet[(ms>>30)&0x1F]
	out[4] = crockfordAlphabet[(ms>>25)&0x1F]
	out[5] = crockfordAlphabet[(ms>>20)&0x1F]
	out[6] = crockfordAlphabet[(ms>>15)&0x1F]
	out[7] = crockfordAlphabet[(ms>>10)&0x1F]
	out[8] = crockfordAlphabet[(ms>>5)&0x1F]
	out[9] = crockfordAlphabet[ms&0x1F]

	// 80-bit entropy -> 16 base32 chars
	hi := binary.BigEndian.Uint64(entr[0:8])
	lo := uint64(binary.BigEndian.Uint16(entr[8:10]))

	out[10] = crockfordAlphabet[(hi>>59)&0x1F]
	out[11] = crockfordAlphabet[(hi>>54)&0x1F]
	out[12] = crockfordAlphabet[(hi>>49)&0x1F]
	out[13] = crockfordAlphabet[(hi>>44)&0x1F]
	out[14] = crockfordAlphabet[(hi>>39)&0x1F]
	out[15] = crockfordAlphabet[(hi>>34)&0x1F]
	out[16] = crockfordAlphabet[(hi>>29)&0x1F]
	out[17] = crockfordAlphabet[(hi>>24)&0x1F]
	out[18] = crockfordAlphabet[(hi>>19)&0x1F]
	out[19] = crockfordAlphabet[(hi>>14)&0x1F]
	out[20] = crockfordAlphabet[(hi>>9)&0x1F]
	out[21] = crockfordAlphabet[(hi>>4)&0x1F]
	out[22] = crockfordAlphabet[((hi&0x0F)<<1)|((lo>>15)&0x01)]
	out[23] = crockfordAlphabet[(lo>>10)&0x1F]
	out[24] = crockfordAlphabet[(lo>>5)&0x1F]
	out[25] = crockfordAlphabet[lo&0x1F]

	return string(out[:])
}

// IsValid checks whether s is a valid 26-char Crockford Base32 ULID.
func IsValid(s string) bool {
	if len(s) != 26 {
		return false
	}
	u := strings.ToUpper(s)
	for i := 0; i < len(u); i++ {
		if !strings.ContainsRune(crockfordAlphabet, rune(u[i])) {
			return false
		}
	}
	return true
}
