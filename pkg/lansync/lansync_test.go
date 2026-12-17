//go:build !android

// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package lansync

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/anchorseek/anchorseek/pkg/keyring"
	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/store"
)

func TestLANSync_BidirectionalULIDMergeAnd3StrikeFuse(t *testing.T) {
	tmp := t.TempDir()

	// Device A (Windows Desktop) searches Shopify
	stA, err := store.OpenSQLite(filepath.Join(tmp, "win.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer stA.Close()
	vaultA, _ := keyring.OpenVault(filepath.Join(tmp, "vaultA"))

	_, err = stA.ApplySearchOutcome(
		"如何制作独立网站", "Shopify pricing",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Title: "核心定论", Summary: "Shopify $39/月"}},
		&protocol.NDJSONBlock{Block: protocol.BlockMemoryDelta, DomainGroup: "跨境独立站", ClusterTitle: "建站选型"},
		[]string{"Gemini"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Device B (Android Phone) searches Elden Ring independently while out
	stB, err := store.OpenSQLite(filepath.Join(tmp, "android.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer stB.Close()
	vaultB, _ := keyring.OpenVault(filepath.Join(tmp, "vaultB"))

	_, err = stB.ApplySearchOutcome(
		"白面具支线", "Elden Ring Varre",
		[]protocol.NDJSONBlock{{Block: protocol.BlockQuickVerdict, Title: "核心定论", Summary: "梵雷的花束"}},
		&protocol.NDJSONBlock{Block: protocol.BlockMemoryDelta, DomainGroup: "艾尔登法环", ClusterTitle: "白面具支线"},
		[]string{"千问"}, false,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Start On-Demand encrypted LAN session on Device A
	sess, err := StartOnDemandSession(context.Background(), "DEV_WIN", "Win11-Studio", "windows", "Anchor#2026", stA, vaultA, false)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	addr := "127.0.0.1:" + itoa(sess.TCPPort())

	// 1. Bidirectional Sync with correct password -> BOTH devices must now hold BOTH clusters!
	summary, err := SyncWithPeer(addr, "Anchor#2026", "DEV_AND", "Pixel-Android", false, stB, vaultB)
	if err != nil {
		t.Fatalf("SyncWithPeer failed: %v", err)
	}
	if summary.MergedClusters == 0 {
		t.Fatalf("expected merged clusters > 0, got %+v", summary)
	}

	treeA, _ := stA.ListDomainTree()
	treeB, _ := stB.ListDomainTree()
	if len(treeA) != 2 || len(treeB) != 2 {
		t.Fatalf("expected both devices to converge to 2 domain groups without overwriting! got A=%d B=%d", len(treeA), len(treeB))
	}

	// 2. Test 3-Strike Wrong Password Brute-Force Fuse!
	for i := 0; i < 3; i++ {
		_, err := SyncWithPeer(addr, "wrong-pin", "ATTACKER", "Sniffer", false, stB, nil)
		if err == nil {
			t.Fatalf("expected auth failure on wrong password")
		}
	}
	time.Sleep(50 * time.Millisecond)
	if !sess.IsFused() {
		t.Fatalf("expected session to fuse and shut down after 3 wrong password strikes!")
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
