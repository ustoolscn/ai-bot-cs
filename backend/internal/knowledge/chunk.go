package knowledge

import (
	"encoding/json"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

const (
	ChunkModeSmart       = "smart"
	ChunkModeSemantic    = "semantic"
	ChunkModeParentChild = "parent_child"
	ChunkModeCustom      = "custom"
)

// ChunkConfig 控制单个知识库的文档切分策略。
type ChunkConfig struct {
	Mode                string   `json:"mode"`
	ChunkSize           int      `json:"chunkSize"`
	ChunkOverlap        int      `json:"chunkOverlap"`
	ParentSize          int      `json:"parentSize"`
	ChildSize           int      `json:"childSize"`
	ChildOverlap        int      `json:"childOverlap"`
	SemanticThreshold   int      `json:"semanticThreshold"`
	Separators          []string `json:"separators"`
	PrependTitle        bool     `json:"prependTitle"`
	CleanWhitespace     bool     `json:"cleanWhitespace"`
	ContextualEnrich    bool     `json:"contextualEnrich"`
	ContextualProfileID string   `json:"contextualProfileId,omitempty"`
}

// ChunkPiece 表示切分后的一段知识切片及其上下文元数据。
type ChunkPiece struct {
	Text           string `json:"content"`
	RawText        string `json:"-"`
	Heading        string `json:"heading"`
	ParentContent  string `json:"parentContent,omitempty"`
	ParentIndex    int    `json:"parentIndex,omitempty"`
	Mode           string `json:"mode"`
	ContextSummary string `json:"contextSummary,omitempty"`
}

// DefaultChunkConfig 返回推荐的默认智能结构切片配置。
func DefaultChunkConfig() ChunkConfig {
	return ChunkConfig{
		Mode:              ChunkModeSmart,
		ChunkSize:         600,
		ChunkOverlap:      80,
		ParentSize:        1200,
		ChildSize:         240,
		ChildOverlap:      30,
		SemanticThreshold: 85,
		Separators:        []string{"\n\n", "\n"},
		PrependTitle:      true,
		CleanWhitespace:   true,
		ContextualEnrich:  false,
	}
}

type chunkConfigPatch struct {
	Mode                *string   `json:"mode"`
	ChunkSize           *int      `json:"chunkSize"`
	ChunkOverlap        *int      `json:"chunkOverlap"`
	ParentSize          *int      `json:"parentSize"`
	ChildSize           *int      `json:"childSize"`
	ChildOverlap        *int      `json:"childOverlap"`
	SemanticThreshold   *int      `json:"semanticThreshold"`
	Separators          *[]string `json:"separators"`
	PrependTitle        *bool     `json:"prependTitle"`
	CleanWhitespace     *bool     `json:"cleanWhitespace"`
	ContextualEnrich    *bool     `json:"contextualEnrich"`
	ContextualProfileID *string   `json:"contextualProfileId"`
}

// ParseChunkConfig 从数据库 JSONB 解析切片配置，并确保缺省开关默认为 true 且允许显式 false。
func ParseChunkConfig(raw []byte) ChunkConfig {
	cfg := DefaultChunkConfig()
	if len(strings.TrimSpace(string(raw))) == 0 {
		return NormalizeChunkConfig(cfg)
	}
	var patch chunkConfigPatch
	if err := json.Unmarshal(raw, &patch); err != nil {
		return NormalizeChunkConfig(cfg)
	}
	if patch.Mode != nil {
		cfg.Mode = *patch.Mode
	}
	if patch.ChunkSize != nil {
		cfg.ChunkSize = *patch.ChunkSize
	}
	if patch.ChunkOverlap != nil {
		cfg.ChunkOverlap = *patch.ChunkOverlap
	}
	if patch.ParentSize != nil {
		cfg.ParentSize = *patch.ParentSize
	}
	if patch.ChildSize != nil {
		cfg.ChildSize = *patch.ChildSize
	}
	if patch.ChildOverlap != nil {
		cfg.ChildOverlap = *patch.ChildOverlap
	}
	if patch.SemanticThreshold != nil {
		cfg.SemanticThreshold = *patch.SemanticThreshold
	}
	if patch.Separators != nil {
		cfg.Separators = *patch.Separators
	}
	if patch.PrependTitle != nil {
		cfg.PrependTitle = *patch.PrependTitle
	}
	if patch.CleanWhitespace != nil {
		cfg.CleanWhitespace = *patch.CleanWhitespace
	}
	if patch.ContextualEnrich != nil {
		cfg.ContextualEnrich = *patch.ContextualEnrich
	}
	if patch.ContextualProfileID != nil {
		cfg.ContextualProfileID = strings.TrimSpace(*patch.ContextualProfileID)
	}
	return NormalizeChunkConfig(cfg)
}

// NormalizeChunkConfig 约束所有切片参数在安全合理范围内。
func NormalizeChunkConfig(in ChunkConfig) ChunkConfig {
	def := DefaultChunkConfig()
	out := in
	switch strings.TrimSpace(out.Mode) {
	case ChunkModeParentChild, ChunkModeCustom, ChunkModeSmart, ChunkModeSemantic:
		out.Mode = strings.TrimSpace(out.Mode)
	default:
		out.Mode = def.Mode
	}
	if out.ChunkSize <= 0 {
		out.ChunkSize = def.ChunkSize
	}
	out.ChunkSize = clampInt(out.ChunkSize, 100, 4000)
	if out.ChunkOverlap < 0 {
		out.ChunkOverlap = 0
	}
	if out.ChunkOverlap > out.ChunkSize/2 {
		out.ChunkOverlap = out.ChunkSize / 2
	}

	if out.ParentSize <= 0 {
		out.ParentSize = def.ParentSize
	}
	out.ParentSize = clampInt(out.ParentSize, 300, 4000)
	if out.ChildSize <= 0 {
		out.ChildSize = def.ChildSize
	}
	out.ChildSize = clampInt(out.ChildSize, 80, min(1000, out.ParentSize))
	if out.ChildOverlap < 0 {
		out.ChildOverlap = 0
	}
	if out.ChildOverlap > out.ChildSize/2 {
		out.ChildOverlap = out.ChildSize / 2
	}
	if out.SemanticThreshold <= 0 {
		out.SemanticThreshold = def.SemanticThreshold
	}
	out.SemanticThreshold = clampInt(out.SemanticThreshold, 50, 98)
	out.ContextualProfileID = strings.TrimSpace(out.ContextualProfileID)

	if len(out.Separators) == 0 {
		out.Separators = append([]string(nil), def.Separators...)
	} else {
		cleaned := make([]string, 0, len(out.Separators))
		for _, s := range out.Separators {
			if s != "" {
				cleaned = append(cleaned, s)
			}
		}
		if len(cleaned) == 0 {
			cleaned = append([]string(nil), def.Separators...)
		}
		out.Separators = cleaned
	}
	return out
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Chunk 保留旧的按字符滑动窗口接口，兼容现有测试与调用方。
func Chunk(text string, size, overlap int) []string {
	r := []rune(text)
	if size <= 0 || len(r) == 0 {
		return nil
	}
	if overlap < 0 {
		overlap = 0
	}
	if overlap >= size {
		overlap = size / 4
	}
	var out []string
	for start := 0; start < len(r); {
		end := start + size
		if end > len(r) {
			end = len(r)
		}
		out = append(out, string(r[start:end]))
		if end == len(r) {
			break
		}
		start = end - overlap
	}
	return out
}

type structBlock struct {
	heading string
	text    string
	isTable bool
	isCode  bool
}

var (
	reMDHeading = regexp.MustCompile(`^(#{1,6})\s+(.+?)\s*#*$`)
	reCNChapter = regexp.MustCompile(`^(第[零一二三四五六七八九十百千万0-9]+[章节条]|[一二三四五六七八九十]+[、.])\s*(.+)$`)
	reFence     = regexp.MustCompile("^\\s*(`{3,}|~{3,})")
	reMultiNL   = regexp.MustCompile(`\n{3,}`)
)

// SplitDocument 根据策略对文档进行递归自然边界切分，并支持章节注入、表格表头保护与父子分段。
func SplitDocument(docName, text string, cfg ChunkConfig) []ChunkPiece {
	cfg = NormalizeChunkConfig(cfg)
	cleaned := preprocessText(text, cfg.CleanWhitespace)
	if strings.TrimSpace(cleaned) == "" {
		return nil
	}

	docBase := cleanDocTitle(docName)

	if cfg.Mode == ChunkModeCustom {
		return splitCustomMode(docBase, cleaned, cfg)
	}

	blocks := parseStructuralBlocks(cleaned)
	if len(blocks) == 0 {
		return nil
	}

	if cfg.Mode == ChunkModeParentChild {
		return splitParentChild(docBase, blocks, cfg)
	}
	return splitSmartBlocks(docBase, blocks, cfg)
}

func cleanDocTitle(name string) string {
	base := strings.TrimSpace(filepath.Base(name))
	if base == "" || base == "." || base == "/" {
		return ""
	}
	ext := filepath.Ext(base)
	if ext != "" && len(ext) < len(base) {
		base = strings.TrimSuffix(base, ext)
	}
	return strings.TrimSpace(base)
}

func preprocessText(text string, cleanWS bool) string {
	text = strings.ReplaceAll(text, "\ufeff", "")
	text = strings.ReplaceAll(text, "\u200b", "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if !cleanWS {
		return strings.TrimSpace(text)
	}
	lines := strings.Split(text, "\n")
	out := make([]string, 0, len(lines))
	inCode := false
	for _, rawLine := range lines {
		if reFence.MatchString(rawLine) {
			inCode = !inCode
			out = append(out, strings.TrimRight(rawLine, " \t"))
			continue
		}
		if inCode {
			out = append(out, strings.TrimRight(rawLine, " \t"))
			continue
		}
		line := strings.TrimRight(rawLine, " \t")
		// 压缩正文中的制表符与连续冗余空格，但保留 Markdown 表格与列表结构
		trimmed := strings.TrimLeft(line, " ")
		indent := len(line) - len(trimmed)
		if !strings.HasPrefix(trimmed, "|") {
			trimmed = strings.ReplaceAll(trimmed, "\t", " ")
			for strings.Contains(trimmed, "   ") {
				trimmed = strings.ReplaceAll(trimmed, "   ", "  ")
			}
		}
		if indent > 0 && indent <= 4 {
			line = strings.Repeat(" ", indent) + trimmed
		} else {
			line = trimmed
		}
		out = append(out, line)
	}
	joined := strings.Join(out, "\n")
	joined = reMultiNL.ReplaceAllString(joined, "\n\n")
	return strings.TrimSpace(joined)
}

type headingItem struct {
	level int
	title string
}

func formatBreadcrumbs(docBase string, stack []headingItem) string {
	parts := make([]string, 0, len(stack)+1)
	if docBase != "" {
		parts = append(parts, docBase)
	}
	for _, h := range stack {
		if h.title != "" && (len(parts) == 0 || parts[len(parts)-1] != h.title) {
			parts = append(parts, h.title)
		}
	}
	return strings.Join(parts, " > ")
}

func parseStructuralBlocks(text string) []structBlock {
	lines := strings.Split(text, "\n")
	var stack []headingItem
	var blocks []structBlock
	var paraLines []string

	flushPara := func() {
		body := strings.TrimSpace(strings.Join(paraLines, "\n"))
		paraLines = paraLines[:0]
		if body == "" {
			return
		}
		blocks = append(blocks, structBlock{
			heading: formatBreadcrumbs("", stack),
			text:    body,
		})
	}

	for i := 0; i < len(lines); {
		line := lines[i]
		trimmed := strings.TrimSpace(line)

		// 1. 围栏代码块作为整体保护块
		if m := reFence.FindStringSubmatch(line); m != nil {
			flushPara()
			fenceChar := string([]rune(m[1])[0])
			var codeLines []string
			codeLines = append(codeLines, line)
			i++
			for i < len(lines) {
				codeLines = append(codeLines, lines[i])
				if strings.HasPrefix(strings.TrimSpace(lines[i]), strings.Repeat(fenceChar, 3)) {
					i++
					break
				}
				i++
			}
			blocks = append(blocks, structBlock{
				heading: formatBreadcrumbs("", stack),
				text:    strings.Join(codeLines, "\n"),
				isCode:  true,
			})
			continue
		}

		// 2. Markdown 标题更新章节栈
		if m := reMDHeading.FindStringSubmatch(trimmed); m != nil {
			flushPara()
			level := len(m[1])
			title := strings.TrimSpace(m[2])
			for len(stack) > 0 && stack[len(stack)-1].level >= level {
				stack = stack[:len(stack)-1]
			}
			stack = append(stack, headingItem{level: level, title: title})
			i++
			continue
		}

		// 3. 中文章节短行（如 "第一章 xxx"、"一、xxx"）
		if runeLen(trimmed) <= 42 && !strings.HasSuffix(trimmed, "。") && !strings.HasSuffix(trimmed, ".") {
			if m := reCNChapter.FindStringSubmatch(trimmed); m != nil {
				flushPara()
				level := 2
				if strings.HasPrefix(m[1], "第") && strings.Contains(m[1], "章") {
					level = 1
				}
				for len(stack) > 0 && stack[len(stack)-1].level >= level {
					stack = stack[:len(stack)-1]
				}
				stack = append(stack, headingItem{level: level, title: trimmed})
				i++
				continue
			}
		}

		// 4. Markdown 表格（连续 | 开头且至少含分隔行 ---）
		if isTableLine(trimmed) && i+1 < len(lines) && isTableDivider(strings.TrimSpace(lines[i+1])) {
			flushPara()
			var tbl []string
			for i < len(lines) && isTableLine(strings.TrimSpace(lines[i])) {
				tbl = append(tbl, lines[i])
				i++
			}
			blocks = append(blocks, structBlock{
				heading: formatBreadcrumbs("", stack),
				text:    strings.Join(tbl, "\n"),
				isTable: true,
			})
			continue
		}

		// 5. 空行分段
		if trimmed == "" {
			flushPara()
			i++
			continue
		}

		paraLines = append(paraLines, line)
		i++
	}
	flushPara()
	return blocks
}

func isTableLine(trimmed string) bool {
	return strings.HasPrefix(trimmed, "|") && strings.Count(trimmed, "|") >= 2
}

func isTableDivider(trimmed string) bool {
	if !isTableLine(trimmed) {
		return false
	}
	return strings.Contains(trimmed, "---")
}

func combineBreadcrumb(docBase, secHeading string) string {
	switch {
	case docBase != "" && secHeading != "":
		return docBase + " > " + secHeading
	case secHeading != "":
		return secHeading
	default:
		return docBase
	}
}

func decorateWithHeading(body, heading string, prepend bool) string {
	body = strings.TrimSpace(body)
	if !prepend || heading == "" {
		return body
	}
	return "【" + heading + "】\n" + body
}

func splitSmartBlocks(docBase string, blocks []structBlock, cfg ChunkConfig) []ChunkPiece {
	// 按相同章节分组聚合段落，跨章节时自然断开避免知识串台
	type groupedPiece struct {
		heading string
		raw     string
	}
	var rawChunks []groupedPiece

	var curHeading string
	var curBuf []string
	curLen := 0

	flushCur := func() {
		if len(curBuf) == 0 {
			return
		}
		joined := strings.TrimSpace(strings.Join(curBuf, "\n\n"))
		if joined != "" {
			rawChunks = append(rawChunks, groupedPiece{heading: curHeading, raw: joined})
		}
		curBuf = curBuf[:0]
		curLen = 0
	}

	for _, blk := range blocks {
		fullHeading := combineBreadcrumb(docBase, blk.heading)
		parts := splitSingleBlock(blk, cfg.ChunkSize, cfg.ChunkOverlap)

		// 更换章节时先结算上一章节，保证切片聚焦单一主题
		if len(curBuf) > 0 && fullHeading != curHeading {
			flushCur()
		}
		curHeading = fullHeading

		for _, part := range parts {
			pLen := runeLen(part)
			if pLen == 0 {
				continue
			}
			// 如果加上这一段仍不超过目标大小，则合并进同一段落块，避免碎块过多
			if curLen > 0 && curLen+pLen+2 <= cfg.ChunkSize {
				curBuf = append(curBuf, part)
				curLen += pLen + 2
				continue
			}
			if curLen > 0 {
				overlapTail := extractOverlapTail(strings.Join(curBuf, "\n\n"), cfg.ChunkOverlap)
				flushCur()
				if overlapTail != "" && !blk.isTable && !blk.isCode && runeLen(overlapTail)+pLen+2 <= cfg.ChunkSize {
					curBuf = append(curBuf, overlapTail, part)
					curLen = runeLen(overlapTail) + pLen + 2
					continue
				}
			}
			curBuf = append(curBuf, part)
			curLen = pLen
		}
	}
	flushCur()

	out := make([]ChunkPiece, 0, len(rawChunks))
	for _, rc := range rawChunks {
		out = append(out, ChunkPiece{
			Text:    decorateWithHeading(rc.raw, rc.heading, cfg.PrependTitle),
			RawText: rc.raw,
			Heading: rc.heading,
			Mode:    ChunkModeSmart,
		})
	}
	return out
}

func splitParentChild(docBase string, blocks []structBlock, cfg ChunkConfig) []ChunkPiece {
	// 第一层：切出完整的父块
	parentCfg := cfg
	parentCfg.Mode = ChunkModeSmart
	parentCfg.ChunkSize = cfg.ParentSize
	parentCfg.ChunkOverlap = 0
	parents := splitSmartBlocks(docBase, blocks, parentCfg)
	if len(parents) == 0 {
		return nil
	}

	out := make([]ChunkPiece, 0, len(parents)*2)
	for pIdx, parent := range parents {
		parentFull := parent.Text
		childParts := splitNaturalText(parent.RawText, cfg.ChildSize, cfg.ChildOverlap)
		if len(childParts) == 0 {
			childParts = []string{parent.RawText}
		}
		for _, childRaw := range childParts {
			childRaw = strings.TrimSpace(childRaw)
			if childRaw == "" {
				continue
			}
			out = append(out, ChunkPiece{
				Text:          decorateWithHeading(childRaw, parent.Heading, cfg.PrependTitle),
				RawText:       childRaw,
				Heading:       parent.Heading,
				ParentContent: parentFull,
				ParentIndex:   pIdx,
				Mode:          ChunkModeParentChild,
			})
		}
	}
	return out
}

func splitCustomMode(docBase, text string, cfg ChunkConfig) []ChunkPiece {
	seps := make([]string, 0, len(cfg.Separators))
	for _, s := range cfg.Separators {
		decoded := strings.ReplaceAll(s, `\n`, "\n")
		decoded = strings.ReplaceAll(decoded, `\t`, "\t")
		if decoded != "" {
			seps = append(seps, decoded)
		}
	}
	if len(seps) == 0 {
		seps = []string{"\n\n", "\n"}
	}
	// 自定义模式下，显式分隔符应当优先强制断开每个段落，仅对仍超长的段落递归再切
	primary := seps[0]
	rest := seps[1:]
	var rawSections []string
	if strings.Contains(text, primary) {
		rawSections = strings.Split(text, primary)
	} else {
		rawSections = []string{text}
	}
	var parts []string
	for _, sec := range rawSections {
		sec = strings.TrimSpace(sec)
		if sec == "" {
			continue
		}
		if runeLen(sec) <= cfg.ChunkSize {
			parts = append(parts, sec)
		} else if len(rest) > 0 {
			parts = append(parts, recursiveSplitBySeparators(sec, rest, cfg.ChunkSize, cfg.ChunkOverlap)...)
		} else {
			parts = append(parts, splitNaturalText(sec, cfg.ChunkSize, cfg.ChunkOverlap)...)
		}
	}
	out := make([]ChunkPiece, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		out = append(out, ChunkPiece{
			Text:    decorateWithHeading(p, docBase, cfg.PrependTitle),
			RawText: p,
			Heading: docBase,
			Mode:    ChunkModeCustom,
		})
	}
	return out
}

func splitSingleBlock(blk structBlock, size, overlap int) []string {
	if runeLen(blk.text) <= size {
		return []string{blk.text}
	}
	if blk.isTable {
		return splitMarkdownTable(blk.text, size)
	}
	if blk.isCode {
		return splitCodeFence(blk.text, size)
	}
	return splitNaturalText(blk.text, size, overlap)
}

func splitMarkdownTable(table string, maxSize int) []string {
	lines := strings.Split(table, "\n")
	if len(lines) <= 3 {
		return []string{table}
	}
	header := strings.Join(lines[:2], "\n")
	headerLen := runeLen(header) + 1
	var chunks []string
	cur := []string{lines[0], lines[1]}
	curLen := headerLen

	for i := 2; i < len(lines); i++ {
		lineLen := runeLen(lines[i]) + 1
		if len(cur) > 2 && curLen+lineLen > maxSize {
			chunks = append(chunks, strings.Join(cur, "\n"))
			cur = []string{lines[0], lines[1], lines[i]}
			curLen = headerLen + lineLen
		} else {
			cur = append(cur, lines[i])
			curLen += lineLen
		}
	}
	if len(cur) > 2 {
		chunks = append(chunks, strings.Join(cur, "\n"))
	}
	return chunks
}

func splitCodeFence(code string, maxSize int) []string {
	lines := strings.Split(code, "\n")
	if len(lines) <= 2 || runeLen(code) <= maxSize {
		return []string{code}
	}
	openFence := lines[0]
	closeFence := lines[len(lines)-1]
	inner := lines[1 : len(lines)-1]
	fenceLen := runeLen(openFence) + runeLen(closeFence) + 2

	var chunks []string
	var cur []string
	curLen := fenceLen
	for _, ln := range inner {
		lLen := runeLen(ln) + 1
		if len(cur) > 0 && curLen+lLen > maxSize {
			chunks = append(chunks, openFence+"\n"+strings.Join(cur, "\n")+"\n"+closeFence)
			cur = []string{ln}
			curLen = fenceLen + lLen
		} else {
			cur = append(cur, ln)
			curLen += lLen
		}
	}
	if len(cur) > 0 {
		chunks = append(chunks, openFence+"\n"+strings.Join(cur, "\n")+"\n"+closeFence)
	}
	return chunks
}

// splitNaturalText 按 段落 -> 行 -> 完整句子 -> 分句 -> 字符 逐级递归切分，保护完整句子。
func splitNaturalText(text string, size, overlap int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if runeLen(text) <= size {
		return []string{text}
	}

	units := splitIntoUnits(text)
	return packUnits(units, size, overlap)
}

func recursiveSplitBySeparators(text string, seps []string, size, overlap int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if runeLen(text) <= size {
		return []string{text}
	}
	for idx, sep := range seps {
		if !strings.Contains(text, sep) {
			continue
		}
		rawParts := strings.Split(text, sep)
		var units []string
		for _, p := range rawParts {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if runeLen(p) > size {
				if idx+1 < len(seps) {
					units = append(units, recursiveSplitBySeparators(p, seps[idx+1:], size, overlap)...)
				} else {
					units = append(units, splitIntoUnits(p)...)
				}
			} else {
				units = append(units, p)
			}
		}
		return packUnits(units, size, overlap)
	}
	return splitNaturalText(text, size, overlap)
}

func splitIntoUnits(text string) []string {
	// 先按换行拆，再把过长段落拆成完整句子
	paragraphs := strings.Split(text, "\n\n")
	var units []string
	for pIdx, para := range paragraphs {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		lines := strings.Split(para, "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			sents := splitSentences(line)
			units = append(units, sents...)
		}
		if pIdx+1 < len(paragraphs) && len(units) > 0 {
			// 在自然段末尾加换行提示，方便后续聚合保留段落换行
			units[len(units)-1] += "\n"
		}
	}
	return units
}

// splitSentences 按中文/英文完整句子断点分割，保留末尾标点，不切断 3.14 或 URL。
func splitSentences(line string) []string {
	r := []rune(line)
	if len(r) == 0 {
		return nil
	}
	var out []string
	start := 0
	for i := 0; i < len(r); i++ {
		ch := r[i]
		isBoundary := false
		switch ch {
		case '。', '！', '？', '；':
			// 连带吸收紧随其后的右引号/右括号
			for i+1 < len(r) && isClosingPunct(r[i+1]) {
				i++
			}
			isBoundary = true
		case '.', '!', '?', ';':
			// 英文句号：不能是小数点（左右都是数字）或缩写/网址连写（后面非空白且非结尾）
			prevDigit := i > 0 && unicode.IsDigit(r[i-1])
			nextDigit := i+1 < len(r) && unicode.IsDigit(r[i+1])
			atEnd := i+1 == len(r)
			nextSpaceOrEnd := atEnd || unicode.IsSpace(r[i+1]) || isClosingPunct(r[i+1])
			if !(prevDigit && nextDigit) && nextSpaceOrEnd {
				for i+1 < len(r) && isClosingPunct(r[i+1]) {
					i++
				}
				isBoundary = true
			}
		}
		if isBoundary {
			seg := strings.TrimSpace(string(r[start : i+1]))
			if seg != "" {
				out = append(out, seg)
			}
			start = i + 1
		}
	}
	if start < len(r) {
		if tail := strings.TrimSpace(string(r[start:])); tail != "" {
			out = append(out, tail)
		}
	}
	if len(out) == 0 {
		return []string{line}
	}
	return out
}

func isClosingPunct(r rune) bool {
	switch r {
	case '”', '’', '」', '』', '）', '】', '"', '\'', ')', ']':
		return true
	}
	return false
}

func splitOversizedSentence(sent string, size int) []string {
	sent = strings.TrimSpace(sent)
	if runeLen(sent) <= size {
		return []string{sent}
	}
	// 先按逗号/顿号切，不够再按空格，最后才硬切
	r := []rune(sent)
	var parts []string
	start := 0
	lastSoft := -1
	for i := 0; i < len(r); i++ {
		if r[i] == '，' || r[i] == '、' || r[i] == ',' || unicode.IsSpace(r[i]) {
			lastSoft = i
		}
		if i-start+1 >= size {
			cut := i + 1
			if lastSoft > start {
				cut = lastSoft + 1
			}
			seg := strings.TrimSpace(string(r[start:cut]))
			if seg != "" {
				parts = append(parts, seg)
			}
			start = cut
			lastSoft = -1
		}
	}
	if start < len(r) {
		if tail := strings.TrimSpace(string(r[start:])); tail != "" {
			parts = append(parts, tail)
		}
	}
	return parts
}

func packUnits(units []string, size, overlap int) []string {
	// 先拆开任何单条就超长的句子
	flat := make([]string, 0, len(units))
	for _, u := range units {
		if runeLen(strings.TrimSpace(u)) > size {
			flat = append(flat, splitOversizedSentence(u, size)...)
		} else if strings.TrimSpace(u) != "" {
			flat = append(flat, u)
		}
	}
	if len(flat) == 0 {
		return nil
	}

	var chunks []string
	var cur []string
	curLen := 0

	joinCur := func(items []string) string {
		var b strings.Builder
		for idx, it := range items {
			hasNL := strings.HasSuffix(it, "\n")
			clean := strings.TrimRight(it, "\n")
			if idx > 0 {
				if strings.HasSuffix(items[idx-1], "\n") {
					b.WriteString("\n\n")
				} else {
					b.WriteByte(' ')
				}
			}
			b.WriteString(clean)
			_ = hasNL
		}
		return strings.TrimSpace(b.String())
	}

	for _, u := range flat {
		uLen := runeLen(u)
		if curLen > 0 && curLen+uLen+1 > size {
			chunks = append(chunks, joinCur(cur))
			// 取末尾不超过 overlap 的完整句子作为下一块前置重叠上下文
			var next []string
			nextLen := 0
			if overlap > 0 {
				for k := len(cur) - 1; k >= 0; k-- {
					kl := runeLen(cur[k])
					if nextLen+kl > overlap || nextLen+kl+uLen+1 > size {
						break
					}
					next = append([]string{cur[k]}, next...)
					nextLen += kl + 1
				}
			}
			cur = append(next, u)
			curLen = nextLen + uLen
			continue
		}
		cur = append(cur, u)
		curLen += uLen + 1
	}
	if len(cur) > 0 {
		chunks = append(chunks, joinCur(cur))
	}
	return chunks
}

func extractOverlapTail(text string, overlap int) string {
	if overlap <= 0 {
		return ""
	}
	units := splitIntoUnits(text)
	if len(units) == 0 {
		return ""
	}
	var chosen []string
	total := 0
	for i := len(units) - 1; i >= 0; i-- {
		s := strings.TrimSpace(units[i])
		l := runeLen(s)
		if total+l > overlap {
			break
		}
		chosen = append([]string{s}, chosen...)
		total += l + 1
	}
	return strings.Join(chosen, " ")
}

func runeLen(s string) int {
	return len([]rune(s))
}
