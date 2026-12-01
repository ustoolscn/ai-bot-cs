package qq

import (
	"encoding/json"
	"strings"
)

type MentionTarget struct {
	ID     string
	AllIDs []string
	Name   string
	Role   string
	Scope  string
	Bot    bool
	IsYou  bool
}

type EventDescription struct {
	Reference, Elements, Extra string
	IsQuote                    bool
	Mentions                   []MentionTarget
}

func DescribeEvent(raw []byte) EventDescription {
	var event struct {
		D struct {
			MessageElement
			Scene    struct{ Ext []string } `json:"message_scene"`
			Mentions []struct {
				ID       string `json:"id"`
				MemberID string `json:"member_openid"`
				OpenID   string `json:"openid"`
				Name     string `json:"member_nickname"`
				Nickname string `json:"nickname"`
				Nick     string `json:"nick"`
				Username string `json:"username"`
				Scope    string `json:"scope"`
				Role     string `json:"member_role"`
				Bot      bool   `json:"bot"`
				IsYou    bool   `json:"is_you"`
			} `json:"mentions"`
		} `json:"d"`
	}
	if json.Unmarshal(raw, &event) != nil {
		return EventDescription{}
	}
	d := event.D
	r := EventDescription{IsQuote: d.Kind == 103}
	for _, v := range d.Scene.Ext {
		if s, ok := strings.CutPrefix(v, "ref_msg_idx="); ok {
			r.Reference = s
			break
		}
	}
	var extra, elements []string
	var visit func(MessageElement, bool)
	visit = func(e MessageElement, nested bool) {
		if nested && strings.TrimSpace(e.Content) != "" {
			elements = append(elements, e.Content)
		}
		if e.Card.Type != "" && e.Card.Type != "picture" {
			f := e.Card.Fields
			elements = append(elements, strings.TrimSpace(strings.Join([]string{e.Card.Prompt, f.Title, f.Description, f.Link}, " ")))
		}
		for _, a := range e.Attachments {
			if a.Transcript != "" {
				elements = append(elements, "语音识别："+a.Transcript)
			}
		}
		for _, child := range e.Elements {
			if r.IsQuote && r.Reference == "" && child.Index != "" {
				r.Reference = child.Index
			}
			visit(child, true)
		}
	}
	visit(d.MessageElement, false)
	for _, m := range d.Mentions {
		target := MentionTarget{
			Role:  strings.TrimSpace(m.Role),
			Scope: strings.ToLower(strings.TrimSpace(m.Scope)),
			Bot:   m.Bot,
			IsYou: m.IsYou,
		}
		for _, candidate := range []string{m.MemberID, m.OpenID, m.ID} {
			candidate = strings.TrimSpace(candidate)
			if candidate == "" {
				continue
			}
			if target.ID == "" {
				target.ID = candidate
			}
			seen := false
			for _, existing := range target.AllIDs {
				if existing == candidate {
					seen = true
					break
				}
			}
			if !seen {
				target.AllIDs = append(target.AllIDs, candidate)
			}
		}
		for _, candidate := range []string{m.Name, m.Nickname, m.Nick, m.Username} {
			candidate = strings.TrimSpace(candidate)
			if candidate != "" {
				target.Name = candidate
				break
			}
		}
		r.Mentions = append(r.Mentions, target)

		if target.Scope == "all" {
			extra = append(extra, "@全体成员")
			continue
		}
		name := target.Name
		if name == "" {
			name = target.ID
		}
		if m.Bot {
			name += "（机器人）"
		}
		if name != "" {
			extra = append(extra, strings.TrimSpace("@"+name+" "+target.Role))
		}
	}
	r.Elements = strings.Join(elements, "\n")
	r.Extra = strings.Join(extra, " ")
	return r
}
