package app

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	baseReplyThreshold           = 0.50
	weightMentionsBot            = 0.40
	weightQuoteBot               = 0.20
	weightMentionsOtherBot       = -0.45
	weightLeadingStructuredOther = -0.38
	weightLeadingPlainOther      = -0.32
	weightInlineOtherMention     = -0.25
	weightQuoteOtherMember       = -0.18
	weightQuoteStaff             = -0.12
	weightMentionsAll            = -0.15
	minNegativeWeightDelta       = -0.50
)

var qqMentionTagRe = regexp.MustCompile(`<@!?([^!<>[:space:]]+)>`)

// Common programming annotations / CSS at-rules that must not be mistaken for plain-text @mentions.
var nonMentionAtKeywords = map[string]bool{
	"import": true, "media": true, "keyframes": true, "layer": true, "tailwind": true,
	"apply": true, "charset": true, "font-face": true, "supports": true, "page": true,
	"namespace": true, "property": true, "container": true, "scope": true,
	"override": true, "deprecated": true, "param": true, "return": true, "returns": true,
	"type": true, "typedef": true, "ts-ignore": true, "ts-expect-error": true, "ts-nocheck": true,
	"eslint-disable": true, "eslint-enable": true, "nolint": true, "global": true,
	"staticmethod": true, "classmethod": true, "dataclass": true, "abstractmethod": true,
	"transactional": true, "autowired": true, "service": true, "component": true,
	"controller": true, "restcontroller": true, "requestmapping": true, "getmapping": true,
	"postmapping": true, "putmapping": true, "deletemapping": true, "bean": true,
	"configuration": true, "entity": true, "table": true, "column": true, "test": true,
	"beforeeach": true, "aftereach": true, "nullable": true, "nonnull": true,
	"inject": true, "injectable": true, "module": true, "async": true, "scheduled": true,
}

type addresseeInput struct {
	Segments    []qqTurnContext
	EventType   string
	MentionsBot bool
	SenderID    string
	SenderName  string
	SelfNames   []string
	MemberNames []string
}

type addresseeSignals struct {
	MentionsBot            bool
	MentionsOther          bool
	StructuredOtherMention bool
	LeadingMentionOther    bool
	MentionsOtherBot       bool
	MentionsAll            bool
	MentionedOthers        []string
	MentionedOtherBots     []string
	HasQuote               bool
	QuoteTargetRole        string // bot | staff | member | self | unknown | ""
	QuoteTargetName        string
}

type addresseeWeightResult struct {
	WeightDelta        float64
	RequiredConfidence float64
	SuppressChimeIn    bool
	Summary            string
	ShortTag           string
	Reasons            []string
}

func analyzeAddressee(in addresseeInput) addresseeSignals {
	sig := addresseeSignals{
		MentionsBot: in.MentionsBot || in.EventType == "GROUP_AT_MESSAGE_CREATE",
	}

	selfNames := make(map[string]bool)
	var selfNameList []string
	for _, n := range in.SelfNames {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		lower := strings.ToLower(n)
		if !selfNames[lower] {
			selfNames[lower] = true
			selfNameList = append(selfNameList, n)
		}
	}
	sort.Slice(selfNameList, func(i, j int) bool {
		return utf8.RuneCountInString(selfNameList[i]) > utf8.RuneCountInString(selfNameList[j])
	})

	memberSeen := make(map[string]bool)
	var knownMembers []string
	for _, n := range in.MemberNames {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		lower := strings.ToLower(n)
		if selfNames[lower] || memberSeen[lower] {
			continue
		}
		memberSeen[lower] = true
		knownMembers = append(knownMembers, n)
	}
	sort.Slice(knownMembers, func(i, j int) bool {
		return utf8.RuneCountInString(knownMembers[i]) > utf8.RuneCountInString(knownMembers[j])
	})

	addOther := func(name string, isBot bool) {
		name = strings.TrimSpace(name)
		if name == "" {
			name = "其他群成员"
		}
		if !slices.Contains(sig.MentionedOthers, name) {
			sig.MentionedOthers = append(sig.MentionedOthers, name)
		}
		if isBot && !slices.Contains(sig.MentionedOtherBots, name) {
			sig.MentionedOtherBots = append(sig.MentionedOtherBots, name)
		}
	}

	// Pass 1: detect whether any segment explicitly marks is_you=true, collect bot IDs and ignored (bot/sender) names.
	botIDs := make(map[string]bool)
	ignoredNames := make(map[string]bool)
	var ignoredNameList []string
	addIgnoredName := func(n string) {
		n = strings.TrimSpace(n)
		if n == "" {
			return
		}
		lower := strings.ToLower(n)
		if !ignoredNames[lower] {
			ignoredNames[lower] = true
			ignoredNameList = append(ignoredNameList, n)
		}
	}
	for _, n := range selfNameList {
		addIgnoredName(n)
	}
	addIgnoredName(in.SenderName)
	for _, seg := range in.Segments {
		for _, m := range seg.Mentions {
			if m.IsYou {
				sig.MentionsBot = true
				for _, id := range m.AllIDs {
					botIDs[id] = true
					addIgnoredName(seg.MentionNames[id])
				}
				addIgnoredName(m.Name)
			} else if in.SenderID != "" && slices.Contains(m.AllIDs, in.SenderID) {
				addIgnoredName(m.Name)
				for _, id := range m.AllIDs {
					addIgnoredName(seg.MentionNames[id])
				}
			}
		}
		if in.SenderID != "" {
			addIgnoredName(seg.MentionNames[in.SenderID])
		}
	}
	sort.Slice(ignoredNameList, func(i, j int) bool {
		return utf8.RuneCountInString(ignoredNameList[i]) > utf8.RuneCountInString(ignoredNameList[j])
	})

	// Pass 2: inspect structured QQ mentions, raw <@openid> tags, plain-text @mentions, and quote targets.
	for _, seg := range in.Segments {
		otherIDs := make(map[string]bool)
		otherNames := make(map[string]bool)
		segMentionsOther := false

		for _, m := range seg.Mentions {
			if m.IsYou {
				continue
			}
			if m.Scope == "all" {
				sig.MentionsAll = true
				continue
			}
			if in.SenderID != "" && slices.Contains(m.AllIDs, in.SenderID) {
				continue
			}
			name := strings.TrimSpace(m.Name)
			if name == "" {
				for _, id := range m.AllIDs {
					if resolved := strings.TrimSpace(seg.MentionNames[id]); resolved != "" {
						name = resolved
						break
					}
				}
			}
			if name == "" {
				name = m.ID
			}
			sig.MentionsOther = true
			sig.StructuredOtherMention = true
			segMentionsOther = true
			if m.Bot {
				sig.MentionsOtherBot = true
			}
			addOther(name, m.Bot)
			for _, id := range m.AllIDs {
				otherIDs[id] = true
			}
			if name != "" {
				otherNames[strings.ToLower(name)] = true
			}
		}

		// Inspect raw QQ <@openid> / <@!openid> tags (covers events where d.mentions is omitted or incomplete).
		rawMatches := qqMentionTagRe.FindAllStringSubmatchIndex(seg.RawContent, -1)
		rawHasOtherTag := false
		for _, loc := range rawMatches {
			id := seg.RawContent[loc[2]:loc[3]]
			if botIDs[id] || (in.SenderID != "" && id == in.SenderID) {
				continue
			}
			// When the bot itself is mentioned via GROUP_AT_MESSAGE_CREATE without d.mentions,
			// an unrecognized <@id> may be the bot's own openid; only treat as other when confirmed.
			if sig.MentionsBot && !otherIDs[id] {
				continue
			}
			rawHasOtherTag = true
			alreadyRecorded := otherIDs[id]
			otherIDs[id] = true
			if !alreadyRecorded {
				sig.MentionsOther = true
				sig.StructuredOtherMention = true
				segMentionsOther = true
				name := strings.TrimSpace(seg.MentionNames[id])
				if name == "" {
					name = "群成员"
				}
				addOther(name, false)
				otherNames[strings.ToLower(name)] = true
			}
		}

		if rawHasOtherTag && hasLeadingOtherTag(seg.RawContent, otherIDs, botIDs) {
			sig.LeadingMentionOther = true
		}

		// Scan display text for plain-text @mentions (e.g. "@张三 帮我看下") or leading @name positioning.
		plainSource := seg.DisplayContent
		if strings.TrimSpace(plainSource) == "" {
			plainSource = seg.RawContent
		}
		plain := scanPlainTextMentions(plainSource, selfNameList, ignoredNameList, knownMembers, otherNames)
		if plain.mentionsAll {
			sig.MentionsAll = true
		}
		for _, hit := range plain.others {
			if hit.leading {
				sig.LeadingMentionOther = true
			}
			if !hit.matchesStructured {
				sig.MentionsOther = true
				if hit.known {
					sig.StructuredOtherMention = true
				}
				addOther(hit.name, false)
			}
		}

		// If QQ stripped the leading <@openid> tag from content while populating d.mentions with another member,
		// treat that structured mention as a direct leading mention.
		if segMentionsOther && !rawHasOtherTag && len(plain.others) == 0 && !strings.Contains(plainSource, "@") {
			sig.LeadingMentionOther = true
		}

		// Merge quote target across segments (bot > member > staff > self > unknown).
		if seg.HasQuote {
			sig.HasQuote = true
		}
		if seg.QuoteTargetRole != "" && quoteRolePriority(seg.QuoteTargetRole) > quoteRolePriority(sig.QuoteTargetRole) {
			sig.QuoteTargetRole = seg.QuoteTargetRole
			sig.QuoteTargetName = seg.QuoteTargetName
		}
	}

	return sig
}

func quoteRolePriority(role string) int {
	switch role {
	case "bot":
		return 5
	case "member":
		return 4
	case "staff":
		return 3
	case "self":
		return 2
	case "unknown":
		return 1
	default:
		return 0
	}
}

func hasLeadingOtherTag(raw string, otherIDs, botIDs map[string]bool) bool {
	rest := strings.TrimLeftFunc(raw, isMentionSpace)
	for rest != "" {
		loc := qqMentionTagRe.FindStringSubmatchIndex(rest)
		if loc == nil || loc[0] != 0 {
			return false
		}
		id := rest[loc[2]:loc[3]]
		if botIDs[id] {
			return false
		}
		if otherIDs[id] {
			return true
		}
		rest = strings.TrimLeftFunc(rest[loc[1]:], isMentionSeparator)
	}
	return false
}

type plainMentionHit struct {
	name              string
	leading           bool
	known             bool
	matchesStructured bool
}

type plainMentionScan struct {
	mentionsAll bool
	others      []plainMentionHit
}

func scanPlainTextMentions(text string, selfNames []string, ignoredNames []string, knownMembers []string, structuredOtherNames map[string]bool) plainMentionScan {
	var res plainMentionScan
	if !strings.Contains(text, "@") {
		return res
	}
	// Build a combined lookup of structured names (sorted longest first) so "@老王 你好" matches cleanly.
	var structList []string
	for n := range structuredOtherNames {
		if n != "" {
			structList = append(structList, n)
		}
	}
	sort.Slice(structList, func(i, j int) bool {
		return utf8.RuneCountInString(structList[i]) > utf8.RuneCountInString(structList[j])
	})

	leadingZone := true
	pos := 0
	for pos < len(text) {
		rel := strings.IndexByte(text[pos:], '@')
		if rel < 0 {
			break
		}
		idx := pos + rel
		// Check whether everything since previous token was only whitespace/separators.
		between := text[pos:idx]
		if strings.TrimFunc(between, isMentionSeparator) != "" {
			leadingZone = false
		}
		// Exclude emails and identifiers like "foo@bar.com".
		if idx > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:idx])
			if isEmailPrefixRune(prev) {
				leadingZone = false
				pos = idx + 1
				continue
			}
		}

		after := text[idx+1:]
		if after == "" {
			break
		}
		firstRune, _ := utf8.DecodeRuneInString(after)
		if isMentionSpace(firstRune) || isMentionBoundaryPunct(firstRune) {
			pos = idx + 1
			continue
		}

		// 1. Check @全体成员 / @所有人 / @all / @everyone
		if matched, endOff := matchPrefixToken(after, []string{"全体成员", "所有人", "everyone", "all"}); matched != "" {
			res.mentionsAll = true
			pos = idx + 1 + endOff
			continue
		}

		// 2. Check @机器人名称 / @客服称呼 / 发言人自己 (exact boundary match)
		if matched, endOff := matchPrefixToken(after, ignoredNames); matched != "" {
			leadingZone = false
			pos = idx + 1 + endOff
			continue
		}

		// 3. Check structured mention names already known from d.mentions / DB
		if matched, endOff := matchPrefixToken(after, structList); matched != "" {
			res.others = append(res.others, plainMentionHit{
				name:              strings.TrimSpace(after[:endOff]),
				leading:           leadingZone,
				matchesStructured: true,
			})
			pos = idx + 1 + endOff
			continue
		}

		// 4. Check known group member names from conversation_members / recent chat
		if matched, endOff := matchPrefixToken(after, knownMembers); matched != "" {
			res.others = append(res.others, plainMentionHit{
				name:    matched,
				leading: leadingZone,
				known:   true,
			})
			pos = idx + 1 + endOff
			continue
		}

		// 5. Leading plain-text "@陌生昵称 ..." fallback with strict code/self-prefix guard
		if leadingZone {
			if cand, endOff, ok := extractLeadingUnknownMention(after, selfNames); ok {
				res.others = append(res.others, plainMentionHit{
					name:    cand,
					leading: true,
					known:   false,
				})
				pos = idx + 1 + endOff
				continue
			}
		}

		leadingZone = false
		pos = idx + 1
	}
	return res
}

func matchPrefixToken(after string, candidates []string) (string, int) {
	afterLower := strings.ToLower(after)
	for _, cand := range candidates {
		cand = strings.TrimSpace(cand)
		if cand == "" {
			continue
		}
		candLower := strings.ToLower(cand)
		if !strings.HasPrefix(afterLower, candLower) {
			continue
		}
		// Map rune length back to exact byte offset in original string to avoid UTF-8 fold length mismatch.
		endOff := byteOffsetForRunes(after, utf8.RuneCountInString(cand))
		if endOff > len(after) || !strings.EqualFold(after[:endOff], cand) {
			continue
		}
		if endOff == len(after) {
			return cand, endOff
		}
		next, _ := utf8.DecodeRuneInString(after[endOff:])
		if isMentionSpace(next) || isMentionBoundaryPunct(next) {
			return cand, endOff
		}
	}
	return "", 0
}

func extractLeadingUnknownMention(after string, selfNames []string) (string, int, bool) {
	var end int
	runes := 0
	for i, r := range after {
		if isMentionSpace(r) || isMentionBoundaryPunct(r) {
			end = i
			break
		}
		runes++
		if runes > 24 {
			return "", 0, false
		}
		end = i + utf8.RuneLen(r)
	}
	if end == 0 {
		return "", 0, false
	}
	cand := after[:end]
	lower := strings.ToLower(cand)
	if nonMentionAtKeywords[lower] {
		return "", 0, false
	}
	// Do not misclassify "@小助手在吗" or "@全体成员注意" (no space after self/all name) as mentioning another member.
	for _, prefix := range []string{"全体成员", "所有人"} {
		if strings.HasPrefix(lower, prefix) {
			return "", 0, false
		}
	}
	for _, selfName := range selfNames {
		sn := strings.ToLower(strings.TrimSpace(selfName))
		if sn != "" && strings.HasPrefix(lower, sn) {
			return "", 0, false
		}
	}
	// Reject code expressions such as @app.route('/x'), @pkg/scope, @foo(1).
	if strings.ContainsAny(cand, ".()[]{}/\\=;\"'`<>:$#") {
		return "", 0, false
	}
	hasHan := false
	for _, r := range cand {
		if unicode.Is(unicode.Han, r) {
			hasHan = true
			break
		}
	}
	if end < len(after) {
		next, _ := utf8.DecodeRuneInString(after[end:])
		// Code annotations like "@MyAnnotation\npublic class ..." must not be treated as @person.
		if (next == '\n' || next == '\r') && !hasHan {
			return "", 0, false
		}
		// Reject ASCII words followed by '(' or '.' or ':' when likely code.
		if !hasHan && !isMentionSpace(next) && next != '，' && next != '、' && next != '：' && next != ',' {
			return "", 0, false
		}
	} else if !hasHan {
		// Standalone ASCII "@foo" without context is too ambiguous (e.g. decorator / handle).
		return "", 0, false
	}
	return cand, end, true
}

func byteOffsetForRunes(s string, n int) int {
	if n <= 0 {
		return 0
	}
	count := 0
	for i := range s {
		if count == n {
			return i
		}
		count++
	}
	return len(s)
}

func isEmailPrefixRune(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
		r == '_' || r == '.' || r == '-' || r == '+' || r == '%'
}

func isMentionSpace(r rune) bool {
	return unicode.IsSpace(r) || r == '\u2005' || r == '\u00a0' || r == '\u3000'
}

func isMentionSeparator(r rune) bool {
	return isMentionSpace(r) || r == ',' || r == '，' || r == '、'
}

func isMentionBoundaryPunct(r rune) bool {
	switch r {
	case ',', '，', '、', ':', '：', ';', '；', '。', '!', '！', '?', '？', '~', '～', ')', '）', ']', '】', '"', '”', '\'':
		return true
	}
	return false
}

func evaluateAddresseeWeight(sig addresseeSignals) addresseeWeightResult {
	if sig.MentionsBot {
		summary := "消息直接@了你（本机器人），正向加权"
		if sig.MentionsOther && len(sig.MentionedOthers) > 0 {
			summary += fmt.Sprintf("（同时也提及了 %s）", strings.Join(sig.MentionedOthers, "、"))
		}
		return addresseeWeightResult{
			WeightDelta:        weightMentionsBot,
			RequiredConfidence: baseReplyThreshold,
			SuppressChimeIn:    false,
			Summary:            summary,
			ShortTag:           "@本机器人",
			Reasons:            []string{"直接@本机器人"},
		}
	}

	delta := 0.0
	suppressChimeIn := false
	var reasons []string
	shortTag := ""

	switch {
	case sig.MentionsOtherBot:
		delta += weightMentionsOtherBot
		suppressChimeIn = true
		shortTag = "@其他机器人"
		target := strings.Join(sig.MentionedOtherBots, "、")
		if target != "" {
			reasons = append(reasons, fmt.Sprintf("明确@了其他机器人（%s）且未@你", target))
		} else {
			reasons = append(reasons, "明确@了其他机器人且未@你")
		}
	case sig.MentionsOther:
		suppressChimeIn = true
		target := strings.Join(sig.MentionedOthers, "、")
		if sig.LeadingMentionOther {
			if sig.StructuredOtherMention {
				delta += weightLeadingStructuredOther
			} else {
				delta += weightLeadingPlainOther
			}
			shortTag = "@其他成员"
			if target != "" {
				reasons = append(reasons, fmt.Sprintf("在消息开头明确@了其他群成员（%s）且未@你", target))
			} else {
				reasons = append(reasons, "在消息开头明确@了其他群成员且未@你")
			}
		} else {
			delta += weightInlineOtherMention
			shortTag = "句中@其他成员"
			if target != "" {
				reasons = append(reasons, fmt.Sprintf("消息中@了其他群成员（%s）且未@你", target))
			} else {
				reasons = append(reasons, "消息中@了其他群成员且未@你")
			}
		}
	case sig.MentionsAll:
		delta += weightMentionsAll
		suppressChimeIn = true
		shortTag = "@全体成员"
		reasons = append(reasons, "消息@了全体成员且未单独@你")
	}

	switch sig.QuoteTargetRole {
	case "bot":
		if !sig.MentionsOther && !sig.MentionsOtherBot {
			delta += weightQuoteBot
			if shortTag == "" {
				shortTag = "引用机器人"
			}
			reasons = append(reasons, "引用回复了你（机器人）的消息")
		}
	case "member":
		delta += weightQuoteOtherMember
		suppressChimeIn = true
		if shortTag == "" {
			shortTag = "引用其他成员"
		}
		if sig.QuoteTargetName != "" {
			reasons = append(reasons, fmt.Sprintf("引用回复了其他群成员（%s）的消息", sig.QuoteTargetName))
		} else {
			reasons = append(reasons, "引用回复了其他群成员的消息")
		}
	case "staff":
		delta += weightQuoteStaff
		suppressChimeIn = true
		if shortTag == "" {
			shortTag = "引用人工客服"
		}
		reasons = append(reasons, "引用回复了人工客服的消息")
	}

	if delta < minNegativeWeightDelta {
		delta = minNegativeWeightDelta
	}
	delta = math.Round(delta*100) / 100

	req := baseReplyThreshold
	if delta < 0 {
		req = math.Min(0.98, math.Round((baseReplyThreshold-delta)*100)/100)
	}

	summary := ""
	if delta < 0 {
		summary = fmt.Sprintf("高克制抑制（权重 %+.2f，需置信度>=%.2f）：%s。默认发话对象不是你，禁止抢答或主动搭茬；仅当消息同时明确向你/客服发话求助时才可回复。",
			delta, req, strings.Join(reasons, "；"))
	} else if delta > 0 {
		summary = fmt.Sprintf("正向信号（权重 %+.2f）：%s。", delta, strings.Join(reasons, "；"))
	}

	return addresseeWeightResult{
		WeightDelta:        delta,
		RequiredConfidence: req,
		SuppressChimeIn:    suppressChimeIn,
		Summary:            summary,
		ShortTag:           shortTag,
		Reasons:            reasons,
	}
}

// applyAddresseeDecisionGate applies deterministic addressee weighting on top of the model's judgment.
// Returns true when an affirmative reply or chime-in was suppressed by the addressee weight gate.
func applyAddresseeDecisionGate(p *TurnPerception, sig addresseeSignals, weight addresseeWeightResult) bool {
	if p == nil {
		return false
	}
	p.WeightDelta = weight.WeightDelta
	if p.ReplyConfidence != nil {
		ws := clampUnit(*p.ReplyConfidence + weight.WeightDelta)
		ws = math.Round(ws*100) / 100
		p.WeightedScore = &ws
	}
	if p.Reply == nil {
		return false
	}

	// Never chime in unprompted when the speaker is explicitly addressing another member/bot/everyone.
	if *p.Reply && p.IsChimeIn && weight.SuppressChimeIn {
		*p.Reply = false
		tag := firstNonEmpty(weight.ShortTag, "定向对话")
		p.WeightBlockedReason = tag + "抑制主动搭茬"
		return true
	}

	if sig.MentionsBot || weight.WeightDelta >= 0 || !*p.Reply {
		return false
	}

	tag := firstNonEmpty(weight.ShortTag, "受众权重")

	// Rule 1: Model explicitly recognized the addressee is someone else -> never hijack the reply.
	if p.Addressee == "other" {
		*p.Reply = false
		p.WeightBlockedReason = tag + "抑制（发话对象为他人）"
		return true
	}

	// Rule 2: Weighted confidence score must clear the threshold (0.50).
	if p.ReplyConfidence != nil {
		ws := *p.WeightedScore
		if ws < baseReplyThreshold {
			*p.Reply = false
			p.WeightBlockedReason = fmt.Sprintf("%s抑制（%.2f%+.2f=%.2f<%.2f）", tag, *p.ReplyConfidence, weight.WeightDelta, ws, baseReplyThreshold)
			return true
		}
		return false
	}

	// Rule 3: Fallback when a weak model omits replyConfidence on an explicit @other message.
	if (sig.MentionsOther || sig.MentionsOtherBot) && p.Addressee != "bot" {
		*p.Reply = false
		p.WeightBlockedReason = tag + "抑制（未确认发话对象为机器人）"
		return true
	}
	return false
}

func clampUnit(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func quoteRoleLabel(role string) string {
	switch role {
	case "bot":
		return "机器人"
	case "staff":
		return "人工客服"
	case "member":
		return "群成员"
	case "self":
		return "发言人自己"
	case "unknown":
		return "未知"
	default:
		return ""
	}
}

func (a *App) groupMemberNames(ctx context.Context, conversationID string, recent []decisionTurn, needDBLookup bool) []string {
	var names []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		k := strings.ToLower(s)
		if !seen[k] {
			seen[k] = true
			names = append(names, s)
		}
	}
	for _, turn := range recent {
		if turn.Role != "机器人" {
			add(turn.Name)
		}
	}
	if !needDBLookup || a == nil || a.db == nil || conversationID == "" {
		return names
	}
	rows, err := a.db.Query(ctx, `SELECT COALESCE(NULLIF(NULLIF(display_name,platform_user_id),''), NULLIF(NULLIF(qq_username,platform_user_id),'')) AS name
		FROM conversation_members
		WHERE conversation_id=$1 AND active
		ORDER BY last_seen_at DESC NULLS LAST LIMIT 120`, conversationID)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var name *string
		if rows.Scan(&name) == nil && name != nil {
			add(*name)
		}
	}
	return names
}
