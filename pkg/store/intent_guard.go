// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/anchorseek/anchorseek/pkg/protocol"
)

var (
	reExplicitPrefixColon = regexp.MustCompile(`^(?:此为|这是|属于|归入|分类为)\s*([^:：]{2,14}?)(?:意图|分类|领域|类目|方向)?\s*[:：]\s*(.+)$`)
	reExplicitBracket     = regexp.MustCompile(`^(?:【([^】]{2,14})】|\[([^\]]{2,14})\])\s*(.+)$`)

	reCreateVerbCmd    = regexp.MustCompile(`^(?:新建|创建|添加|新增|建立)\s*(?:意图簇|意图分类|意图|分类|课题|目录|文件夹)\s*[:：]?\s*(.+)$`)
	reDirectIntentCmd  = regexp.MustCompile(`^意图\s*[:：]?\s*([^?？!！。，,；;]{2,24})$`)
	rePureThisIsIntent = regexp.MustCompile(`^(?:此为|这是|属于|归入|分类为)\s*([^:：?？!！。，,]{2,16}?)\s*(?:意图簇|意图分类|意图|分类)\s*[:：]?$`)
	rePureBracketOnly  = regexp.MustCompile(`^(?:【([^】?？!！]{2,16})】|\[([^\]?？!！]{2,16})\])$`)
	reTrailingIntent   = regexp.MustCompile(`^([^:：?？!！。，,\s]{2,12}?)意图$`)
)

var nonFolderIntentStems = map[string]bool{
	"搜索": true, "用户": true, "查询": true, "购买": true, "商业": true,
	"真实": true, "恶意": true, "主观": true, "犯罪": true, "战略": true,
	"写作": true, "设计": true, "作者": true, "出题": true, "对话": true,
}

var queryQuestionOrTechCues = []string{
	"如何", "怎么", "什么", "哪些", "哪个", "为什么", "多少", "哪里",
	"对比", "推荐", "教程", "攻略", "步骤", "价格", "费用", "区别", "怎么办", "好不好",
	"识别", "理解", "分类器", "检测", "分析", "预测", "路由", "模型", "算法", "论文", "数据集",
}

// CanonicalizeUserCreatedDomain cleans an explicit user-named category without turning custom
// folder names (e.g. "生活备忘", "日语学习") into "通用实证检索", while still normalizing health aliases.
func CanonicalizeUserCreatedDomain(rawDomain string) string {
	d := strings.TrimSpace(rawDomain)
	for _, suf := range []string{"意图簇", "意图分类", "意图", "分类"} {
		if len([]rune(d)) > len([]rune(suf))+1 && strings.HasSuffix(d, suf) {
			d = strings.TrimSpace(strings.TrimSuffix(d, suf))
		}
	}
	if healthDomainAliases[d] {
		return "个人健康"
	}
	return d
}

func splitUserDomainAndTopic(rawBody string) (string, string) {
	s := strings.Trim(strings.TrimSpace(rawBody), `"'“”‘’`)
	for _, sep := range []string{"/", "·", ">", "|"} {
		if idx := strings.Index(s, sep); idx > 0 {
			left := CanonicalizeUserCreatedDomain(s[:idx])
			right := strings.TrimSpace(s[idx+len(sep):])
			if left != "" {
				if right == "" {
					right = left
				}
				return left, right
			}
		}
	}
	dom := CanonicalizeUserCreatedDomain(s)
	return dom, dom
}

func stripCategoryLabelEcho(s string) string {
	out := strings.TrimSpace(s)
	changed := true
	for changed {
		changed = false
		for _, suf := range []string{"意图簇", "意图分类", "意图", "分类", "问题", "领域", "类目", "方向", "专题", "条目", "目录"} {
			if strings.HasSuffix(out, suf) {
				out = strings.TrimSpace(strings.TrimSuffix(out, suf))
				changed = true
			}
		}
	}
	return out
}

// ParseDirectCreateIntentCommand detects 0-Token local intent-folder creation inputs in the search box,
// such as "意图个人健康", "意图：个人健康", "新建意图 个人健康", "此为个人健康意图", or "此为个人健康意图：个人健康问题",
// while strictly letting actual search questions (e.g. "此为个人健康意图：喉咙有异物感", "意图识别算法有哪些") pass through.
func ParseDirectCreateIntentCommand(rawQuery string) (domainGroup string, clusterTitle string, matched bool) {
	q := strings.Trim(strings.TrimSpace(rawQuery), `"'“”‘’`)
	if q == "" || strings.ContainsAny(q, "?？") {
		return "", "", false
	}

	// 1. Explicit creation verb ("新建意图 个人健康", "创建分类 港美股投研/财报对比")
	if m := reCreateVerbCmd.FindStringSubmatch(q); len(m) == 2 {
		dom, title := splitUserDomainAndTopic(m[1])
		if n := len([]rune(dom)); n >= 2 && n <= 20 {
			return dom, title, true
		}
	}

	// 2. Direct "意图..." shorthand ("意图个人健康", "意图 个人健康", "意图：个人健康")
	if m := reDirectIntentCmd.FindStringSubmatch(q); len(m) == 2 {
		body := strings.TrimSpace(m[1])
		bodyLower := strings.ToLower(body)
		isQuestionOrTech := false
		for _, cue := range queryQuestionOrTechCues {
			if strings.Contains(bodyLower, cue) {
				isQuestionOrTech = true
				break
			}
		}
		if !isQuestionOrTech {
			dom, title := splitUserDomainAndTopic(body)
			if n := len([]rune(dom)); n >= 2 && n <= 18 {
				return dom, title, true
			}
		}
	}

	// 3. Pure category declaration without a concrete question ("此为个人健康意图", "【个人健康】", "个人健康意图")
	if m := rePureThisIsIntent.FindStringSubmatch(q); len(m) == 2 {
		dom := CanonicalizeUserCreatedDomain(m[1])
		if n := len([]rune(dom)); n >= 2 && n <= 18 {
			return dom, dom, true
		}
	}
	if m := rePureBracketOnly.FindStringSubmatch(q); len(m) == 3 {
		rawDom := strings.TrimSpace(m[1])
		if rawDom == "" {
			rawDom = strings.TrimSpace(m[2])
		}
		dom := CanonicalizeUserCreatedDomain(rawDom)
		if n := len([]rune(dom)); n >= 2 && n <= 18 {
			return dom, dom, true
		}
	}
	if m := reTrailingIntent.FindStringSubmatch(q); len(m) == 2 {
		stem := strings.TrimSpace(m[1])
		hasCue := nonFolderIntentStems[stem]
		if !hasCue {
			for _, cue := range queryQuestionOrTechCues {
				if strings.Contains(strings.ToLower(stem), cue) {
					hasCue = true
					break
				}
			}
		}
		if !hasCue {
			dom := CanonicalizeUserCreatedDomain(stem)
			if n := len([]rune(dom)); n >= 2 && n <= 12 {
				return dom, dom, true
			}
		}
	}

	// 4. Category prefix with pure category-label echo ("此为个人健康意图：个人健康问题" / "此为个人健康意图：个人健康")
	if m := reExplicitPrefixColon.FindStringSubmatch(q); len(m) == 3 {
		dom := CanonicalizeUserCreatedDomain(m[1])
		rest := strings.TrimSpace(m[2])
		strippedRest := stripCategoryLabelEcho(rest)
		strippedDom := stripCategoryLabelEcho(dom)
		if dom != "" && (strippedRest == "" || strings.EqualFold(strippedRest, dom) || strings.EqualFold(strippedRest, strippedDom) || strings.EqualFold(CanonicalizeUserCreatedDomain(strippedRest), dom)) {
			return dom, dom, true
		}
	}

	return "", "", false
}

// ParseExplicitIntentPrefix detects explicit user category steering such as:
// "此为个人健康意图：个人健康问题" or "【个人健康】喉咙有异物感"
// returning the canonicalized forced DomainGroup and the unwrapped search query.
func ParseExplicitIntentPrefix(rawQuery string) (forcedDomain string, cleanQuery string) {
	q := strings.TrimSpace(rawQuery)
	if m := reExplicitPrefixColon.FindStringSubmatch(q); len(m) == 3 {
		dom := strings.TrimSpace(m[1])
		rest := strings.TrimSpace(m[2])
		if dom != "" && rest != "" {
			return CanonicalizeDomainGroup(dom, rest, ""), rest
		}
	}
	if m := reExplicitBracket.FindStringSubmatch(q); len(m) == 4 {
		dom := strings.TrimSpace(m[1])
		if dom == "" {
			dom = strings.TrimSpace(m[2])
		}
		rest := strings.TrimSpace(m[3])
		if dom != "" && rest != "" {
			return CanonicalizeDomainGroup(dom, rest, ""), rest
		}
	}
	return "", q
}

var trashDomainNames = map[string]bool{
	"日常检索": true, "杂项": true, "生活": true, "其他": true,
	"未分类": true, "未分类探索": true, "默认": true, "综合": true, "通用": true,
}

var healthDomainAliases = map[string]bool{
	"个人健康": true, "医疗健康": true, "医学健康": true, "健康医疗": true,
	"健康与医疗": true, "医疗与健康": true, "疾病与健康": true, "症状与健康": true,
	"寻医问药": true, "个人健康管理": true, "健康管理": true, "健康咨询": true,
	"临床医学": true, "循证医学": true, "症状自查": true, "日常健康": true,
}

var strongHealthKeywords = []string{
	"个人健康", "喉咙", "咽喉", "咽异感", "异物感", "梅核气", "癔球症",
	"吞咽困难", "吞咽痛", "咽痛", "咽炎", "扁桃体", "耳鼻喉", "消化内科",
	"胃镜", "鼻咽镜", "喉镜", "红旗征", "胃食管反流", "反流", "烧心",
	"发烧", "发热", "咳嗽", "咳痰", "胸闷", "气短", "心悸", "头晕", "头痛",
	"腹痛", "腹泻", "便秘", "皮疹", "过敏", "失眠", "体检", "血压", "血糖",
	"血脂", "尿酸", "甲状腺", "结节", "半月板", "慢性病", "首诊科室", "就医",
	"诊疗手册", "默沙东", "丁香医生", "globus pharyngeus", "dysphagia", "mayo clinic", "msdmanuals",
}

// HasStrongHealthIntent returns true when the query or verdict clearly addresses personal health,
// bodily symptoms, clinical guidelines, or medical checkups.
func HasStrongHealthIntent(rawQuery, summary string) bool {
	lq := strings.ToLower(rawQuery)
	for _, kw := range strongHealthKeywords {
		if strings.Contains(lq, kw) {
			return true
		}
	}
	// Check summary only if query also has mild bodily/symptom cues
	mildCues := []string{"喉", "咽", "痛", "疼", "痒", "肿", "咳", "胃", "肠", "肝", "肾", "肺", "心", "血", "病", "症", "医", "药", "健康", "诊"}
	hasMild := false
	for _, mc := range mildCues {
		if strings.Contains(lq, mc) {
			hasMild = true
			break
		}
	}
	if hasMild && summary != "" {
		ls := strings.ToLower(summary)
		hitCount := 0
		for _, kw := range strongHealthKeywords {
			if strings.Contains(ls, kw) {
				hitCount++
				if hitCount >= 2 {
					return true
				}
			}
		}
	}
	return false
}

// CanonicalizeDomainGroup normalizes synonymous health categories to "个人健康",
// rescues health/symptom queries misclassified by an LLM into unrelated craft/finance/hobby groups,
// and eliminates generic trash-bin group names.
func CanonicalizeDomainGroup(rawDomain, rawQuery, summary string) string {
	d := strings.TrimSpace(rawDomain)
	d = strings.TrimSuffix(d, "意图")
	d = strings.TrimSpace(d)

	if healthDomainAliases[d] {
		return "个人健康"
	}
	if HasStrongHealthIntent(rawQuery, summary) {
		// If LLM left domain blank, trash, or hallucinated a non-health domain (e.g. 微缩模型涂装技法 / 乐高 / 兼职防诈), override to 个人健康!
		if d == "" || trashDomainNames[d] || (!strings.Contains(d, "健康") && !strings.Contains(d, "医") && !strings.Contains(d, "药") && !strings.Contains(d, "疾病")) {
			return "个人健康"
		}
		return "个人健康"
	}
	if d == "" || trashDomainNames[d] {
		return "通用实证检索"
	}
	return d
}

func stripGenericDomainAffixes(d string) string {
	s := strings.ToLower(strings.TrimSpace(d))
	for _, aff := range []string{"个人", "日常", "常见", "通用", "相关", "问题", "领域", "专题", "指南", "攻略"} {
		s = strings.ReplaceAll(s, aff, "")
	}
	return strings.TrimSpace(s)
}

// DomainsAreCompatible verifies that two DomainGroup labels belong to the same substantive domain
// (e.g. "个人健康" vs "个人增收与兼职防诈" -> FALSE because generic prefix "个人" is stripped first!).
func DomainsAreCompatible(candDomain, targetDomain string) bool {
	c1 := CanonicalizeDomainGroup(candDomain, "", "")
	c2 := CanonicalizeDomainGroup(targetDomain, "", "")
	if strings.EqualFold(c1, c2) {
		return true
	}
	s1 := stripGenericDomainAffixes(c1)
	s2 := stripGenericDomainAffixes(c2)
	if s1 == "" || s2 == "" {
		return false
	}
	if s1 == s2 {
		return true
	}
	r1, r2 := []rune(s1), []rune(s2)
	if len(r1) >= 2 && len(r2) >= 2 {
		if strings.Contains(s1, s2) || strings.Contains(s2, s1) {
			return true
		}
	}
	return false
}

var genericStopTokens = map[string]bool{
	"个人": true, "问题": true, "对比": true, "横向": true, "权威": true,
	"来源": true, "信源": true, "循证": true, "官方": true, "方案": true,
	"指南": true, "流程": true, "步骤": true, "管理": true, "共识": true,
	"如何": true, "怎么": true, "为什么": true, "什么": true, "哪些": true,
	"明显": true, "减少": true, "减轻": true, "或者": true, "时候": true,
	"意图": true, "检索": true, "核心": true, "定论": true, "分析": true,
	"使用": true, "方法": true, "技法": true, "技巧": true, "推荐": true,
	"最新": true, "区别": true, "哪个": true, "以及": true, "可以": true,
	"吃饭": true, "健康": true, "作品": true, "主流": true, "品牌": true,
	"专用": true, "基础": true, "关键": true, "口径": true, "实证": true,
}

var cjkFuncChars = "的了和与在是对或及把被让给向从到为以于而但又也都很更最不无没吃有看用做去来上下左右中大小多少"

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r)
}

// ExtractMeaningfulSearchTokens breaks a Chinese/English query or title into high-signal
// domain & entity tokens (2-gram / 3-gram CJK concepts + >=3-char ASCII words), strictly
// excluding generic stop-words so unrelated clusters never false-match on "个人" or "对比".
func ExtractMeaningfulSearchTokens(text string) []string {
	_, cleanText := ParseExplicitIntentPrefix(text)
	lower := strings.ToLower(cleanText)
	seen := make(map[string]bool)
	var out []string

	addTok := func(t string) {
		t = strings.TrimSpace(t)
		if t == "" || genericStopTokens[t] || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}

	// 1. Extract ASCII words (>= 3 chars)
	var asciiBuf strings.Builder
	flushASCII := func() {
		if asciiBuf.Len() >= 3 {
			w := asciiBuf.String()
			if w != "the" && w != "and" && w != "for" && w != "with" && w != "vs" && w != "http" && w != "https" && w != "www" && w != "com" && w != "org" {
				addTok(w)
			}
		}
		asciiBuf.Reset()
	}

	// 2. Extract contiguous CJK phrases and emit non-stopword 2-grams & 3-grams
	var cjkRun []rune
	flushCJK := func() {
		if len(cjkRun) >= 2 {
			// Split further on single high-frequency grammatical particles
			var seg []rune
			emitSeg := func(s []rune) {
				n := len(s)
				if n == 2 || n == 3 || n == 4 {
					addTok(string(s))
				}
				if n >= 3 {
					for i := 0; i <= n-2; i++ {
						bg := string(s[i : i+2])
						addTok(bg)
					}
				}
				if n >= 4 {
					for i := 0; i <= n-3; i++ {
						tg := string(s[i : i+3])
						addTok(tg)
					}
				}
			}
			for _, r := range cjkRun {
				if strings.ContainsRune(cjkFuncChars, r) {
					if len(seg) >= 2 {
						emitSeg(seg)
					}
					seg = seg[:0]
				} else {
					seg = append(seg, r)
				}
			}
			if len(seg) >= 2 {
				emitSeg(seg)
			}
		}
		cjkRun = cjkRun[:0]
	}

	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			flushCJK()
			asciiBuf.WriteRune(r)
		case isCJK(r):
			flushASCII()
			cjkRun = append(cjkRun, r)
		default:
			flushASCII()
			flushCJK()
		}
	}
	flushASCII()
	flushCJK()
	return out
}

// IsCompatibleClusterAttachment enforces both:
// 1. Domain boundary compatibility (rejecting cross-domain LLM cluster_id hallucinations), AND
// 2. Topic cohesion within the same domain (keeping distinct sub-topics like "糖醋排骨" vs "水煮肉片"
//    as separate sibling clusters while merging follow-ups like "喉咙有异物感" + "吃咽喉糖异物感减少").
func IsCompatibleClusterAttachment(
	cand protocol.ClusterRecord,
	candNodes []protocol.NodeRecord,
	targetDomain string,
	targetClusterTitle string,
	rawQuery string,
) bool {
	if !DomainsAreCompatible(cand.DomainGroup, targetDomain) {
		return false
	}

	t1 := strings.ToLower(strings.TrimSpace(cand.Title))
	t2 := strings.ToLower(strings.TrimSpace(targetClusterTitle))
	if t1 != "" && t2 != "" && (t1 == t2 || strings.Contains(t1, t2) || strings.Contains(t2, t1)) {
		return true
	}

	// Build candidate cluster's topical corpus (excluding the shared DomainGroup label itself!)
	var corpus strings.Builder
	corpus.WriteString(strings.ToLower(cand.Title))
	for _, e := range cand.Entities {
		corpus.WriteString(" ")
		corpus.WriteString(strings.ToLower(e.Name))
		corpus.WriteString(" ")
		corpus.WriteString(strings.ToLower(e.Memo))
	}
	for _, p := range cand.PainPoints {
		corpus.WriteString(" ")
		corpus.WriteString(strings.ToLower(p))
	}
	for _, nd := range candNodes {
		corpus.WriteString(" ")
		corpus.WriteString(strings.ToLower(nd.RawQuery))
		corpus.WriteString(" ")
		corpus.WriteString(strings.ToLower(nd.ChapterTitle))
	}
	candBlob := corpus.String()
	domLower := strings.ToLower(cand.DomainGroup + " " + targetDomain)

	queryTokens := ExtractMeaningfulSearchTokens(rawQuery + " " + targetClusterTitle)
	for _, tok := range queryTokens {
		// Do not count tokens that merely repeat the top-level DomainGroup name (e.g. "菜谱", "健康", "涂装")
		if strings.Contains(domLower, tok) {
			continue
		}
		if strings.Contains(candBlob, tok) {
			return true
		}
	}
	return false
}

// IsGenericMetaTableTitle detects generic comparison-table headers like "权威循证来源对比" or
// "权威信源对..." that hide the user's actual question when misused as a sidebar chapter title.
func IsGenericMetaTableTitle(title string) bool {
	t := strings.TrimSpace(title)
	if t == "" {
		return true
	}
	genericPrefixes := []string{
		"权威循证来源", "权威信源", "循证来源对比", "信源对比", "来源对比",
		"主流方案横向对比", "方案与费用横向对比", "方案横向对比", "横向对比", "核心定论",
	}
	for _, gp := range genericPrefixes {
		if strings.HasPrefix(t, gp) || t == gp {
			return true
		}
	}
	return false
}

// ChooseCleanChapterTitle selects a concise, human-meaningful sidebar chapter title rather than
// letting generic comparison-matrix headers ("权威循证来源对比") overwrite the user's topic.
func ChooseCleanChapterTitle(
	rawQuery string,
	delta *protocol.NDJSONBlock,
	visualBlocks []protocol.NDJSONBlock,
	role string,
) string {
	_, cleanQ := ParseExplicitIntentPrefix(rawQuery)
	if cleanQ == "" {
		cleanQ = strings.TrimSpace(rawQuery)
	}
	if role == protocol.RoleBranch {
		if strings.HasPrefix(cleanQ, "排障") {
			return truncateRunes(cleanQ, 32)
		}
		if delta != nil && strings.TrimSpace(delta.ChapterTitle) != "" && !IsGenericMetaTableTitle(delta.ChapterTitle) {
			ct := strings.TrimSpace(delta.ChapterTitle)
			if !strings.HasPrefix(ct, "排障") {
				ct = "排障：" + ct
			}
			return truncateRunes(ct, 32)
		}
		return "排障：" + truncateRunes(cleanQ, 28)
	}

	if delta != nil {
		ct := strings.TrimSpace(delta.ChapterTitle)
		if ct != "" && !IsGenericMetaTableTitle(ct) {
			return truncateRunes(ct, 34)
		}
	}

	// Prefer a step_playbook title if descriptive, otherwise use the user's clean query
	for _, b := range visualBlocks {
		if b.Block == protocol.BlockStepPlaybook && strings.TrimSpace(b.Title) != "" && !IsGenericMetaTableTitle(b.Title) {
			return truncateRunes(strings.TrimSpace(b.Title), 34)
		}
	}
	return truncateRunes(cleanQ, 34)
}
