package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/newapi"
)

// turnRuntime is the per-turn state tools operate on.
type turnRuntime struct {
	chatProfileID     string
	recentStatus      bool
	statusMetricsUsed bool
	statusFocus       string
	settings          agent.Settings
	botID             string
	conversationID    string
	conversationType  string
	question          string
	senderID          string
	senderName        string
	messageID         string
	runID             string
	knowledgeBases    []string
	embeddings        queryEmbeddings
	snapshot          newapi.Snapshot
	liveStatus        *newapi.Snapshot
	snapshotOK        bool
	snapshotStale     bool
	dryRun            bool // evaluation: no side effects
	handoff           bool
	isChimeIn         bool
	subjectID         string
	hits              []map[string]any
	toolsUsed         []string
	quoteTarget       string
	screenshot        *domain.ContentPart
	statusImage       *domain.ContentPart
	publishedURL      string
	imageCatalog      map[string]imageAssetRef
	imageOrder        []string
}

type builtinTool struct {
	spec        domain.ToolSpec
	needsLive   bool
	needsKB     bool
	allowCasual bool
}

var builtinTools = []builtinTool{
	{spec: domain.ToolSpec{
		Name:        "generate_image",
		Description: "根据描述生成新图片，或基于上下文中 24 小时内的历史/当前图片进行图生图、多图合成与局部蒙版（mask）重绘，结果直接作为 QQ 图片回复发送。纯文生图只传 prompt；基于已有图片改图/合成时通过 reference_images 传入上下文图片编号（如 [\"img_1\"]）；局部编辑可传 mask_image（蒙版图编号）或 mask_regions（归一化坐标区域，系统会自动合成透明 PNG 蒙版传给生图接口的 mask 参数）。",
		Parameters: objSchema(map[string]any{
			"prompt": strProp("要生成或编辑的画面、风格、构图及具体修改要求"),
			"reference_images": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "string"},
				"maxItems":    maxReferenceEditImages,
				"description": "可选。图生图/改图/合成时引用的图片编号列表（如 [\"img_1\"] 或 [\"img_1\", \"img_2\"]，最多 4 张），对应上下文中标注的 [图片 img_N]；也可传公网 HTTPS 图片地址。",
			},
			"mask_image": strProp("可选。局部重绘的蒙版图片编号（如 \"img_2\"）或 HTTPS 图片地址。透明区域表示需要重绘的区域；若传入不透明黑白图则白色区域视为重绘区域。需配合 reference_images 使用。"),
			"mask_regions": map[string]any{
				"type":        "array",
				"description": "可选。无现成蒙版图时，用归一化坐标（0~1）指定要重绘的局部区域，系统将按主参考图尺寸自动生成带透明通道的 PNG 蒙版并作为 mask 参数提交。",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"shape":  map[string]any{"type": "string", "enum": []string{"rect", "ellipse"}, "description": "区域形状：rect（矩形，默认）或 ellipse（椭圆）"},
						"x":      map[string]any{"type": "number", "minimum": 0, "maximum": 1, "description": "左上角 X 坐标比例（0~1）"},
						"y":      map[string]any{"type": "number", "minimum": 0, "maximum": 1, "description": "左上角 Y 坐标比例（0~1）"},
						"width":  map[string]any{"type": "number", "minimum": 0, "maximum": 1, "description": "区域宽度比例（0~1）"},
						"height": map[string]any{"type": "number", "minimum": 0, "maximum": 1, "description": "区域高度比例（0~1）"},
					},
					"required": []string{"x", "y", "width", "height"},
				},
			},
			"mask_invert": map[string]any{"type": "boolean", "description": "可选，默认 false。为 true 时反转 mask_regions（保留区域内画面，重绘区域外，适合保主体换背景）。"},
			"size":        strProp("可选。输出尺寸，如 1024x1024、1024x1536、1536x1024、auto。"),
			"quality":     map[string]any{"type": "string", "enum": []string{"low", "medium", "high", "auto"}, "description": "可选。画质档位。"},
			"background":  map[string]any{"type": "string", "enum": []string{"transparent", "opaque", "auto"}, "description": "可选。背景透明/不透明设置。"},
		}, "prompt"),
	}, allowCasual: true},
	{spec: domain.ToolSpec{Name: "quote_previous_reply", Description: "当用户要求引用机器人此前的答复时，用上一条答复中的原文片段定位本会话内的回复，为即将发送的答复附上 QQ 原生引用。请核对返回的原文。", Parameters: objSchema(map[string]any{"excerpt": strProp("目标回复中连续出现的原文片段")}, "excerpt")}},
	{spec: domain.ToolSpec{Name: "publish_html_page", Description: "内容较多或一两句难以解释时主动发布静态 HTML 网页，向用户发送返回的临时链接。只写可公开的信息。", Parameters: objSchema(map[string]any{"html": strProp("静态 HTML 正文及内联样式")}, "html")}},
	{spec: domain.ToolSpec{Name: "render_html_image", Description: "把你编写的静态 HTML/CSS 排版成 PNG，直接作为本次 QQ 回复发送。可主动用图片强调信息、展示对比或表格。长内容优先发布网页。可用静态 SVG 和本地渐变绘制插画。使用内联样式或 style，按 1000px 宽排版，不使用脚本和外部资源。", Parameters: objSchema(map[string]any{"html": strProp("完整 HTML 网页或片段")}, "html")}},
	{spec: domain.ToolSpec{Name: "search_knowledge", Description: "在知识库中检索资料。当预先提供的知识库结果不足以回答、或用户换了话题时使用。", Parameters: objSchema(map[string]any{"query": strProp("要检索的完整问题")}, "query")}, needsKB: true},
	{spec: domain.ToolSpec{Name: "get_model_price", Description: "查询分组实际价格，按提问语言给出人民币或美元报价。支持模糊模型名，如 4o、claude sonnet、deepseek。", Parameters: objSchema(map[string]any{"model": strProp("模型名称或关键词"), "group": strProp("指定用户分组；省略时按模型展示可用分组的最低倍率报价，并说明适用条件")}, "model")}, needsLive: true},
	{spec: domain.ToolSpec{Name: "get_service_status", Description: "按全站、模型或计费分组查询成功率（%）、请求数、首个 Token 延迟中位数（毫秒）和趋势。问状态时调用此工具，按客服设置自动附上状态图。无数据时不要推断故障。", Parameters: objSchema(map[string]any{
		"scope":       map[string]any{"type": "string", "enum": []string{"overall", "model", "group"}},
		"name":        strProp("模型或分组名称，可模糊匹配"),
		"granularity": map[string]any{"type": "string", "enum": []string{"hour", "day"}, "description": "hour 为最近24小时（默认），day 为最近90天"},
		"recent":      map[string]any{"type": "integer", "minimum": 1, "maximum": 24, "description": "附带最近几个小时或天的逐段统计，可选"},
	}, "scope")}, needsLive: true},
	{spec: domain.ToolSpec{Name: "get_group_status", Description: "查询网站分组列表（倍率）和各分组/服务的实时可用状态，按客服设置自动附上状态图。", Parameters: objSchema(map[string]any{"group": strProp("分组或服务名称，可选；为空返回全部")})}, needsLive: true},
	{spec: domain.ToolSpec{Name: "get_announcements", Description: "获取网站最新公告和通知全文。", Parameters: objSchema(map[string]any{"limit": map[string]any{"type": "integer", "description": "返回条数，默认 3"}})}, needsLive: true},
	{spec: domain.ToolSpec{Name: "remember_user_fact", Description: "记住关于当前用户的一条长期有用的信息（如常用分组、偏好、共同经历、老梗、个人关系）。不要记录密钥、密码等敏感信息。", Parameters: objSchema(map[string]any{"content": strProp("一句话描述的事实或经历"), "kind": map[string]any{"type": "string", "enum": []string{"fact", "preference", "issue", "episode", "inside_joke", "social"}}}, "content")}},
	{spec: domain.ToolSpec{Name: "handoff_to_human", Description: "把当前用户转给人工客服处理。用户要求人工、涉及退款/到账/封号等需人工核实、或你无法解决时使用。", Parameters: objSchema(map[string]any{"reason": strProp("转人工原因，一句话")}, "reason")}},
}

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func strProp(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func isBuiltinTool(name string) bool {
	for _, t := range builtinTools {
		if t.spec.Name == name {
			return true
		}
	}
	return false
}

type customTool struct {
	ID, Name, Description string
	Parameters            map[string]any
	Config                httpToolConfig
}

type httpToolConfig struct {
	Method         string            `json:"method"`
	URL            string            `json:"url"`
	Headers        map[string]string `json:"headers"`
	TimeoutSeconds int               `json:"timeoutSeconds"`
}

var toolNamePattern = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,63}$`)

func (a *App) loadCustomTools(ctx context.Context, onlyEnabled bool) ([]customTool, error) {
	if a.db == nil {
		return nil, nil
	}
	q := "SELECT id::text,name,description,config_enc,parameters FROM tool_definitions WHERE kind='http'"
	if onlyEnabled {
		q += " AND enabled"
	}
	rows, err := a.db.Query(ctx, q+" ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []customTool
	for rows.Next() {
		var t customTool
		var enc string
		var params []byte
		if err := rows.Scan(&t.ID, &t.Name, &t.Description, &enc, &params); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(params, &t.Parameters)
		if enc != "" {
			if plain, err := a.cipher.Decrypt(enc); err == nil {
				_ = json.Unmarshal([]byte(plain), &t.Config)
			}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// availableTools lists tools the model may call this turn.
func (a *App) availableTools(ctx context.Context, rt *turnRuntime) ([]domain.ToolSpec, map[string]customTool) {
	var specs []domain.ToolSpec
	for _, t := range builtinTools {
		if !toolSelected(rt, t.spec.Name) {
			continue
		}
		if isStatusTool(t.spec.Name) {
			if !rt.settings.LiveData.Enabled && !statusPageTool(rt, t.spec.Name) {
				continue
			}
		} else if t.needsLive && !rt.snapshotOK {
			continue
		}
		if t.needsKB && len(rt.knowledgeBases) == 0 {
			continue
		}
		specs = append(specs, t.spec)
	}
	custom := map[string]customTool{}
	tools, err := a.loadCustomTools(ctx, true)
	if err == nil {
		for _, t := range tools {
			if !toolSelected(rt, t.Name) {
				continue
			}
			params := t.Parameters
			if params == nil {
				params = objSchema(map[string]any{})
			}
			specs = append(specs, domain.ToolSpec{Name: t.Name, Description: t.Description, Parameters: params})
			custom[t.Name] = t
		}
	}
	return specs, custom
}

// casualTools lists non-business creative tools (such as image generation) that
// stay available on non-chime-in casual/brief replies when enabled for the agent.
func (a *App) casualTools(rt *turnRuntime) []domain.ToolSpec {
	var specs []domain.ToolSpec
	for _, t := range builtinTools {
		if !t.allowCasual || !toolSelected(rt, t.spec.Name) {
			continue
		}
		specs = append(specs, t.spec)
	}
	return specs
}

// executeTool runs one tool call and returns a JSON string for the model.
func (a *App) executeTool(ctx context.Context, rt *turnRuntime, call domain.ToolCall, custom map[string]customTool) (string, error) {
	if !toolSelected(rt, call.Name) {
		return "", fmt.Errorf("客服未启用该工具")
	}
	var args map[string]any
	if strings.TrimSpace(call.Arguments) != "" {
		if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
			return "", fmt.Errorf("工具参数不是合法 JSON")
		}
	}
	str := func(k string) string { v, _ := args[k].(string); return strings.TrimSpace(v) }
	rt.toolsUsed = append(rt.toolsUsed, call.Name)
	if statusPageTool(rt, call.Name) && !rt.dryRun {
		group := str("group")
		if str("scope") == "group" {
			group = str("name")
		}
		_ = a.attachStatusPage(ctx, rt, group) // Numeric results remain usable if rendering fails.
	}
	switch call.Name {
	case "quote_previous_reply":
		excerpt := str("excerpt")
		if excerpt == "" {
			return "", fmt.Errorf("需要提供引用原文片段")
		}
		var id, body string
		err := a.db.QueryRow(ctx, `SELECT id::text,content FROM messages WHERE conversation_id=$1 AND direction='outbound' AND status='sent' AND NOT context_excluded AND qq_ref_idx<>'' AND strpos(content,$2)>0 ORDER BY event_at DESC LIMIT 1`, rt.conversationID, excerpt).Scan(&id, &body)
		if err != nil {
			return "", fmt.Errorf("未找到可引用的本会话回复")
		}
		rt.quoteTarget = id
		return jsonString(map[string]any{"quoted": agent.TruncateRunes(body, 1500)}), nil
	case "publish_html_page":
		doc, err := staticDocument(str("html"))
		if err != nil {
			return "", err
		}
		if rt.dryRun {
			return `{"preview":true}`, nil
		}
		base, err := a.pageBase(ctx)
		if err != nil {
			return "", err
		}
		id := uuid.NewString()
		_, err = a.db.Exec(ctx, "INSERT INTO scheduled_web_pages(id,document) VALUES($1,$2)", id, doc)
		if err != nil {
			return "", err
		}
		rt.publishedURL = base + "/p/" + id
		return jsonString(map[string]any{"url": rt.publishedURL, "expiresInHours": 168}), nil
	case "generate_image":
		opts, err := a.parseGenerateImageToolArgs(ctx, rt, args)
		if err != nil {
			return "", err
		}
		if rt.dryRun {
			return `{"preview":true}`, nil
		}
		part, err := a.generateLimitedImageWithOptions(ctx, rt.conversationID, rt.senderID, rt.settings.ImageProfileID, opts)
		if err != nil {
			return "", err
		}
		rt.screenshot = &part
		return `{"ready":true}`, nil
	case "render_html_image":
		if rt.dryRun {
			return jsonString(map[string]any{"preview": true}), nil
		}
		part, err := a.htmlImage(ctx, str("html"))
		if err != nil {
			return "", err
		}
		rt.screenshot = &part
		return jsonString(map[string]any{"ready": true}), nil
	case "search_knowledge":
		q := str("query")
		if q == "" {
			return "", fmt.Errorf("query 必填")
		}
		text, hits, err := a.retrieve(ctx, rt.knowledgeBases, q, &rt.embeddings)
		if err != nil {
			return "", err
		}
		rt.hits = append(rt.hits, hits...)
		if text == "" {
			return `{"result":"没有检索到相关资料"}`, nil
		}
		return jsonString(map[string]any{"results": text}), nil
	case "get_model_price":
		if !rt.snapshotOK {
			return "", fmt.Errorf("网站数据暂不可用")
		}
		models := rt.snapshot.FindModels(str("model"), len(rt.snapshot.Models))
		if len(models) > 0 && strings.EqualFold(models[0].ModelName, str("model")) {
			models = models[:1]
		}
		if len(models) == 0 {
			return jsonString(map[string]any{"found": false, "message": "没有找到匹配的模型，请让用户确认模型名称", "groups": rt.snapshot.GroupList()}), nil
		}
		group := str("group")
		if group != "" {
			if _, ok := rt.snapshot.GroupRatio[group]; !ok {
				return "", fmt.Errorf("分组 %s 缺少倍率，暂不能报价", group)
			}
		}
		quotes := rt.snapshot.CustomerQuotes(models, group)
		quotes = quotes[:min(5, len(quotes))]
		if len(quotes) == 0 {
			return jsonString(map[string]any{"found": false, "message": "这些模型在所选分组没有可用报价", "groups": rt.snapshot.GroupList()}), nil
		}
		currency := "USD"
		factor := 1.0
		if strings.ContainsFunc(rt.question, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			currency = "CNY"
			factor = 7
		}
		display := make([]map[string]any, 0, len(quotes))
		for _, q := range quotes {
			display = append(display, q.Display(factor))
		}
		return jsonString(map[string]any{"found": true, "displayCurrency": currency, "displayQuotes": display, "unit": "比价和推荐只用 displayQuotes 中适用分组的最终价，并说明分组。未指定分组时列出各模型最低可用倍率对应的分组，用户需能使用该分组才能获得此价。Token 报价按输入单价、再按输出单价排序；按实际输入输出用量比较成本。不同计费单位不能直接比较。Token 单价按百万计。阶梯公式 baseBillingExpr 中 p/c/cr/cc 分别为输入、输出、缓存读取、缓存写入，系数为分组倍率前单价；按原条件选档并应用服务或时段系数，结果再乘 groupRatio 一次。视频费用为对应分辨率生成秒数乘输出秒价，加输入视频秒数乘输入秒价。视频、普通 Token 和按次单价已含分组倍率。unknown 表示价格待同步或规则不明。", "dataTime": rt.snapshot.FetchedAt, "possiblyStale": rt.snapshotStale, "note": rt.settings.LiveData.PriceNote}), nil
	case "get_service_status":
		g := str("granularity")
		if g == "" {
			g = "hour"
		}
		if g != "hour" && g != "day" {
			return "", fmt.Errorf("granularity 必须为 hour 或 day")
		}
		status, err := a.turnStatus(ctx, rt)
		if err != nil || status.ServiceStatus[g] == nil {
			return unavailableStatus(rt, "该时间范围的实时服务统计暂不可用")
		}
		w := status.ServiceStatus[g]

		recent := 0
		if v, ok := args["recent"]; ok {
			n, ok := v.(float64)
			if !ok || n < 1 || n > 24 || float64(int(n)) != n {
				return "", fmt.Errorf("recent 必须是 1 到 24 之间的整数")
			}
			recent = int(n)
		}
		result, err := w.Query(str("scope"), str("name"), recent)
		if err != nil {
			return "", err
		}
		rt.statusMetricsUsed = true
		result["queriedAt"] = status.FetchedAt
		result["possiblyStale"] = time.Since(time.Unix(w.GeneratedAt, 0)) >= 24*time.Hour
		return jsonString(result), nil
	case "get_group_status":
		status, err := a.turnStatus(ctx, rt)
		if err != nil || status.Errors["uptime"] != "" {
			if groups := rt.snapshot.GroupList(); len(groups) > 0 {
				return jsonString(map[string]any{"groups": groups, "groupsDataTime": rt.snapshot.FetchedAt, "message": "实时分组监控暂不可用", "statusImageAttached": rt.statusImage != nil}), nil
			}
			return unavailableStatus(rt, "实时分组监控暂不可用")
		}
		g := strings.ToLower(str("group"))
		var monitors []map[string]any
		for _, m := range status.Monitors {
			if g != "" && !strings.Contains(strings.ToLower(m.Name+" "+m.Category+" "+m.Group), g) {
				continue
			}
			monitors = append(monitors, map[string]any{"category": m.Category, "name": m.Name, "status": newapi.MonitorStatusText(m.Status), "uptime": m.Uptime})
		}
		rt.statusMetricsUsed = len(monitors) > 0 || rt.statusMetricsUsed
		return jsonString(map[string]any{"groups": rt.snapshot.GroupList(), "status": monitors, "dataTime": status.FetchedAt, "groupsDataTime": rt.snapshot.FetchedAt, "possiblyStale": false}), nil
	case "get_announcements":
		if !rt.snapshotOK {
			return "", fmt.Errorf("网站数据暂不可用")
		}
		limit := 3
		if v, ok := args["limit"].(float64); ok && v >= 1 && v <= 10 {
			limit = int(v)
		}
		anns := rt.snapshot.Announcements
		if len(anns) > limit {
			anns = anns[:limit]
		}
		return jsonString(map[string]any{"notice": rt.snapshot.Notice, "announcements": anns}), nil
	case "remember_user_fact":
		content := str("content")
		if content == "" {
			return "", fmt.Errorf("content 必填")
		}
		if privateMemory(content) {
			return "", fmt.Errorf("不能保存敏感信息")
		}
		// The post-reply evaluation reconciles the user's request with existing memories.
		return `{"queuedForPostReplyReview":true}`, nil
	case "handoff_to_human":
		if rt.dryRun {
			rt.handoff = true
			return `{"ok":true,"message":"已通知人工客服"}`, nil
		}

		_, err := a.handoffTurn(ctx, rt.botID, rt.conversationID, rt.senderID, rt.senderName, rt.messageID, str("reason"), rt.settings.HandoffPauseMinutes)
		if err != nil {
			return "", err
		}
		rt.handoff = true
		_, _ = a.db.Exec(ctx, "INSERT INTO system_alerts(kind,title,detail) VALUES('handoff',$1,$2::jsonb)", "用户请求人工："+firstNonEmpty(rt.senderName, rt.senderID), jsonString(map[string]any{"conversationId": rt.conversationID, "reason": str("reason")}))
		return `{"ok":true,"message":"已通知人工客服，告诉用户稍等即可"}`, nil
	}
	if t, ok := custom[call.Name]; ok {
		if rt.dryRun && strings.ToUpper(t.Config.Method) != "GET" {
			return `{"dryRun":true}`, nil
		}
		return a.callHTTPTool(ctx, t, args)
	}
	return "", fmt.Errorf("未知工具 %s", call.Name)
}

func (a *App) callHTTPTool(ctx context.Context, t customTool, args map[string]any) (string, error) {
	method := strings.ToUpper(t.Config.Method)
	if method == "" {
		method = http.MethodGet
	}
	timeout := time.Duration(t.Config.TimeoutSeconds) * time.Second
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 10 * time.Second
	}
	target := t.Config.URL
	used := map[string]bool{}
	for k, v := range args {
		ph := "{" + k + "}"
		if strings.Contains(target, ph) {
			target = strings.ReplaceAll(target, ph, url.PathEscape(fmt.Sprint(v)))
			used[k] = true
		}
	}
	var body io.Reader
	if method == http.MethodGet {
		u, err := url.Parse(target)
		if err != nil {
			return "", fmt.Errorf("工具 URL 无效")
		}
		q := u.Query()
		for k, v := range args {
			if !used[k] {
				q.Set(k, fmt.Sprint(v))
			}
		}
		u.RawQuery = q.Encode()
		target = u.String()
	} else {
		b, _ := json.Marshal(args)
		body = bytes.NewReader(b)
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, method, target, body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range t.Config.Headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("接口返回 HTTP %d: %s", resp.StatusCode, agent.TruncateRunes(string(data), 300))
	}
	return string(data), nil
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func toolSelected(rt *turnRuntime, name string) bool {
	if rt.recentStatus && isStatusTool(name) {
		return false
	}
	if name == "quote_previous_reply" && rt.conversationType == "group" {
		return false
	}
	if name == "generate_image" && rt.settings.ImageProfileID == "" {
		return false
	}
	return (rt.settings.ToolNames == nil || slices.Contains(rt.settings.ToolNames, name)) && (name != "remember_user_fact" || rt.settings.MemoryEnabled)
}
func unavailableStatus(rt *turnRuntime, reason string) (string, error) {
	if rt.statusImage != nil {
		return jsonString(map[string]any{"statusImageAttached": true, "message": reason}), nil
	}
	return "", fmt.Errorf("%s", reason)
}

func isStatusTool(name string) bool {
	return name == "get_service_status" || name == "get_group_status"
}

func statusPageTool(rt *turnRuntime, name string) bool {
	if !isStatusTool(name) {
		return false
	}
	switch rt.settings.LiveData.StatusImageStyle {
	case "off":
		return false
	case "page":
		return rt.settings.LiveData.StatusPageURL != ""
	default:
		return rt.settings.LiveData.Enabled && rt.settings.LiveData.BaseURL != ""
	}
}

func (a *App) parseGenerateImageToolArgs(ctx context.Context, rt *turnRuntime, args map[string]any) (imageGenOptions, error) {
	str := func(k string) string { v, _ := args[k].(string); return strings.TrimSpace(v) }
	opts := imageGenOptions{
		Prompt:        str("prompt"),
		Size:          str("size"),
		Quality:       str("quality"),
		Background:    str("background"),
		InputFidelity: str("input_fidelity"),
	}
	if opts.Prompt == "" {
		return opts, fmt.Errorf("请提供生图描述 prompt")
	}
	if b, ok := args["mask_invert"].(bool); ok {
		opts.MaskInvert = b
	}

	var refs []string
	appendRefs := func(raw any) {
		switch v := raw.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				refs = append(refs, s)
			}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					refs = append(refs, strings.TrimSpace(s))
				}
			}
		}
	}
	appendRefs(args["reference_images"])
	if len(refs) == 0 {
		appendRefs(args["images"])
	}
	if len(refs) == 0 {
		appendRefs(args["image"])
	}
	if len(refs) > maxReferenceEditImages {
		return opts, fmt.Errorf("reference_images 最多支持 %d 张参考图", maxReferenceEditImages)
	}

	maskRef := str("mask_image")
	if maskRef == "" {
		if m, ok := args["mask"].(string); ok {
			maskRef = strings.TrimSpace(m)
		}
	}

	parseRegions := func(raw any) ([]maskRegion, error) {
		if raw == nil {
			return nil, nil
		}
		encoded, err := json.Marshal(raw)
		if err != nil {
			return nil, err
		}
		var list []maskRegion
		if err := json.Unmarshal(encoded, &list); err == nil {
			return list, nil
		}
		var single maskRegion
		if err := json.Unmarshal(encoded, &single); err == nil && (single.Width > 0 || single.Height > 0) {
			return []maskRegion{single}, nil
		}
		return nil, fmt.Errorf("mask_regions 格式无效")
	}
	if rawRegions, ok := args["mask_regions"]; ok && rawRegions != nil {
		regions, err := parseRegions(rawRegions)
		if err != nil {
			return opts, err
		}
		opts.MaskRegions = regions
	} else if rawMask, ok := args["mask"]; ok && rawMask != nil && maskRef == "" {
		if _, isStr := rawMask.(string); !isStr {
			regions, err := parseRegions(rawMask)
			if err != nil {
				return opts, err
			}
			opts.MaskRegions = regions
		}
	}

	if len(refs) == 0 && (maskRef != "" || len(opts.MaskRegions) > 0) {
		return opts, fmt.Errorf("使用蒙版编辑时必须通过 reference_images 指定至少一张参考图")
	}

	if rt != nil && rt.dryRun {
		return opts, nil
	}

	for _, ref := range refs {
		img, err := a.resolveToolImageRef(ctx, rt, ref)
		if err != nil {
			return opts, err
		}
		opts.Images = append(opts.Images, img)
	}
	if maskRef != "" {
		maskImg, err := a.resolveToolImageRef(ctx, rt, maskRef)
		if err != nil {
			return opts, fmt.Errorf("蒙版图解析失败: %w", err)
		}
		opts.Mask = &maskImg
	}
	return opts, nil
}

func normalizeToolImageID(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "[图片")
	s = strings.TrimPrefix(s, "图片")
	s = strings.Trim(s, " []#")
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "img_") {
		return lower
	}
	if len(lower) > 0 {
		allDigits := true
		for _, r := range lower {
			if r < '0' || r > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return "img_" + lower
		}
	}
	return s
}

func (a *App) resolveToolImageRef(ctx context.Context, rt *turnRuntime, ref string) (imageFileInput, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return imageFileInput{}, fmt.Errorf("图片引用不能为空")
	}
	if rt != nil && len(rt.imageCatalog) > 0 {
		id := normalizeToolImageID(trimmed)
		if asset, ok := rt.imageCatalog[id]; ok {
			var data []byte
			var err error
			if asset.StorageKey != "" && a.images != nil {
				data, err = a.images.Read(ctx, asset.StorageKey)
			} else if asset.MessageID != "" && a.db != nil {
				data, _, err = a.loadOrCacheMessageImage(ctx, asset.MessageID, asset.PartIndex)
			} else {
				err = fmt.Errorf("图片文件不可用")
			}
			if err != nil {
				return imageFileInput{}, fmt.Errorf("读取图片 %s 失败: %w", id, err)
			}
			ct := asset.ContentType
			if imageExtension(ct) == "" {
				ct = http.DetectContentType(data)
			}
			name := asset.Filename
			if name == "" {
				name = id + imageExtension(ct)
			}
			return imageFileInput{Filename: name, ContentType: ct, Data: data}, nil
		}
	}
	if parsed, err := url.Parse(trimmed); err == nil && validateImageURL(parsed) == nil {
		data, ct, ext, dlErr := downloadImage(ctx, a.imageClient(), trimmed)
		if dlErr != nil {
			return imageFileInput{}, fmt.Errorf("下载参考图片失败: %w", dlErr)
		}
		return imageFileInput{Filename: outboundImageFilename("", trimmed, ext), ContentType: ct, Data: data}, nil
	}
	if rt != nil && len(rt.imageOrder) > 0 {
		return imageFileInput{}, fmt.Errorf("未找到图片 %q，当前上下文可用图片编号：%s", ref, strings.Join(rt.imageOrder, ", "))
	}
	return imageFileInput{}, fmt.Errorf("未找到图片 %q，当前 24 小时内会话中没有可引用的图片", ref)
}
