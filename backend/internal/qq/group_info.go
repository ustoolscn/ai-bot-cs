package qq

import (
	"context"
	"errors"
	"strings"
)

var ErrGroupInfoPermission = errors.New("当前机器人没有获取群基本信息的权限（11253），请向 QQ 平台运营申请")

type GroupInfo struct {
	Avatar     string   `json:"group_avatar,omitempty"`
	Name       string   `json:"group_name"`
	Group      string   `json:"group_openid"`
	Memo       string   `json:"group_finger_memo"`
	Class      string   `json:"group_class_text"`
	Tags       []string `json:"group_tags"`
	Members    int      `json:"group_member_num"`
	Union      string   `json:"union_group_openid,omitempty"`
	Owner      string   `json:"owner_openid,omitempty"`
	OwnerUnion string   `json:"owner_union_openid,omitempty"`
}

func (c *Client) GroupInfo(ctx context.Context, group string) (GroupInfo, error) {
	var info GroupInfo
	err := c.getJSON(ctx, Prefix("group", group)+"/info", nil, &info)
	if errors.Is(err, ErrReadPermission) {
		return GroupInfo{}, ErrGroupInfoPermission
	}
	if err != nil {
		return GroupInfo{}, err
	}
	name := strings.TrimSpace(info.Name)
	if name == "" || (info.Group != "" && info.Group != group) {
		return GroupInfo{}, errors.New("QQ 返回的群资料无效或群名为空")
	}
	info.Name = name
	info.Owner = strings.TrimSpace(info.Owner)
	if info.Owner == "" {
		info.OwnerUnion = ""
	}
	return info, nil
}
