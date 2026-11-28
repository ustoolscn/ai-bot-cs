package knowledge

import (
	"context"
	"math"
	"sort"
	"strings"
)

// EmbedFunc 用于为给定文本批次计算语义向量。
type EmbedFunc func(ctx context.Context, texts []string) ([][]float32, error)

type semSentence struct {
	heading string
	text    string
	paraEnd bool
}

type semSegment struct {
	protected *structBlock
	sentences []semSentence
}

// SplitDocumentSemantic 基于句子窗 Embedding 余弦距离突变识别话题切换断点，并保留代码块与表格结构。
func SplitDocumentSemantic(ctx context.Context, docName, text string, cfg ChunkConfig, embedFn EmbedFunc) ([]ChunkPiece, error) {
	cfg = NormalizeChunkConfig(cfg)
	if embedFn == nil {
		return SplitDocument(docName, text, cfg), nil
	}

	cleaned := preprocessText(text, cfg.CleanWhitespace)
	if strings.TrimSpace(cleaned) == "" {
		return nil, nil
	}
	docBase := cleanDocTitle(docName)
	blocks := parseStructuralBlocks(cleaned)
	if len(blocks) == 0 {
		return nil, nil
	}

	// 将文档切分为可做语义断点的文本段落区间和必须保持完整的表格/代码区间。
	var segments []semSegment
	var totalSentences int
	for _, blk := range blocks {
		if blk.isTable || blk.isCode {
			copyBlk := blk
			segments = append(segments, semSegment{protected: &copyBlk})
			continue
		}
		sents := extractMergedSentences(combineBreadcrumb(docBase, blk.heading), blk.text)
		if len(sents) == 0 {
			continue
		}
		if len(segments) > 0 && segments[len(segments)-1].protected == nil {
			segments[len(segments)-1].sentences = append(segments[len(segments)-1].sentences, sents...)
		} else {
			segments = append(segments, semSegment{sentences: sents})
		}
		totalSentences += len(sents)
	}

	if totalSentences < 3 {
		pieces := SplitDocument(docName, text, cfg)
		for i := range pieces {
			if cfg.Mode == ChunkModeSemantic {
				pieces[i].Mode = ChunkModeSemantic
			}
		}
		return pieces, nil
	}

	// 对每个句子构造含前后 1 句缓冲的局部上下文窗口文本，批量向量化。
	windowTexts := make([]string, 0, totalSentences)
	type segSliceRef struct {
		segIdx int
		start  int
		count  int
	}
	refs := make([]segSliceRef, 0, len(segments))
	for segIdx, seg := range segments {
		if seg.protected != nil || len(seg.sentences) == 0 {
			continue
		}
		start := len(windowTexts)
		for i := range seg.sentences {
			windowTexts = append(windowTexts, buildSentenceWindow(seg.sentences, i))
		}
		refs = append(refs, segSliceRef{segIdx: segIdx, start: start, count: len(seg.sentences)})
	}

	vectors := make([][]float32, 0, len(windowTexts))
	const batchSize = 32
	for i := 0; i < len(windowTexts); i += batchSize {
		end := min(i+batchSize, len(windowTexts))
		vecs, err := embedFn(ctx, windowTexts[i:end])
		if err != nil {
			return nil, err
		}
		if len(vecs) != end-i {
			return SplitDocument(docName, text, cfg), nil
		}
		vectors = append(vectors, vecs...)
	}

	// 计算所有同区间同章节内相邻句窗之间的余弦距离。
	segDistances := make(map[int][]float64, len(refs))
	var allDistances []float64
	for _, ref := range refs {
		sents := segments[ref.segIdx].sentences
		if len(sents) < 2 {
			continue
		}
		dists := make([]float64, len(sents)-1)
		for i := 0; i < len(sents)-1; i++ {
			if sents[i].heading != sents[i+1].heading {
				dists[i] = 1.0
				continue
			}
			d := cosineDistance32(vectors[ref.start+i], vectors[ref.start+i+1])
			dists[i] = d
			allDistances = append(allDistances, d)
		}
		segDistances[ref.segIdx] = dists
	}

	cutoff := percentileFloat64(allDistances, cfg.SemanticThreshold)
	if cutoff < 0.08 {
		cutoff = 0.08
	}
	minChunkRunes := min(60, max(24, cfg.ChunkSize/6))

	var out []ChunkPiece
	for segIdx, seg := range segments {
		if seg.protected != nil {
			fullHeading := combineBreadcrumb(docBase, seg.protected.heading)
			for _, part := range splitSingleBlock(*seg.protected, cfg.ChunkSize, cfg.ChunkOverlap) {
				out = append(out, ChunkPiece{
					Text:    decorateWithHeading(part, fullHeading, cfg.PrependTitle),
					RawText: part,
					Heading: fullHeading,
					Mode:    ChunkModeSemantic,
				})
			}
			continue
		}

		dists := segDistances[segIdx]
		groupPieces := groupSentencesByBreakpoints(seg.sentences, dists, cutoff, minChunkRunes, cfg)
		out = append(out, groupPieces...)
	}
	return out, nil
}

func extractMergedSentences(heading, body string) []semSentence {
	paras := strings.Split(body, "\n\n")
	var out []semSentence
	for _, para := range paras {
		lines := strings.Split(strings.TrimSpace(para), "\n")
		var paraSents []string
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			for _, s := range splitSentences(line) {
				s = strings.TrimSpace(s)
				if s == "" {
					continue
				}
				if len(paraSents) > 0 && runeLen(s) < 12 {
					paraSents[len(paraSents)-1] += " " + s
				} else if len(paraSents) > 0 && runeLen(paraSents[len(paraSents)-1]) < 12 {
					paraSents[len(paraSents)-1] += " " + s
				} else {
					paraSents = append(paraSents, s)
				}
			}
		}
		for i, s := range paraSents {
			out = append(out, semSentence{
				heading: heading,
				text:    s,
				paraEnd: i == len(paraSents)-1,
			})
		}
	}
	return out
}

func buildSentenceWindow(sents []semSentence, idx int) string {
	var parts []string
	if idx > 0 && sents[idx-1].heading == sents[idx].heading {
		parts = append(parts, sents[idx-1].text)
	}
	parts = append(parts, sents[idx].text)
	if idx+1 < len(sents) && sents[idx+1].heading == sents[idx].heading {
		parts = append(parts, sents[idx+1].text)
	}
	return strings.Join(parts, " ")
}

func groupSentencesByBreakpoints(sents []semSentence, dists []float64, cutoff float64, minChunkRunes int, cfg ChunkConfig) []ChunkPiece {
	type rawChunk struct {
		heading string
		raw     string
	}
	var groups []rawChunk

	var curSents []semSentence
	curRunes := 0
	curHeading := ""

	joinCur := func(items []semSentence) string {
		var b strings.Builder
		for i, it := range items {
			if i > 0 {
				if items[i-1].paraEnd {
					b.WriteString("\n\n")
				} else {
					b.WriteString("\n")
				}
			}
			b.WriteString(it.text)
		}
		return strings.TrimSpace(b.String())
	}

	flush := func(addOverlapForNext bool, nextHeading string) string {
		if len(curSents) == 0 {
			return ""
		}
		joined := joinCur(curSents)
		if joined != "" {
			groups = append(groups, rawChunk{heading: curHeading, raw: joined})
		}
		var overlapTail string
		if addOverlapForNext && cfg.ChunkOverlap > 0 && nextHeading == curHeading {
			overlapTail = extractOverlapTail(joined, cfg.ChunkOverlap)
		}
		curSents = curSents[:0]
		curRunes = 0
		return overlapTail
	}

	for i, s := range sents {
		sLen := runeLen(s.text)
		if len(curSents) > 0 {
			headingChanged := s.heading != curHeading
			dist := 0.0
			if i-1 < len(dists) {
				dist = dists[i-1]
			}
			semanticBreak := (dist >= cutoff && curRunes >= minChunkRunes) || (dist >= 0.45 && curRunes >= 20)
			sizeBreak := curRunes+sLen+2 > cfg.ChunkSize

			if headingChanged {
				flush(false, s.heading)
			} else if semanticBreak || sizeBreak {
				// 仅在达到安全字数上限被迫截断时补充尾部重叠；明确语义话题断点无需引入上一话题尾巴。
				needOverlap := !semanticBreak && sizeBreak
				tail := flush(needOverlap, s.heading)
				if tail != "" && runeLen(tail)+sLen+2 <= cfg.ChunkSize {
					curSents = append(curSents, semSentence{heading: s.heading, text: tail})
					curRunes = runeLen(tail)
				}
			}
		}
		curHeading = s.heading
		if sLen > cfg.ChunkSize {
			// 极端超长单句先做兜底切分
			if len(curSents) > 0 {
				flush(false, s.heading)
			}
			for _, sub := range splitNaturalText(s.text, cfg.ChunkSize, cfg.ChunkOverlap) {
				groups = append(groups, rawChunk{heading: s.heading, raw: sub})
			}
			continue
		}
		curSents = append(curSents, s)
		if curRunes > 0 {
			curRunes += 1 + sLen
		} else {
			curRunes = sLen
		}
	}
	flush(false, "")

	out := make([]ChunkPiece, 0, len(groups))
	for _, g := range groups {
		out = append(out, ChunkPiece{
			Text:    decorateWithHeading(g.raw, g.heading, cfg.PrependTitle),
			RawText: g.raw,
			Heading: g.heading,
			Mode:    ChunkModeSemantic,
		})
	}
	return out
}

func cosineDistance32(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 1.0
	}
	var dot, normA, normB float64
	for i := range a {
		va := float64(a[i])
		vb := float64(b[i])
		dot += va * vb
		normA += va * va
		normB += vb * vb
	}
	if normA <= 1e-12 || normB <= 1e-12 {
		return 1.0
	}
	sim := dot / (math.Sqrt(normA) * math.Sqrt(normB))
	if sim > 1 {
		sim = 1
	} else if sim < -1 {
		sim = -1
	}
	return 1.0 - sim
}

func percentileFloat64(vals []float64, pct int) float64 {
	if len(vals) == 0 {
		return 0
	}
	cp := append([]float64(nil), vals...)
	sort.Float64s(cp)
	pct = clampInt(pct, 0, 100)
	idx := int(math.Round(float64(len(cp)-1) * float64(pct) / 100.0))
	if idx < 0 {
		idx = 0
	}
	if idx >= len(cp) {
		idx = len(cp) - 1
	}
	return cp[idx]
}

// ApplyContextSummary 为切片写入并前置 AI 生成的上下文摘要，提升独立向量检索与跨段指代命中率。
func ApplyContextSummary(piece *ChunkPiece, summary string) {
	if piece == nil {
		return
	}
	clean := cleanSummaryText(summary)
	if clean == "" {
		return
	}
	piece.ContextSummary = clean
	prefix := "【AI 上下文】" + clean + "\n\n"
	if !strings.HasPrefix(piece.Text, "【AI 上下文】") {
		piece.Text = prefix + piece.Text
	}
	if piece.ParentContent != "" && !strings.HasPrefix(piece.ParentContent, "【AI 上下文】") {
		piece.ParentContent = prefix + piece.ParentContent
	}
}

func cleanSummaryText(summary string) string {
	s := strings.ReplaceAll(summary, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}
