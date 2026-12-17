// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package dualsoulpdf

import (
	"bytes"
	"testing"

	"github.com/anchorseek/anchorseek/pkg/protocol"
)

func TestDualSoulPDF_LosslessRoundTrip(t *testing.T) {
	parentID := "01JFD00020VARREMAINFLOW001"
	original := protocol.AnchorPack{
		Schema:         protocol.PackSchema,
		PackID:         "01JFDPACKTEST0000000000001",
		ExportedAtMS:   1797500500000,
		DomainGroup:    "艾尔登法环",
		ClusterTitle:   "白面具支线",
		VerifiedModels: []string{"Gemini", "千问"},
		Nodes: []protocol.AnchorPackNode{
			{
				NodeID:       parentID,
				SortOrder:    10,
				Role:         protocol.RoleChapter,
				ChapterTitle: "白面具支线主流程",
				Blocks: []protocol.NDJSONBlock{
					{Block: protocol.BlockQuickVerdict, Title: "核心定论", Summary: "王朝庙中段反入侵拿梵雷的花束"},
				},
			},
			{
				NodeID:       "01JFD00021VARREMISSINGBR02",
				ParentNodeID: &parentID,
				SortOrder:    11,
				Role:         protocol.RoleBranch,
				ChapterTitle: "排障：为什么白面具NPC不见了？",
				Blocks: []protocol.NDJSONBlock{
					{
						Block: protocol.BlockStepPlaybook,
						Title: "白面具消失4种原因",
						Pitfalls: []protocol.PitfallFAQ{
							{Level: "FATAL", Question: "提前击杀鲜血君王蒙格", Answer: "红符永久消失"},
						},
					},
				},
			},
		},
	}

	pdfBytes, err := BuildFallbackMinimalPDF(original)
	if err != nil {
		t.Fatalf("BuildFallbackMinimalPDF failed: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-1.7")) || !bytes.HasSuffix(bytes.TrimSpace(pdfBytes), []byte("%%EOF")) {
		t.Fatalf("invalid PDF wrapper structure")
	}

	restored, err := ExtractAnchorPackFromPDF(pdfBytes)
	if err != nil {
		t.Fatalf("ExtractAnchorPackFromPDF failed: %v", err)
	}
	if restored.DomainGroup != "艾尔登法环" || len(restored.Nodes) != 2 {
		t.Fatalf("unexpected restored pack: %+v", restored)
	}
	if restored.Nodes[1].Role != protocol.RoleBranch || *restored.Nodes[1].ParentNodeID != parentID {
		t.Fatalf("branch parent lineage lost: %+v", restored.Nodes[1])
	}
	if restored.Nodes[1].Blocks[0].Pitfalls[0].Level != "FATAL" {
		t.Fatalf("pitfall level lost: %+v", restored.Nodes[1].Blocks[0])
	}
}
