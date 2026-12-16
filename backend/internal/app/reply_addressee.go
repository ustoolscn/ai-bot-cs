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
	StaffIDs    []string
	StaffNames  []string
}

type addresseeSignals struct {
	MentionsBot            bool
	MentionsStaff          bool
	MentionsOther          bool
	StructuredOtherMention bool
	LeadingMentionOther    bool
	MentionsOtherBot       bool
	MentionsAll            bool
	MentionedStaff         []string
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

func isStaffRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner", "admin", "staff":
		return true
	}
	return false
}

func anyIDInSet(ids []string, set map[string]bool) bool {
	for _, id := range ids {
		if set[id] {
			return true
		}
	}
	return false
}

func segmentHasNonMentionText(seg qqTurnContext) bool {
	if strings.TrimSpace(seg.RawContent) == "" && strings.TrimSpace(seg.DisplayContent) == "" {
		return false
	}
	// Strip structured <@id> tags first; if meaningful text remains, this segment carries body text.
	cleaned := qqMentionTagRe.ReplaceAllString(seg.RawContent, "")
	if strings.TrimFunc(cleaned, isMentionSeparator) != "" {
		// Still guard against plain-text-only "@name" lines without body text.
		if !strings.Contains(seg.RawContent, "<@") {
			return plainTextHasNonMentionBody(firstNonEmpty(seg.DisplayContent, seg.RawContent))
		}
		return true
	}
	return false
}

func plainTextHasNonMentionBody(text string) bool {
	fields := strings.FieldsFunc(text, isMentionSeparator)
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if strings.HasPrefix(f, "@") && len(f) > 1 {
			continue
		}
		return true
	}
	return false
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

	staffIDs := make(map[string]bool)
	for _, id := range in.StaffIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			staffIDs[id] = true
		}
	}
	staffNameSet := make(map[string]bool)
	var staffNameList []string
	addStaffName := func(n string) {
		n = strings.TrimSpace(n)
		if n == "" {
			return
		}
		lower := strings.ToLower(n)
		if selfNames[lower] || staffNameSet[lower] {
			return
		}
		staffNameSet[lower] = true
		staffNameList = append(staffNameList, n)
	}
	for _, n := range in.StaffNames {
		addStaffName(n)
	}

	memberSeen := make(map[string]bool)
	var knownMembers []string
	for _, n := range in.MemberNames {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		lower := strings.ToLower(n)
		if selfNames[lower] || staffNameSet[lower] || memberSeen[lower] {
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
	addStaff := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			name = "群主/人工客服"
		}
		if !slices.Contains(sig.MentionedStaff, name) {
			sig.MentionedStaff = append(sig.MentionedStaff, name)
		}
	}

	// Pass 1: detect whether any segment mentions the bot (explicit is_you or self-named bot),
	// collect bot/staff IDs and ignored (sender) names.
	botIDs := make(map[string]bool)
	botAliasSet := make(map[string]bool)
	var botNameList []string
	addBotName := func(n string) {
		n = strings.TrimSpace(n)
		if n == "" {
			return
		}
		lower := strings.ToLower(n)
		if !botAliasSet[lower] {
			botAliasSet[lower] = true
			botNameList = append(botNameList, n)
		}
	}
	for _, n := range selfNameList {
		addBotName(n)
	}

	senderIgnoredSet := make(map[string]bool)
	var senderIgnoredList []string
	addSenderIgnored := func(n string) {
		n = strings.TrimSpace(n)
		if n == "" {
			return
		}
		lower := strings.ToLower(n)
		if botAliasSet[lower] || senderIgnoredSet[lower] {
			return
		}
		senderIgnoredSet[lower] = true
		senderIgnoredList = append(senderIgnoredList, n)
	}
	addSenderIgnored(in.SenderName)

	resolveMentionName := func(mName, mID string, allIDs []string, mentionNames map[string]string) string {
		if name := strings.TrimSpace(mName); name != "" {
			return name
		}
		for _, id := range allIDs {
			if resolved := strings.TrimSpace(mentionNames[id]); resolved != "" {
				return resolved
			}
		}
		return strings.TrimSpace(mID)
	}

	for _, seg := range in.Segments {
		for _, m := range seg.Mentions {
			resolvedName := resolveMentionName(m.Name, "", m.AllIDs, seg.MentionNames)
			matchesSelfBot := m.Bot && resolvedName != "" && selfNames[strings.ToLower(resolvedName)]
			if m.IsYou || matchesSelfBot {
				sig.MentionsBot = true
				for _, id := range m.AllIDs {
					botIDs[id] = true
					addBotName(seg.MentionNames[id])
				}
				addBotName(m.Name)
			} else if in.SenderID != "" && slices.Contains(m.AllIDs, in.SenderID) {
				addSenderIgnored(m.Name)
				for _, id := range m.AllIDs {
					addSenderIgnored(seg.MentionNames[id])
				}
			} else if !m.Bot && isStaffRole(m.Role) {
				for _, id := range m.AllIDs {
					staffIDs[id] = true
					addStaffName(seg.MentionNames[id])
				}
				addStaffName(m.Name)
			}
		}
		if in.SenderID != "" {
			addSenderIgnored(seg.MentionNames[in.SenderID])
		}
	}
	sort.Slice(botNameList, func(i, j int) bool {
		return utf8.RuneCountInString(botNameList[i]) > utf8.RuneCountInString(botNameList[j])
	})
	sort.Slice(senderIgnoredList, func(i, j int) bool {
		return utf8.RuneCountInString(senderIgnoredList[i]) > utf8.RuneCountInString(senderIgnoredList[j])
	})
	sort.Slice(staffNameList, func(i, j int) bool {
		return utf8.RuneCountInString(staffNameList[i]) > utf8.RuneCountInString(staffNameList[j])
	})
	// Exclude any newly discovered staff names from ordinary knownMembers.
	if len(staffNameSet) > 0 && len(knownMembers) > 0 {
		filtered := knownMembers[:0]
		for _, n := range knownMembers {
			if !staffNameSet[strings.ToLower(n)] {
				filtered = append(filtered, n)
			}
		}
		knownMembers = filtered
	}

	// Pass 2: inspect structured QQ mentions, raw <@openid> tags, plain-text @mentions, and quote targets.
	hasPriorBodyText := false
	for _, seg := range in.Segments {
		allowLeading := !hasPriorBodyText
		otherIDs := make(map[string]bool)
		otherNames := make(map[string]bool)
		staffSegIDs := make(map[string]bool)
		staffSegNames := make(map[string]bool)
		segMentionsOther := false

		for _, m := range seg.Mentions {
			if m.IsYou || anyIDInSet(m.AllIDs, botIDs) {
				continue
			}
			if m.Scope == "all" {
				sig.MentionsAll = true
				continue
			}
			if in.SenderID != "" && slices.Contains(m.AllIDs, in.SenderID) {
				continue
			}
			name := resolveMentionName(m.Name, m.ID, m.AllIDs, seg.MentionNames)
			isStaff := !m.Bot && (isStaffRole(m.Role) || anyIDInSet(m.AllIDs, staffIDs) || (name != "" && staffNameSet[strings.ToLower(name)]))
			if isStaff {
				sig.MentionsStaff = true
				addStaff(name)
				for _, id := range m.AllIDs {
					staffSegIDs[id] = true
				}
				if name != "" {
					staffSegNames[strings.ToLower(name)] = true
				}
				continue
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
			if botIDs[id] || staffSegIDs[id] || (in.SenderID != "" && id == in.SenderID) {
				continue
			}
			resolvedName := strings.TrimSpace(seg.MentionNames[id])
			if staffIDs[id] || (resolvedName != "" && staffNameSet[strings.ToLower(resolvedName)]) {
				sig.MentionsStaff = true
				addStaff(resolvedName)
				staffSegIDs[id] = true
				if resolvedName != "" {
					staffSegNames[strings.ToLower(resolvedName)] = true
				}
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
				name := resolvedName
				if name == "" {
					name = "群成员"
				}
				addOther(name, false)
				otherNames[strings.ToLower(name)] = true
			}
		}

		if allowLeading && rawHasOtherTag && hasLeadingOtherTag(seg.RawContent, otherIDs, botIDs) {
			sig.LeadingMentionOther = true
		}

		// Scan display text for plain-text @mentions (e.g. "@张三 帮我看下") or leading @name positioning.
		plainSource := seg.DisplayContent
		if strings.TrimSpace(plainSource) == "" {
			plainSource = seg.RawContent
		}
		plain := scanPlainTextMentions(plainSource, botNameList, senderIgnoredList, staffNameList, knownMembers, otherNames, staffSegNames, allowLeading)
		if plain.mentionsBot {
			sig.MentionsBot = true
		}
		if plain.mentionsAll {
			sig.MentionsAll = true
		}
		for _, staffName := range plain.staff {
			sig.MentionsStaff = true
			addStaff(staffName)
		}
		for _, hit := range plain.others {
			if allowLeading && hit.leading {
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
		// treat that structured mention as a direct leading mention only at the start of the combined turn.
		if allowLeading && segMentionsOther && !rawHasOtherTag && len(plain.others) == 0 && !strings.Contains(plainSource, "@") {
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

		if !hasPriorBodyText && segmentHasNonMentionText(seg) {
			hasPriorBodyText = true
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
	mentionsBot bool
	mentionsAll bool
	staff       []string
	others      []plainMentionHit
}

func scanPlainTextMentions(text string, selfNames []string, senderIgnoredNames []string, staffNames []string, knownMembers []string, structuredOtherNames map[string]bool, structuredStaffNames map[string]bool, allowLeading bool) plainMentionScan {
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

	var structStaffList []string
	for n := range structuredStaffNames {
		if n != "" {
			structStaffList = append(structStaffList, n)
		}
	}
	sort.Slice(structStaffList, func(i, j int) bool {
		return utf8.RuneCountInString(structStaffList[i]) > utf8.RuneCountInString(structStaffList[j])
	})

	leadingZone := allowLeading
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

		// 2. Check @机器人名称 / @客服称呼 (exact boundary match -> counts as mentioning the bot)
		if matched, endOff := matchPrefixToken(after, selfNames); matched != "" {
			res.mentionsBot = true
			leadingZone = false
			pos = idx + 1 + endOff
			continue
		}

		// 3. Check 发言人自己 (exact boundary match -> ignore self mention)
		if matched, endOff := matchPrefixToken(after, senderIgnoredNames); matched != "" {
			leadingZone = false
			pos = idx + 1 + endOff
			continue
		}

		// 4. Check structured or known group owner/admin/staff names
		if matched, endOff := matchPrefixToken(after, structStaffList); matched != "" {
			res.staff = append(res.staff, strings.TrimSpace(after[:endOff]))
			leadingZone = false
			pos = idx + 1 + endOff
			continue
		}
		if matched, endOff := matchPrefixToken(after, staffNames); matched != "" {
			res.staff = append(res.staff, matched)
			leadingZone = false
			pos = idx + 1 + endOff
			continue
		}

		// 5. Check structured mention names already known from d.mentions / DB (ordinary members)
		if matched, endOff := matchPrefixToken(after, structList); matched != "" {
			res.others = append(res.others, plainMentionHit{
				name:              strings.TrimSpace(after[:endOff]),
				leading:           leadingZone,
				matchesStructured: true,
			})
			pos = idx + 1 + endOff
			continue
		}

		// 6. Check known ordinary group member names from conversation_members / recent chat
		if matched, endOff := matchPrefixToken(after, knownMembers); matched != "" {
			res.others = append(res.others, plainMentionHit{
				name:    matched,
				leading: leadingZone,
				known:   true,
			})
			pos = idx + 1 + endOff
			continue
		}

		// 7. Leading plain-text "@陌生昵称 ..." fallback with strict code/self/staff-prefix guard
		if leadingZone {
			if cand, endOff, ok := extractLeadingUnknownMention(after, selfNames, staffNames); ok {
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

func extractLeadingUnknownMention(after string, selfNames []string, staffNames []string) (string, int, bool) {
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
	// Do not misclassify "@小助手在吗" or "@全体成员注意" (no space after self/all/staff name) as mentioning another ordinary member.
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
	for _, staffName := range staffNames {
		sn := strings.ToLower(strings.TrimSpace(staffName))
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
	case sig.MentionsStaff:
		// Mentioning the group owner or official staff in a support group usually signals a call for official support.
		// Suppress unprompted casual chime-in, but do NOT apply the heavy ordinary-member negative penalty.
		suppressChimeIn = true
		shortTag = "@群主/人工客服"
		target := strings.Join(sig.MentionedStaff, "、")
		if target != "" {
			reasons = append(reasons, fmt.Sprintf("提及了群主/人工客服（%s）", target))
		} else {
			reasons = append(reasons, "提及了群主/人工客服")
		}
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
		if !sig.MentionsStaff {
			delta += weightQuoteStaff
		}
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
	switch {
	case delta < 0:
		summary = fmt.Sprintf("高克制抑制（权重 %+.2f，需置信度>=%.2f）：%s。默认发话对象不是你，禁止抢答或主动搭茬；仅当消息同时明确向你/客服发话求助时才可回复。",
			delta, req, strings.Join(reasons, "；"))
	case delta > 0:
		summary = fmt.Sprintf("正向信号（权重 %+.2f）：%s。", delta, strings.Join(reasons, "；"))
	case sig.MentionsStaff:
		summary = fmt.Sprintf("呼叫官方/群主（权重 0.00，禁止无故搭茬）：%s。若涉及业务提问、价格质疑、报错排障、附图求助或用户情绪明显不满，AI 客服应优先代为清晰解答与安抚；仅当明显是找群主个人私事或纯寒暄时保持安静。",
			strings.Join(reasons, "；"))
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

	// Direct bot mention applies positive weighting symmetrically so low-confidence false negatives are rescued.
	if sig.MentionsBot {
		p.IsChimeIn = false
		if !*p.Reply {
			if (p.WeightedScore != nil && *p.WeightedScore >= baseReplyThreshold) || (p.ReplyConfidence == nil && p.Addressee != "other") {
				*p.Reply = true
			}
		}
		return false
	}

	// Never chime in unprompted when the speaker is explicitly addressing another member/staff/bot/everyone.
	if *p.Reply && p.IsChimeIn && weight.SuppressChimeIn {
		*p.Reply = false
		tag := firstNonEmpty(weight.ShortTag, "定向对话")
		p.WeightBlockedReason = tag + "抑制主动搭茬"
		return true
	}

	if weight.WeightDelta >= 0 || !*p.Reply {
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

type addresseeRoster struct {
	MemberNames []string
	StaffIDs    []string
	StaffNames  []string
}

func segmentsNeedRosterLookup(segments []qqTurnContext, content string) bool {
	if strings.Contains(content, "@") {
		return true
	}
	for _, seg := range segments {
		if len(seg.Mentions) > 0 || strings.Contains(seg.RawContent, "@") || strings.Contains(seg.DisplayContent, "@") {
			return true
		}
	}
	return false
}

func (a *App) groupAddresseeRoster(ctx context.Context, conversationID string, recent []decisionTurn, needDBLookup bool) addresseeRoster {
	var out addresseeRoster
	memberSeen := make(map[string]bool)
	staffIDSeen := make(map[string]bool)
	staffNameSeen := make(map[string]bool)
	addMember := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		k := strings.ToLower(s)
		if !memberSeen[k] && !staffNameSeen[k] {
			memberSeen[k] = true
			out.MemberNames = append(out.MemberNames, s)
		}
	}
	addStaffID := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && !staffIDSeen[id] {
			staffIDSeen[id] = true
			out.StaffIDs = append(out.StaffIDs, id)
		}
	}
	addStaffName := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		k := strings.ToLower(s)
		if !staffNameSeen[k] {
			staffNameSeen[k] = true
			out.StaffNames = append(out.StaffNames, s)
		}
	}
	for _, turn := range recent {
		switch turn.Role {
		case "人工客服":
			addStaffName(turn.Name)
		case "群成员":
			addMember(turn.Name)
		}
	}
	if !needDBLookup || a == nil || a.db == nil || conversationID == "" {
		return out
	}
	rows, err := a.db.Query(ctx, `WITH roster AS (
		SELECT cm.platform_user_id,
			COALESCE(NULLIF(NULLIF(cm.display_name,cm.platform_user_id),''), NULLIF(NULLIF(cm.qq_username,cm.platform_user_id),'')) AS name,
			COALESCE(NULLIF(cm.qq_username,cm.platform_user_id),'') AS username,
			cm.is_staff OR lower(`+qqMemberRoleSQL+`) IN ('owner','admin') AS is_official, cm.last_seen_at
		FROM conversations c JOIN conversation_members cm ON cm.conversation_id=c.id
		WHERE c.id=$1 AND cm.active
		ORDER BY is_official DESC, cm.last_seen_at DESC NULLS LAST LIMIT 150
	)
	SELECT platform_user_id,name,username,is_official FROM roster
	UNION ALL SELECT `+profileOwnerSQL+`,NULL,'',true FROM conversations c
	WHERE c.id=$1 AND `+profileOwnerSQL+` IS NOT NULL`, conversationID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var uid, username string
		var name *string
		var isOfficial bool
		if rows.Scan(&uid, &name, &username, &isOfficial) == nil {
			if isOfficial {
				addStaffID(uid)
				if name != nil {
					addStaffName(*name)
				}
				addStaffName(username)
			} else if name != nil {
				addMember(*name)
			}
		}
	}
	// Remove any names that turned out to be official staff from ordinary memberNames.
	if len(staffNameSeen) > 0 && len(out.MemberNames) > 0 {
		filtered := out.MemberNames[:0]
		for _, n := range out.MemberNames {
			if !staffNameSeen[strings.ToLower(n)] {
				filtered = append(filtered, n)
			}
		}
		out.MemberNames = filtered
	}
	return out
}
