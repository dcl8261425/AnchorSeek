// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package protocol

import (
	"encoding/json"
	"strings"
)

// BraceDepthScanner is a fault-tolerant, zero-white-screen streaming NDJSON parser.
// It preserves cross-chunk unclosed <think>...</think> tags without losing trailing buffer bytes,
// ignores ordinary '<' characters (such as "< 2ms"), emits each top-level {...} block the instant
// its closing brace arrives, repairs truncated trailing braces, and falls back to a quick_verdict
// card whenever zero core visual blocks (quick_verdict / comparison_matrix / step_playbook) were emitted.
type BraceDepthScanner struct {
	buf               strings.Builder
	rawPlain          strings.Builder
	emitted           int
	coreVisualEmitted int
	nonCoreRawSlices  []string
}

func NewBraceDepthScanner() *BraceDepthScanner {
	return &BraceDepthScanner{}
}

// Feed ingests a streaming chunk of model text and returns zero or more newly completed NDJSONBlocks.
func (s *BraceDepthScanner) Feed(chunk string) []NDJSONBlock {
	if chunk == "" {
		return nil
	}
	s.buf.WriteString(chunk)
	s.rawPlain.WriteString(chunk)
	return s.drainCompleted(false)
}

// Finalize flushes any remaining partial JSON object (attempting automatic brace/quote closure)
// and guarantees at least one core visual quick_verdict block whenever zero core visual cards
// were emitted and residual non-JSON text exists.
func (s *BraceDepthScanner) Finalize() []NDJSONBlock {
	out := s.drainCompleted(true)
	if s.coreVisualEmitted == 0 {
		clean := s.extractResidualPlainFallback()
		if clean != "" {
			fb := NDJSONBlock{
				Block:   BlockQuickVerdict,
				Title:   "检索摘要（模型非结构化降级展示）",
				Summary: clean,
			}
			s.emitted++
			s.coreVisualEmitted++
			out = append(out, fb)
		}
	}
	return out
}

func (s *BraceDepthScanner) drainCompleted(isFinal bool) []NDJSONBlock {
	rawBuf := s.buf.String()
	if rawBuf == "" {
		return nil
	}

	// Step 1: Strip complete <think>...</think> blocks, and if !isFinal, hold back any
	// unclosed <think>... tail OR trailing 1..6 byte prefix of "<think>" intact in s.buf!
	scannable, heldTail := splitScannableAndHeldThinkTail(rawBuf, isFinal)
	if scannable == "" {
		s.buf.Reset()
		s.buf.WriteString(heldTail)
		return nil
	}

	var blocks []NDJSONBlock
	n := len(scannable)
	i := 0
	lastConsumed := 0

	for i < n {
		if scannable[i] != '{' {
			i++
			continue
		}
		start := i
		depth := 0
		inStr := false
		esc := false
		end := -1

		for j := start; j < n; j++ {
			ch := scannable[j]
			if inStr {
				if esc {
					esc = false
				} else if ch == '\\' {
					esc = true
				} else if ch == '"' {
					inStr = false
				}
				continue
			}
			if ch == '"' {
				inStr = true
			} else if ch == '{' {
				depth++
			} else if ch == '}' {
				depth--
				if depth == 0 {
					end = j
					break
				}
			}
		}

		if end != -1 {
			rawSlice := scannable[start : end+1]
			if blk, ok := tryParseBlock(rawSlice); ok {
				blocks = append(blocks, blk)
				s.emitted++
				if IsCoreVisualBlock(blk.Block) {
					s.coreVisualEmitted++
				} else {
					s.nonCoreRawSlices = append(s.nonCoreRawSlices, rawSlice)
				}
			}
			i = end + 1
			lastConsumed = i
		} else {
			// Incomplete JSON object at end of currently scannable window
			if isFinal && heldTail == "" {
				rawSlice := scannable[start:]
				repaired := repairTruncatedJSON(rawSlice)
				if blk, ok := tryParseBlock(repaired); ok {
					blocks = append(blocks, blk)
					s.emitted++
					if IsCoreVisualBlock(blk.Block) {
						s.coreVisualEmitted++
					} else {
						s.nonCoreRawSlices = append(s.nonCoreRawSlices, rawSlice)
					}
				}
				lastConsumed = n
			}
			break
		}
	}

	s.buf.Reset()
	if lastConsumed < n {
		s.buf.WriteString(scannable[lastConsumed:])
	}
	if heldTail != "" {
		s.buf.WriteString(heldTail)
	}
	return blocks
}

// splitScannableAndHeldThinkTail strips closed <think>...</think> blocks while preserving
// any unclosed <think>... segment (or 1..6 byte suffix matching a prefix of "<think>") in heldTail
// during streaming (!isFinal). Ordinary '<' characters like "< 2ms" are never held back.
func splitScannableAndHeldThinkTail(s string, isFinal bool) (scannable string, heldTail string) {
	res := s
	for {
		openIdx := strings.Index(res, "<think>")
		if openIdx == -1 {
			break
		}
		closeRel := strings.Index(res[openIdx:], "</think>")
		if closeRel == -1 {
			if !isFinal {
				// Keep unclosed <think>... intact in heldTail until </think> arrives
				return res[:openIdx], res[openIdx:]
			}
			// At EOF (isFinal), discard unclosed <think>...
			res = res[:openIdx]
			break
		}
		res = res[:openIdx] + res[openIdx+closeRel+len("</think>"):]
	}

	if !isFinal && len(res) > 0 {
		const tag = "<think>"
		maxCheck := len(tag) - 1 // 1..6 bytes
		if len(res) < maxCheck {
			maxCheck = len(res)
		}
		for k := maxCheck; k >= 1; k-- {
			tail := res[len(res)-k:]
			if strings.HasPrefix(tag, tail) {
				return res[:len(res)-k], tail
			}
		}
	}
	return res, ""
}

func (s *BraceDepthScanner) extractResidualPlainFallback() string {
	// Order mandated by spec:
	// 1. Strip all <think>...</think> (and unclosed <think>...)
	work, _ := splitScannableAndHeldThinkTail(s.rawPlain.String(), true)
	// 2. Remove all parsed non-core raw JSON slices (e.g., anchor_banner, memory_delta)
	for _, rawSlice := range s.nonCoreRawSlices {
		if rawSlice != "" {
			work = strings.Replace(work, rawSlice, "", 1)
		}
	}
	// 3. Strip markdown code fences
	work = strings.ReplaceAll(work, "```json", "")
	work = strings.ReplaceAll(work, "```ndjson", "")
	work = strings.ReplaceAll(work, "```", "")
	return strings.TrimSpace(work)
}

func tryParseBlock(raw string) (NDJSONBlock, bool) {
	cleaned := sanitizeJSONQuirks(raw)
	var blk NDJSONBlock
	if err := json.Unmarshal([]byte(cleaned), &blk); err != nil {
		return NDJSONBlock{}, false
	}
	if blk.Block == "" {
		switch {
		case len(blk.Rows) > 0:
			blk.Block = BlockComparisonMatrix
		case len(blk.Steps) > 0 || len(blk.Pitfalls) > 0:
			blk.Block = BlockStepPlaybook
		case len(blk.Items) > 0:
			blk.Block = BlockSources
		case len(blk.Keywords) > 0 || blk.ClusterTitle != "":
			blk.Block = BlockMemoryDelta
		case blk.Summary != "" || len(blk.Facts) > 0:
			blk.Block = BlockQuickVerdict
		default:
			return NDJSONBlock{}, false
		}
	}
	if blk.Block == BlockComparisonMatrix && len(blk.Cols) == 0 && len(blk.Rows) > 0 {
		cols := []string{"方案 / 来源"}
		seenCol := map[string]bool{"方案 / 来源": true}
		for _, r := range blk.Rows {
			for k := range r.Cells {
				if !seenCol[k] {
					seenCol[k] = true
					cols = append(cols, k)
				}
			}
		}
		blk.Cols = cols
	}
	return blk, true
}

// sanitizeJSONQuirks removes trailing commas before '}' or ']' commonly emitted by 7B/8B models.
func sanitizeJSONQuirks(src string) string {
	var out strings.Builder
	out.Grow(len(src))
	inStr := false
	esc := false
	for i := 0; i < len(src); i++ {
		ch := src[i]
		if inStr {
			out.WriteByte(ch)
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			out.WriteByte(ch)
			continue
		}
		if ch == ',' {
			k := i + 1
			for k < len(src) && (src[k] == ' ' || src[k] == '\t' || src[k] == '\n' || src[k] == '\r') {
				k++
			}
			if k < len(src) && (src[k] == '}' || src[k] == ']') {
				continue
			}
		}
		out.WriteByte(ch)
	}
	return out.String()
}

// repairTruncatedJSON closes open quotes, brackets, and braces when a stream cuts off early.
func repairTruncatedJSON(partial string) string {
	s := strings.TrimSpace(partial)
	if s == "" || s[0] != '{' {
		return s
	}
	var stack []byte
	inStr := false
	esc := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inStr {
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{':
			stack = append(stack, '}')
		case '[':
			stack = append(stack, ']')
		case '}', ']':
			if len(stack) > 0 && stack[len(stack)-1] == ch {
				stack = stack[:len(stack)-1]
			}
		}
	}
	var b strings.Builder
	b.WriteString(s)
	if inStr {
		b.WriteByte('"')
	}
	res := strings.TrimRight(b.String(), " \t\r\n,:")
	var final strings.Builder
	final.WriteString(res)
	for i := len(stack) - 1; i >= 0; i-- {
		final.WriteByte(stack[i])
	}
	return final.String()
}

// StripThinkText removes complete and trailing unclosed <think> segments from plain model responses.
func StripThinkText(s string) string {
	clean, _ := splitScannableAndHeldThinkTail(s, true)
	return strings.TrimSpace(clean)
}
