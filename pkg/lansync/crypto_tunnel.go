// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package lansync

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/pbkdf2"
)

const (
	pbkdf2Iterations = 60000
	maxFrameBytes    = 64 * 1024 * 1024 // 64MB cap per sync payload
)

var (
	ErrAuthFailed   = errors.New("lansync: password authentication failed")
	ErrSessionFused = errors.New("lansync: session permanently fused after 3 failed password attempts")
)

// deriveSessionKeys combines ephemeral X25519 ECDH shared secret with user-entered sync password
// via PBKDF2-HMAC-SHA256 so passive Wi-Fi packet sniffers cannot brute-force short PINs offline,
// and active attackers get cut off by the 3-strike server fuse.
func deriveSessionKeys(sharedSecret, salt []byte, password string, initiatorPub, responderPub []byte) (aesKey, initiatorMAC, responderMAC []byte) {
	transcript := make([]byte, 0, len(sharedSecret)+len(initiatorPub)+len(responderPub)+len(password))
	transcript = append(transcript, sharedSecret...)
	transcript = append(transcript, initiatorPub...)
	transcript = append(transcript, responderPub...)
	transcript = append(transcript, []byte(password)...)

	master := pbkdf2.Key(transcript, salt, pbkdf2Iterations, 64, sha256.New)
	aesKey = master[:32]
	macKey := master[32:64]

	h1 := hmac.New(sha256.New, macKey)
	h1.Write([]byte("ANCHORSEEK_INITIATOR_V1|"))
	h1.Write(initiatorPub)
	h1.Write(responderPub)
	initiatorMAC = h1.Sum(nil)

	h2 := hmac.New(sha256.New, macKey)
	h2.Write([]byte("ANCHORSEEK_RESPONDER_V1|"))
	h2.Write(responderPub)
	h2.Write(initiatorPub)
	responderMAC = h2.Sum(nil)
	return
}

// HandshakeResponder executes the server side of X25519 + PBKDF2 mutual challenge over a TCP conn.
func HandshakeResponder(rw io.ReadWriter, password string) (cipher.AEAD, error) {
	curve := ecdh.X25519()
	priv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	respPub := priv.PublicKey().Bytes()
	salt := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, err
	}

	// 1. Read initiator 32-byte X25519 public key
	initPubBytes := make([]byte, 32)
	if _, err := io.ReadFull(rw, initPubBytes); err != nil {
		return nil, fmt.Errorf("read initiator pubkey: %w", err)
	}
	initPub, err := curve.NewPublicKey(initPubBytes)
	if err != nil {
		return nil, fmt.Errorf("invalid initiator x25519 key: %w", err)
	}

	// 2. Send responder 32-byte pubkey + 16-byte random salt
	if _, err := rw.Write(append(respPub, salt...)); err != nil {
		return nil, err
	}

	shared, err := priv.ECDH(initPub)
	if err != nil {
		return nil, err
	}
	aesKey, expectedInitMAC, respMAC := deriveSessionKeys(shared, salt, password, initPubBytes, respPub)

	// 3. Read & verify initiator 32-byte challenge MAC
	gotInitMAC := make([]byte, 32)
	if _, err := io.ReadFull(rw, gotInitMAC); err != nil {
		return nil, err
	}
	if !hmac.Equal(gotInitMAC, expectedInitMAC) {
		_, _ = rw.Write(make([]byte, 32)) // zero rejection frame
		return nil, ErrAuthFailed
	}

	// 4. Send responder proof MAC
	if _, err := rw.Write(respMAC); err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// HandshakeInitiator executes the client side of X25519 + PBKDF2 mutual challenge.
func HandshakeInitiator(rw io.ReadWriter, password string) (cipher.AEAD, error) {
	curve := ecdh.X25519()
	priv, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	initPub := priv.PublicKey().Bytes()

	// 1. Send initiator 32-byte pubkey
	if _, err := rw.Write(initPub); err != nil {
		return nil, err
	}

	// 2. Read responder 32-byte pubkey + 16-byte salt
	buf := make([]byte, 48)
	if _, err := io.ReadFull(rw, buf); err != nil {
		return nil, err
	}
	respPubBytes, salt := buf[:32], buf[32:48]
	respPub, err := curve.NewPublicKey(respPubBytes)
	if err != nil {
		return nil, err
	}

	shared, err := priv.ECDH(respPub)
	if err != nil {
		return nil, err
	}
	aesKey, initMAC, expectedRespMAC := deriveSessionKeys(shared, salt, password, initPub, respPubBytes)

	// 3. Send initiator MAC
	if _, err := rw.Write(initMAC); err != nil {
		return nil, err
	}

	// 4. Read & verify responder MAC
	gotRespMAC := make([]byte, 32)
	if _, err := io.ReadFull(rw, gotRespMAC); err != nil {
		return nil, ErrAuthFailed
	}
	if !hmac.Equal(gotRespMAC, expectedRespMAC) {
		return nil, ErrAuthFailed
	}

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func WriteEncryptedFrame(w io.Writer, aead cipher.AEAD, plain []byte) error {
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	ct := aead.Seal(nil, nonce, plain, nil)
	totalLen := uint32(len(nonce) + len(ct))
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], totalLen)
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	if _, err := w.Write(nonce); err != nil {
		return err
	}
	_, err := w.Write(ct)
	return err
}

func ReadEncryptedFrame(r io.Reader, aead cipher.AEAD) ([]byte, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	totalLen := binary.BigEndian.Uint32(hdr[:])
	if totalLen < uint32(aead.NonceSize()) || totalLen > maxFrameBytes {
		return nil, fmt.Errorf("invalid encrypted frame size: %d", totalLen)
	}
	frame := make([]byte, totalLen)
	if _, err := io.ReadFull(r, frame); err != nil {
		return nil, err
	}
	nonce, ct := frame[:aead.NonceSize()], frame[aead.NonceSize():]
	return aead.Open(nil, nonce, ct, nil)
}
