package qq

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type GroupAnnouncement struct {
	Content         string    `json:"content"`
	PublishTime     time.Time `json:"publish_time"`
	Pinned          bool      `json:"pinned"`
	PublisherOpenID string    `json:"publisher_openid"`
	PublisherName   string    `json:"publisher_name"`
	ReadCount       int       `json:"read_count"`
	Images          []string  `json:"images"`
	Type            string    `json:"type"`
}

type AnnouncementPage struct {
	Announces  []GroupAnnouncement `json:"announces"`
	NextCursor string              `json:"next_cursor"`
}

func (c *Client) GroupAnnouncements(ctx context.Context, group, cursor string, limit int) (AnnouncementPage, error) {
	var page AnnouncementPage
	if limit < 1 || limit > 50 {
		return page, errors.New("每页群公告数量应为 1 到 50 条")
	}
	query := url.Values{"cursor": {cursor}, "limit": {strconv.Itoa(limit)}}
	if err := c.getJSON(ctx, Prefix("group", group)+"/announces", query, &page); err != nil {
		return AnnouncementPage{}, err
	}
	if page.Announces == nil || (cursor != "" && page.NextCursor == cursor) {
		return AnnouncementPage{}, ErrInvalidResponse
	}
	for _, item := range page.Announces {
		if item.Type != "instruction" && item.Type != "announcement" || item.PublishTime.IsZero() || item.ReadCount < 0 {
			return AnnouncementPage{}, ErrInvalidResponse
		}
	}
	return page, nil
}

const (
	ProactiveChange    = "GROUP_BOT_PROACTIVE_MSG_CHANGE"
	ReceiveScopeChange = "GROUP_BOT_RECV_SCOPE_CHANGE"
	MemberRoleChange   = "GROUP_MEMBER_ROLE_CHANGE"
	PermissionChange   = "GROUP_BOT_PERMISSION_CHANGE"
	RemoveMember       = "remove_member"
	RecallOthers       = "recall_others_message"
	MentionAll         = "at_all_members"
)

type BotPermission struct {
	Permission string `json:"permission"`
	Authorized *bool  `json:"group_authorized"`
}

type BotState struct {
	MemberOpenID string          `json:"member_openid"`
	JoinedAt     *time.Time      `json:"joined_at"`
	Proactive    *bool           `json:"allow_proactive_msg"`
	ReceiveScope string          `json:"recv_msg_setting"`
	Role         string          `json:"member_role"`
	Permissions  []BotPermission `json:"admin_permissions"`
}

func validScope(value string) bool {
	return value == "all" || value == "only_mention" || value == "mention_and_context"
}

func validRole(value string) bool {
	return value == "admin" || value == "member" || value == "owner"
}

func (c *Client) GroupBotState(ctx context.Context, group string) (BotState, error) {
	var state BotState
	if err := c.getJSON(ctx, Prefix("group", group)+"/bot_state", nil, &state); err != nil {
		return BotState{}, err
	}
	if strings.TrimSpace(state.MemberOpenID) == "" || state.Proactive == nil || !validScope(state.ReceiveScope) || !validRole(state.Role) {
		return BotState{}, ErrInvalidResponse
	}
	return state, nil
}

type BotStateChange struct {
	Group     string `json:"group_openid"`
	Timestamp int64  `json:"timestamp"`
	BotOpenID string `json:"bot_openid"`
	BotState
	Changes []struct {
		Permission string `json:"permission"`
		Enabled    *bool  `json:"enabled"`
	} `json:"changes"`
}

// Restrict each event to its documented fields. Missing values must never
// become a denial, or be mistaken for a complete administrator snapshot.
func ParseBotStateChange(e Envelope) (BotStateChange, bool) {
	var d BotStateChange
	if json.Unmarshal(e.D, &d) != nil || strings.TrimSpace(d.Group) == "" || d.Timestamp <= 0 || d.Timestamp > 253402300799 {
		return BotStateChange{}, false
	}
	state := BotState{MemberOpenID: d.BotOpenID}
	switch e.T {
	case ProactiveChange:
		if d.Proactive == nil {
			return BotStateChange{}, false
		}
		state.Proactive = d.Proactive
	case ReceiveScopeChange:
		if !validScope(d.ReceiveScope) {
			return BotStateChange{}, false
		}
		state.ReceiveScope = d.ReceiveScope
	case MemberRoleChange:
		// This event describes the robot's own role. No bot_openid is sent.
		if !validRole(d.Role) {
			return BotStateChange{}, false
		}
		state.MemberOpenID, state.Role, state.Permissions = d.MemberOpenID, d.Role, d.Permissions
	case PermissionChange:
		for _, change := range d.Changes {
			if change.Enabled != nil && (change.Permission == RemoveMember || change.Permission == RecallOthers || change.Permission == MentionAll) {
				state.Permissions = append(state.Permissions, BotPermission{change.Permission, change.Enabled})
			}
		}
		if len(state.Permissions) == 0 {
			return BotStateChange{}, false
		}
	default:
		return BotStateChange{}, false
	}
	if strings.TrimSpace(state.MemberOpenID) == "" {
		return BotStateChange{}, false
	}
	d.BotState = state
	return d, true
}
