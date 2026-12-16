package qq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

var (
	ErrReadPermission  = errors.New("当前机器人未获此接口的访问权限（11253），请向 QQ 平台运营申请白名单")
	ErrReadRateLimit   = errors.New("QQ 接口请求过于频繁，请稍后再试")
	ErrInvalidResponse = errors.New("QQ 返回的数据格式无效")
)

func (c *Client) getJSON(ctx context.Context, path string, query url.Values, result any) error {
	token, err := c.token(ctx)
	if err != nil {
		return errors.New("获取 QQ 访问凭证失败，请检查机器人配置")
	}
	address := c.APIBase + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return errors.New("QQ 接口地址无效")
	}
	r.Header.Set("Authorization", "QQBot "+token)
	resp, err := c.HTTP.Do(r)
	if err != nil {
		return errors.New("连接 QQ 接口失败，请稍后重试")
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		return ErrReadRateLimit
	}
	const sizeLimit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, sizeLimit+1))
	if err != nil || len(data) > sizeLimit {
		return ErrInvalidResponse
	}
	var status struct{ Code int }
	if json.Unmarshal(data, &status) != nil {
		return ErrInvalidResponse
	}
	if status.Code == 11253 {
		return ErrReadPermission
	}
	if resp.StatusCode/100 != 2 || status.Code != 0 {
		return fmt.Errorf("QQ 查询失败（HTTP %d，错误码 %d）", resp.StatusCode, status.Code)
	}
	if json.Unmarshal(data, result) != nil {
		return ErrInvalidResponse
	}
	return nil
}

func (c *Client) GroupManagement(ctx context.Context, group, path string, query url.Values) (json.RawMessage, error) {
	var result json.RawMessage
	err := c.getJSON(ctx, Prefix("group", group)+"/"+path, query, &result)
	return result, err
}

func (c *Client) ReviewApplication(ctx context.Context, group, member, id, op, reason string, block bool) error {
	p := map[string]any{"op": op, "join_request_id": id}
	if op == "decline" {
		p["reject_reason"] = reason
		p["add_to_member_blacklist"] = block
	}
	return c.groupPost(ctx, group, "approval_join_request/"+url.PathEscape(member), p)
}
func (c *Client) SetMute(ctx context.Context, group, member, op string, until time.Time) error {
	m := map[string]string{"op": op, "member_openid": member}
	if op != "del" {
		m["mute_expire_at"] = until.Format(time.RFC3339)
	}
	return c.groupPost(ctx, group, "restrict_chat_setting", map[string]any{"members": []any{m}})
}
