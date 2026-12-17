// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/anchorseek/anchorseek/pkg/protocol"
)

func mdEscapeTableCell(s string) string {
	cleaned := strings.ReplaceAll(s, "\r\n", " ")
	cleaned = strings.ReplaceAll(cleaned, "\n", " ")
	cleaned = strings.ReplaceAll(cleaned, "\r", " ")
	cleaned = strings.ReplaceAll(cleaned, "|", `\|`)
	cleaned = strings.TrimSpace(cleaned)
	if cleaned == "" {
		return "-"
	}
	return cleaned
}

func mdShortHost(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return strings.TrimSpace(rawURL)
	}
	return strings.TrimPrefix(strings.ToLower(u.Host), "www.")
}

func mdFormatMatrixCell(row protocol.MatrixRow, colName string, colIdx int) string {
	cell, hasCell := row.Cells[colName]
	if len(cell.Diff) > 0 {
		var parts []string
		for _, d := range cell.Diff {
			m := strings.TrimSpace(d.Model)
			v := strings.TrimSpace(d.Val)
			if m != "" && v != "" {
				parts = append(parts, m+": "+v)
			} else if v != "" {
				parts = append(parts, v)
			}
		}
		if len(parts) > 0 {
			return mdEscapeTableCell("⚡ 分歧：" + strings.Join(parts, " / "))
		}
	}

	if colName == "官网" || colName == "官网/出处" || strings.EqualFold(colName, "url") {
		u := strings.TrimSpace(row.URL)
		if u == "" && hasCell {
			u = strings.TrimSpace(cell.Val)
		}
		if strings.HasPrefix(strings.ToLower(u), "http://") || strings.HasPrefix(strings.ToLower(u), "https://") {
			return mdEscapeTableCell(fmt.Sprintf("[%s](%s)", mdShortHost(u), u))
		}
		if u != "" {
			return mdEscapeTableCell(u)
		}
		return "-"
	}

	if colIdx == 0 {
		if hasCell && strings.TrimSpace(cell.Val) != "" {
			return mdEscapeTableCell(cell.Val)
		}
		if strings.TrimSpace(row.Entity) != "" {
			return mdEscapeTableCell(row.Entity)
		}
	}

	if hasCell && strings.TrimSpace(cell.Val) != "" {
		return mdEscapeTableCell(cell.Val)
	}
	return "-"
}

func pitfallBadgeLabel(level string) string {
	switch strings.ToUpper(strings.TrimSpace(level)) {
	case "FATAL":
		return "必避大坑"
	case "DESYNC":
		return "常见翻车"
	default:
		return "实用贴士"
	}
}

// FormatNodeMarkdown renders a single NodeRecord as clean, portable GitHub-Flavored Markdown (GFM)
// suitable for Obsidian, Notion, Logseq, GitHub Issues, or WeChat/IM paste.
func FormatNodeMarkdown(domainGroup, clusterTitle string, node protocol.NodeRecord, topLevel bool) string {
	var sb strings.Builder
	h1, h2, h3 := "#", "##", "###"
	if !topLevel {
		h1, h2, h3 = "##", "###", "####"
	}

	title := strings.TrimSpace(node.ChapterTitle)
	if title == "" {
		title = strings.TrimSpace(node.RawQuery)
	}
	if title == "" {
		title = "未命名条目"
	}

	sb.WriteString(fmt.Sprintf("%s %s\n\n", h1, title))

	var metaParts []string
	if strings.TrimSpace(domainGroup) != "" {
		if strings.TrimSpace(clusterTitle) != "" && !strings.EqualFold(strings.TrimSpace(domainGroup), strings.TrimSpace(clusterTitle)) {
			metaParts = append(metaParts, fmt.Sprintf("分类：%s · %s", strings.TrimSpace(domainGroup), strings.TrimSpace(clusterTitle)))
		} else {
			metaParts = append(metaParts, fmt.Sprintf("分类：%s", strings.TrimSpace(domainGroup)))
		}
	}
	if node.CreatedAtMS > 0 {
		metaParts = append(metaParts, "记录时间："+time.UnixMilli(node.CreatedAtMS).Format("2006-01-02 15:04"))
	}
	if rq := strings.TrimSpace(node.RawQuery); rq != "" && rq != title {
		metaParts = append(metaParts, "原始检索："+rq)
	}
	if len(node.VerifiedModels) > 0 {
		metaParts = append(metaParts, "核验引擎："+strings.Join(node.VerifiedModels, " + "))
	}
	if len(metaParts) > 0 {
		sb.WriteString("> " + strings.Join(metaParts, " | ") + "\n\n")
	}

	checkedSet := make(map[int]bool, len(node.CheckedSteps))
	for _, stNo := range node.CheckedSteps {
		checkedSet[stNo] = true
	}

	var sources []protocol.SourceItem
	for _, blk := range node.Blocks {
		switch blk.Block {
		case protocol.BlockQuickVerdict:
			vt := strings.TrimSpace(blk.Title)
			if vt == "" {
				vt = "核心定论"
			}
			sb.WriteString(fmt.Sprintf("%s 📌 %s\n\n", h2, vt))
			if s := strings.TrimSpace(blk.Summary); s != "" {
				sb.WriteString(s + "\n\n")
			}
			if len(blk.Facts) > 0 {
				for _, f := range blk.Facts {
					k := strings.TrimSpace(f.Key)
					v := strings.TrimSpace(f.Val)
					if k == "" && v == "" {
						continue
					}
					if k != "" && v != "" {
						sb.WriteString(fmt.Sprintf("- **%s**：%s\n", k, v))
					} else if k != "" {
						sb.WriteString(fmt.Sprintf("- **%s**\n", k))
					} else {
						sb.WriteString(fmt.Sprintf("- %s\n", v))
					}
				}
				sb.WriteString("\n")
			}

		case protocol.BlockComparisonMatrix:
			if len(blk.Rows) == 0 {
				continue
			}
			cols := blk.Cols
			if len(cols) == 0 {
				cols = []string{"方案"}
				seenCol := map[string]bool{"方案": true}
				for _, r := range blk.Rows {
					for ck := range r.Cells {
						if !seenCol[ck] {
							seenCol[ck] = true
							cols = append(cols, ck)
						}
					}
				}
			}
			mt := strings.TrimSpace(blk.Title)
			if mt == "" {
				mt = "方案横向对比"
			}
			sb.WriteString(fmt.Sprintf("%s ⊞ %s\n\n", h2, mt))

			var headCells, sepCells []string
			for _, c := range cols {
				headCells = append(headCells, mdEscapeTableCell(c))
				sepCells = append(sepCells, ":---")
			}
			sb.WriteString("| " + strings.Join(headCells, " | ") + " |\n")
			sb.WriteString("| " + strings.Join(sepCells, " | ") + " |\n")

			for _, row := range blk.Rows {
				var rowCells []string
				for ci, cName := range cols {
					rowCells = append(rowCells, mdFormatMatrixCell(row, cName, ci))
				}
				sb.WriteString("| " + strings.Join(rowCells, " | ") + " |\n")
			}
			sb.WriteString("\n")

		case protocol.BlockStepPlaybook:
			hasSteps := len(blk.Steps) > 0
			hasPitfalls := len(blk.Pitfalls) > 0
			if !hasSteps && !hasPitfalls {
				continue
			}
			pt := strings.TrimSpace(blk.Title)
			if pt == "" {
				if hasSteps {
					pt = "执行步骤"
				} else {
					pt = "避坑指南与常见问题"
				}
			}
			sb.WriteString(fmt.Sprintf("%s ☰ %s\n\n", h2, pt))

			if hasSteps {
				for idx, st := range blk.Steps {
					no := st.No
					if no <= 0 {
						no = idx + 1
					}
					chk := " "
					if checkedSet[no] {
						chk = "x"
					}
					name := strings.TrimSpace(st.Name)
					act := strings.TrimSpace(st.Action)
					if name == "" && act == "" {
						continue
					}
					line := fmt.Sprintf("- [%s] **%d. %s**", chk, no, name)
					if act != "" {
						if name != "" {
							line += "：" + act
						} else {
							line = fmt.Sprintf("- [%s] **%d.** %s", chk, no, act)
						}
					}
					if len(st.Params) > 0 {
						var pTags []string
						for _, p := range st.Params {
							if tp := strings.TrimSpace(p); tp != "" {
								pTags = append(pTags, "`"+tp+"`")
							}
						}
						if len(pTags) > 0 {
							line += " （" + strings.Join(pTags, " · ") + "）"
						}
					}
					sb.WriteString(line + "\n")
				}
				sb.WriteString("\n")
			}

			if hasPitfalls {
				if hasSteps {
					sb.WriteString(fmt.Sprintf("%s 避坑指南与常见问题\n\n", h3))
				}
				for _, pf := range blk.Pitfalls {
					q := strings.TrimSpace(pf.Question)
					a := strings.TrimSpace(pf.Answer)
					if q == "" && a == "" {
						continue
					}
					badge := pitfallBadgeLabel(pf.Level)
					if q != "" && a != "" {
						sb.WriteString(fmt.Sprintf("- **[%s] %s**：%s\n", badge, q, a))
					} else {
						sb.WriteString(fmt.Sprintf("- **[%s]** %s%s\n", badge, q, a))
					}
				}
				sb.WriteString("\n")
			}

		case protocol.BlockSources:
			sources = append(sources, blk.Items...)
		}
	}

	if len(sources) > 0 {
		sb.WriteString(fmt.Sprintf("%s 来源参考\n\n", h2))
		for idx, s := range sources {
			u := strings.TrimSpace(s.URL)
			lbl := strings.TrimSpace(s.Title)
			if lbl == "" {
				lbl = strings.TrimSpace(s.Domain)
			}
			if lbl == "" {
				lbl = mdShortHost(u)
			}
			if u != "" {
				sb.WriteString(fmt.Sprintf("%d. [%s](%s)\n", idx+1, lbl, u))
			} else if lbl != "" {
				sb.WriteString(fmt.Sprintf("%d. %s\n", idx+1, lbl))
			}
		}
		sb.WriteString("\n")
	}

	return strings.TrimSpace(sb.String()) + "\n"
}

// FormatClusterMarkdown renders an entire Intent Cluster (with chronological overview + all chapters
// and troubleshooting sub-branches) as a single clean GFM Markdown document.
func FormatClusterMarkdown(cw ClusterWithNodes) string {
	var sb strings.Builder
	grp := strings.TrimSpace(cw.Cluster.DomainGroup)
	title := strings.TrimSpace(cw.Cluster.Title)
	head := grp
	if title != "" && !strings.EqualFold(grp, title) {
		if head != "" {
			head = grp + " · " + title
		} else {
			head = title
		}
	}
	if head == "" {
		head = "AnchorSeek 意图簇归档"
	}

	sb.WriteString(fmt.Sprintf("# %s\n\n", head))
	sb.WriteString(fmt.Sprintf("> 导出自 AnchorSeek 本地意图库 | 共 %d 条记录 | 导出时间：%s\n\n",
		len(cw.Nodes), time.Now().Format("2006-01-02 15:04")))

	if len(cw.Nodes) == 0 {
		sb.WriteString("_当前意图分类尚无检索条目。_\n")
		return sb.String()
	}

	// Chronological index / quick timeline at top
	sb.WriteString("## 目录与时间脉络\n\n")
	chIdx := 0
	for _, nd := range cw.Nodes {
		isBranch := nd.Role == protocol.RoleBranch || (nd.ParentNodeID != nil && *nd.ParentNodeID != "")
		ts := ""
		if nd.CreatedAtMS > 0 {
			ts = time.UnixMilli(nd.CreatedAtMS).Format("2006-01-02 15:04") + " · "
		}
		nt := strings.TrimSpace(nd.ChapterTitle)
		if nt == "" {
			nt = strings.TrimSpace(nd.RawQuery)
		}
		if isBranch {
			sb.WriteString(fmt.Sprintf("  - ↳ %s**%s**\n", ts, nt))
		} else {
			chIdx++
			sb.WriteString(fmt.Sprintf("- **%02d** · %s**%s**\n", chIdx, ts, nt))
		}
	}
	sb.WriteString("\n")

	nodesOrdered := append([]protocol.NodeRecord{}, cw.Nodes...)
	sortNodesForPlaybook(nodesOrdered)

	chNum := 0
	for _, nd := range nodesOrdered {
		isBranch := nd.Role == protocol.RoleBranch || (nd.ParentNodeID != nil && *nd.ParentNodeID != "")
		displayNode := nd
		if isBranch {
			if !strings.HasPrefix(displayNode.ChapterTitle, "↳") {
				displayNode.ChapterTitle = "↳ " + displayNode.ChapterTitle
			}
		} else {
			chNum++
			displayNode.ChapterTitle = fmt.Sprintf("%02d · %s", chNum, displayNode.ChapterTitle)
		}
		sb.WriteString(FormatNodeMarkdown(grp, title, displayNode, false))
		sb.WriteString("\n")
	}

	return strings.TrimSpace(sb.String()) + "\n"
}
