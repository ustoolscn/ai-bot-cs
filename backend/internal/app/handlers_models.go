package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type modelInput struct {
	Provider                  string          `json:"provider"`
	ProxyID                   json.RawMessage `json:"proxyId"`
	PricePerImage             json.RawMessage `json:"pricePerImage"`
	InputPricePerMillion      json.RawMessage `json:"inputPricePerMillion"`
	OutputPricePerMillion     json.RawMessage `json:"outputPricePerMillion"`
	CacheReadPricePerMillion  json.RawMessage `json:"cacheReadPricePerMillion"`
	CacheWritePricePerMillion json.RawMessage `json:"cacheWritePricePerMillion"`
	Name                      string          `json:"name"`
	Kind                      string          `json:"kind"`
	BaseURL                   string          `json:"baseUrl"`
	APIKey                    string          `json:"apiKey"`
	Model                     string          `json:"model"`
	Dimension                 *int            `json:"dimension"`
	Enabled                   *bool           `json:"enabled"`
	IsDefault                 bool            `json:"isDefault"`
	WebSearchMode             string          `json:"webSearchMode"`
	ReasoningEffort           string          `json:"reasoningEffort"`
	ExtraBody                 map[string]any  `json:"extraBody"`
}

func (a *App) listModels(c *gin.Context) {
	queryList(c, a, `SELECT id::text,proxy_id::text AS "proxyId",provider,name,kind,base_url AS "baseUrl",model,dimension,enabled,is_default AS "isDefault",api_key_enc<>'' AS "hasApiKey",web_search_mode AS "webSearchMode",reasoning_effort AS "reasoningEffort",extra_body AS "extraBody",price_per_image AS "pricePerImage",input_price AS "inputPricePerMillion",output_price AS "outputPricePerMillion",cache_read_price AS "cacheReadPricePerMillion",cache_write_price AS "cacheWritePricePerMillion",created_at AS "createdAt" FROM model_profiles ORDER BY kind,name`)
}

func (a *App) saveModel(c *gin.Context) {
	var in modelInput
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "invalid_request", "模型配置格式无效")
		return
	}
	if err := in.applyProvider(); err != nil {
		fail(c, 400, "invalid_request", err.Error())
		return
	}
	if in.Name == "" || in.BaseURL == "" || in.Model == "" || (in.Kind != "chat" && in.Kind != "embedding" && in.Kind != "image" && in.Kind != "decision") {
		fail(c, 400, "invalid_request", "模型配置不完整")
		return
	}
	if in.Provider == "google" && (in.Model != "gemini-embedding-2" || (in.Dimension != nil && (*in.Dimension < 128 || *in.Dimension > 3072))) {
		fail(c, 400, "invalid_request", "Google 渠道支持 gemini-embedding-2，维度范围为 128 至 3072")
		return
	}
	if in.Kind == "image" || in.Kind == "decision" {
		in.Dimension = nil
	}
	if in.Kind == "decision" {
		// TypeSafe reports output tokens for usage but charges only for input.
		in.OutputPricePerMillion = json.RawMessage("0")
	}
	rates := []json.RawMessage{in.InputPricePerMillion, in.OutputPricePerMillion, in.CacheReadPricePerMillion, in.CacheWritePricePerMillion, in.PricePerImage}
	for _, raw := range rates {
		var price *float64
		if raw != nil && (json.Unmarshal(raw, &price) != nil || (price != nil && *price < 0)) {
			fail(c, 400, "invalid_price", "单价必须是非负数或 null")
			return
		}
	}
	if in.Kind == "chat" {
		in.Dimension = nil
		if in.WebSearchMode == "" {
			in.WebSearchMode = "disabled"
		}
		if in.ReasoningEffort == "" {
			in.ReasoningEffort = "default"
		}
		switch in.ReasoningEffort {
		case "default", "none", "minimal", "low", "medium", "high":
		default:
			fail(c, 400, "invalid_request", "思考等级无效")
			return
		}
	} else {
		in.WebSearchMode = "disabled"
		in.ReasoningEffort = "default"
		in.ExtraBody = nil
	}
	if in.ExtraBody == nil {
		in.ExtraBody = map[string]any{}
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	id := c.Param("id")
	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "保存失败")
		return
	}
	defer tx.Rollback(c)
	if id != "" {
		var bound bool
		err = tx.QueryRow(c, `SELECT EXISTS(SELECT FROM knowledge_bases k WHERE k.embedding_profile_id=p.id) AND (provider<>$2 OR model<>$3 OR dimension IS DISTINCT FROM $4::int OR kind<>$5 OR base_url<>$6) FROM model_profiles p WHERE id=$1 FOR UPDATE`, id, in.Provider, in.Model, in.Dimension, in.Kind, strings.TrimRight(in.BaseURL, "/")).Scan(&bound)
		if err != nil {
			fail(c, 400, "invalid_model", "无法读取要更新的模型配置")
			return
		}
		if bound {
			fail(c, 409, "profile_in_use", "该配置已绑定知识库，请新建模型配置并切换知识库以重建索引")
			return
		}
	}
	if id != "" && in.APIKey == "" {
		var savedBase string
		if err := tx.QueryRow(c, "SELECT base_url FROM model_profiles WHERE id=$1 FOR UPDATE", id).Scan(&savedBase); err != nil {
			fail(c, 400, "invalid_model", "无法读取要更新的模型配置")
			return
		}
		if strings.TrimRight(in.BaseURL, "/") != strings.TrimRight(savedBase, "/") {
			fail(c, 400, "invalid_request", "更换服务地址时请填写对应的 API Key")
			return
		}
	}
	if in.IsDefault {
		_, _ = tx.Exec(c, "UPDATE model_profiles SET is_default=false WHERE kind=$1", in.Kind)
	}
	if id == "" {
		if in.APIKey == "" {
			fail(c, 400, "invalid_request", "API Key 必填")
			return
		}
		enc, _ := a.cipher.Encrypt(in.APIKey)
		err = tx.QueryRow(c, "INSERT INTO model_profiles(name,kind,base_url,api_key_enc,model,dimension,enabled,is_default,web_search_mode,reasoning_effort,extra_body,provider) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id::text", in.Name, in.Kind, strings.TrimRight(in.BaseURL, "/"), enc, in.Model, in.Dimension, enabled, in.IsDefault, in.WebSearchMode, in.ReasoningEffort, in.ExtraBody, in.Provider).Scan(&id)
	} else if in.APIKey != "" {
		enc, _ := a.cipher.Encrypt(in.APIKey)
		_, err = tx.Exec(c, "UPDATE model_profiles SET name=$1,kind=$2,base_url=$3,api_key_enc=$4,model=$5,dimension=$6,enabled=$7,is_default=$8,web_search_mode=$9,reasoning_effort=$10,extra_body=$11,provider=$13,updated_at=now() WHERE id=$12", in.Name, in.Kind, strings.TrimRight(in.BaseURL, "/"), enc, in.Model, in.Dimension, enabled, in.IsDefault, in.WebSearchMode, in.ReasoningEffort, in.ExtraBody, id, in.Provider)
	} else {
		_, err = tx.Exec(c, "UPDATE model_profiles SET name=$1,kind=$2,base_url=$3,model=$4,dimension=$5,enabled=$6,is_default=$7,web_search_mode=$8,reasoning_effort=$9,extra_body=$10,provider=$12,updated_at=now() WHERE id=$11", in.Name, in.Kind, strings.TrimRight(in.BaseURL, "/"), in.Model, in.Dimension, enabled, in.IsDefault, in.WebSearchMode, in.ReasoningEffort, in.ExtraBody, id, in.Provider)
	}
	if err == nil && in.ProxyID != nil {
		var proxy string
		if json.Unmarshal(in.ProxyID, &proxy) != nil || (proxy != "" && uuid.Validate(proxy) != nil) {
			fail(c, 400, "invalid_proxy", "代理 ID 无效")
			return
		}
		if _, err = tx.Exec(c, "UPDATE model_profiles SET proxy_id=NULLIF($2::text,'')::uuid WHERE id=$1", id, proxy); err != nil {
			fail(c, 400, "invalid_proxy", "所选代理不存在")
			return
		}
	}
	var savedRates [5]*float64
	if err == nil {
		err = tx.QueryRow(c, `UPDATE model_profiles SET
			input_price=(coalesce($2::jsonb,to_jsonb(input_price)) #>> '{}')::float8,
			output_price=(coalesce($3::jsonb,to_jsonb(output_price)) #>> '{}')::float8,
			cache_read_price=(coalesce($4::jsonb,to_jsonb(cache_read_price)) #>> '{}')::float8,
			cache_write_price=(coalesce($5::jsonb,to_jsonb(cache_write_price)) #>> '{}')::float8,
			price_per_image=(coalesce($6::jsonb,to_jsonb(price_per_image)) #>> '{}')::float8
			WHERE id=$1 RETURNING input_price,output_price,cache_read_price,cache_write_price,price_per_image`, id, rates[0], rates[1], rates[2], rates[3], rates[4]).Scan(&savedRates[0], &savedRates[1], &savedRates[2], &savedRates[3], &savedRates[4])
	}
	if err != nil {
		fail(c, 500, "database_error", "保存模型失败")
		return
	}
	if err = tx.Commit(c); err != nil {
		fail(c, 500, "database_error", "保存模型失败")
		return
	}
	ok(c, gin.H{"id": id, "inputPricePerMillion": savedRates[0], "outputPricePerMillion": savedRates[1], "cacheReadPricePerMillion": savedRates[2], "cacheWritePricePerMillion": savedRates[3], "pricePerImage": savedRates[4]})
}

func (a *App) deleteModel(c *gin.Context) {
	_, err := a.db.Exec(c, "DELETE FROM model_profiles WHERE id=$1", c.Param("id"))
	if err != nil {
		fail(c, 409, "delete_failed", "模型正在使用中")
		return
	}
	ok(c, gin.H{"deleted": true})
}

func (a *App) loadModel(ctx context.Context, id string) (*openai.Client, string, error) {
	cl, kind, _, _, err := a.loadModelDetails(ctx, id)
	return cl, kind, err
}

func (a *App) loadModelDetails(ctx context.Context, id string) (*openai.Client, string, string, *int, error) {
	return a.readModelProfile(ctx, id, false)
}

func (a *App) readModelProfile(ctx context.Context, id string, includeDisabled bool) (*openai.Client, string, string, *int, error) {
	var base, keyEnc, model, kind, webSearchMode, reasoningEffort string
	var dimension *int
	var proxyID, provider string
	var extraBodyRaw []byte
	err := a.db.QueryRow(ctx, "SELECT base_url,api_key_enc,model,kind,dimension,web_search_mode,reasoning_effort,extra_body,provider,COALESCE(proxy_id::text,'') FROM model_profiles WHERE id=$1 AND (enabled OR $2)", id, includeDisabled).Scan(&base, &keyEnc, &model, &kind, &dimension, &webSearchMode, &reasoningEffort, &extraBodyRaw, &provider, &proxyID)
	if err != nil {
		return nil, "", "", nil, err
	}
	key, err := a.cipher.Decrypt(keyEnc)
	if err != nil {
		return nil, "", "", nil, err
	}
	settings, err := a.runtimeSettings(ctx)
	if err != nil {
		return nil, "", "", nil, fmt.Errorf("读取运行时设置失败: %w", err)
	}
	client := openai.New(base, key, model, time.Duration(settings.AIRequestTimeoutSeconds)*time.Second)
	client.HTTP.Transport, err = a.proxyTransport(ctx, proxyID)
	if err != nil {
		return nil, "", "", nil, err
	}
	if proxy, ok := client.HTTP.Transport.(authenticatedProxyTransport); ok {
		client.RedactProxyCredentials = proxy.redactor
	}
	client.Provider = provider
	client.WebSearchMode = webSearchMode
	client.ReasoningEffort = reasoningEffort
	if len(extraBodyRaw) > 0 {
		_ = json.Unmarshal(extraBodyRaw, &client.ExtraBody)
	}
	if client.ExtraBody == nil {
		client.ExtraBody = map[string]any{}
	}
	if kind == "chat" {
		switch webSearchMode {
		case "qwen":
			client.ExtraBody["enable_search"] = true
		case "openai":
			client.ExtraBody["web_search_options"] = map[string]any{}
		case "responses":
			client.UseResponses = true
		}
	}
	if dimension != nil && *dimension > 0 {
		client.Dimensions = *dimension
	}
	return client, kind, model, dimension, nil
}

func (a *App) testModel(c *gin.Context) {
	var in struct {
		WebSearch    *bool  `json:"webSearch"`
		Input        string `json:"input"`
		SystemPrompt string `json:"systemPrompt"`
		Size         string `json:"size"`
		Quality      string `json:"quality"`
		Background   string `json:"background"`
	}
	isMultipart := strings.HasPrefix(strings.ToLower(c.GetHeader("Content-Type")), "multipart/form-data")
	var imgOpts imageGenOptions
	if isMultipart {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, (maxReferenceEditImages+2)*maxInboundImageSize)
		if err := c.Request.ParseMultipartForm(16 << 20); err != nil {
			fail(c, 400, "invalid_request", "测试图片表单无效或体积过大")
			return
		}
		defer c.Request.MultipartForm.RemoveAll()
		in.Input = c.PostForm("input")
		in.Size = strings.TrimSpace(c.PostForm("size"))
		in.Quality = strings.TrimSpace(c.PostForm("quality"))
		in.Background = strings.TrimSpace(c.PostForm("background"))
		imgOpts.Size = in.Size
		imgOpts.Quality = in.Quality
		imgOpts.Background = in.Background
		imgOpts.InputFidelity = strings.TrimSpace(c.PostForm("inputFidelity"))
		imgOpts.MaskInvert = strings.EqualFold(strings.TrimSpace(c.PostForm("maskInvert")), "true")
		if rawRegions := strings.TrimSpace(c.PostForm("maskRegions")); rawRegions != "" {
			if err := json.Unmarshal([]byte(rawRegions), &imgOpts.MaskRegions); err != nil {
				fail(c, 400, "invalid_request", "maskRegions JSON 格式无效")
				return
			}
		}
		if c.Request.MultipartForm != nil {
			files := append(c.Request.MultipartForm.File["images"], c.Request.MultipartForm.File["image"]...)
			if len(files) > maxReferenceEditImages {
				fail(c, 400, "invalid_request", fmt.Sprintf("参考图最多上传 %d 张", maxReferenceEditImages))
				return
			}
			for _, fh := range files {
				if fh.Size > maxInboundImageSize {
					fail(c, 400, "invalid_request", "单张参考图不能超过 10 MB")
					return
				}
				f, openErr := fh.Open()
				if openErr != nil {
					fail(c, 400, "invalid_request", "读取参考图失败")
					return
				}
				b, readErr := io.ReadAll(io.LimitReader(f, maxInboundImageSize+1))
				f.Close()
				if readErr != nil || len(b) > maxInboundImageSize {
					fail(c, 400, "invalid_request", "参考图读取失败或超过 10 MB")
					return
				}
				imgOpts.Images = append(imgOpts.Images, imageFileInput{Filename: fh.Filename, ContentType: fh.Header.Get("Content-Type"), Data: b})
			}
			if masks := c.Request.MultipartForm.File["mask"]; len(masks) > 0 {
				fh := masks[0]
				if fh.Size > maxInboundImageSize {
					fail(c, 400, "invalid_request", "蒙版图片不能超过 10 MB")
					return
				}
				f, openErr := fh.Open()
				if openErr != nil {
					fail(c, 400, "invalid_request", "读取蒙版图片失败")
					return
				}
				b, readErr := io.ReadAll(io.LimitReader(f, maxInboundImageSize+1))
				f.Close()
				if readErr != nil || len(b) > maxInboundImageSize {
					fail(c, 400, "invalid_request", "蒙版图片读取失败或超过 10 MB")
					return
				}
				imgOpts.Mask = &imageFileInput{Filename: fh.Filename, ContentType: fh.Header.Get("Content-Type"), Data: b}
			}
		}
	} else if err := c.ShouldBindJSON(&in); err != nil && !errors.Is(err, io.EOF) {
		fail(c, 400, "invalid_request", "测试参数格式无效")
		return
	}
	searchTest := in.WebSearch != nil && *in.WebSearch
	cl, kind, model, dimension, err := a.readModelProfile(c, c.Param("id"), searchTest)
	if err != nil {
		fail(c, 404, "not_found", "模型不存在")
		return
	}
	if searchTest && (kind != "chat" || cl.WebSearchMode == "disabled") {
		fail(c, 400, "invalid_request", "请为对话模型开启联网搜索")
		return
	}
	// The Qwen compatible endpoint only includes source evidence when requested.
	if searchTest && cl.WebSearchMode == "qwen" {
		options, _ := cl.ExtraBody["search_options"].(map[string]any)
		if options == nil {
			options = map[string]any{}
		}
		options["enable_source"] = true
		cl.ExtraBody["search_options"] = options
	}
	started := time.Now()
	if kind == "decision" {
		state := map[string]string{"当前消息": firstNonEmpty(strings.TrimSpace(in.Input), "客服你好，我的订单支付失败了，请帮忙看看。")}
		res, err := cl.TypeSafeDecision(c, state, replyQuestions)
		elapsed := time.Since(started).Milliseconds()
		a.recordModelCall(c, "", "", c.Param("id"), "decision_test", res, elapsed, err)
		if err != nil {
			fail(c, 502, "model_error", err.Error())
			return
		}
		ok(c, gin.H{"kind": kind, "model": model, "content": res.Content, "decision": json.RawMessage(res.Content), "inputTokens": res.InputTokens, "outputTokens": res.OutputTokens, "latencyMs": elapsed})
		return
	}
	if kind == "image" {
		imgOpts.Prompt = firstNonEmpty(strings.TrimSpace(in.Input), "画一个蓝色圆形，白色背景。")
		if !isMultipart {
			imgOpts.Size = strings.TrimSpace(in.Size)
			imgOpts.Quality = strings.TrimSpace(in.Quality)
			imgOpts.Background = strings.TrimSpace(in.Background)
		}
		data, typ, err := a.requestImageWithOptions(c, cl, imgOpts)
		if err != nil {
			fail(c, 502, "model_error", err.Error())
			return
		}
		a.recordModelCall(c, "", "", c.Param("id"), "image", domain.ChatResult{}, time.Since(started).Milliseconds(), nil)
		endpoint := "/images/generations"
		if len(imgOpts.Images) > 0 {
			endpoint = "/images/edits"
		}
		ok(c, gin.H{"kind": kind, "model": model, "content": "已生成一张测试图片。", "contentType": typ, "imageUrl": "data:" + typ + ";base64," + base64.StdEncoding.EncodeToString(data), "sizeBytes": len(data), "latencyMs": time.Since(started).Milliseconds(), "endpoint": endpoint, "referenceCount": len(imgOpts.Images), "usedMask": imgOpts.Mask != nil || len(imgOpts.MaskRegions) > 0})
		return
	}
	if kind == "embedding" {
		if strings.TrimSpace(in.Input) == "" {
			in.Input = "连接测试"
		}
		var vectors [][]float32
		vectors, err = a.embed(c, cl, c.Param("id"), "embedding", []string{in.Input})
		if err == nil && len(vectors) != 1 {
			err = fmt.Errorf("Embedding 接口返回向量数量异常：期望 1，实际 %d", len(vectors))
		}
		if err == nil && dimension != nil && len(vectors[0]) != *dimension {
			err = fmt.Errorf("Embedding 维度不匹配：配置为 %d，实际返回 %d", *dimension, len(vectors[0]))
		}
		if err != nil {
			fail(c, 502, "model_error", err.Error())
			return
		}
		preview := vectors[0]
		if len(preview) > 12 {
			preview = preview[:12]
		}
		ok(c, gin.H{"kind": kind, "model": model, "dimensions": len(vectors[0]), "vectorPreview": preview, "latencyMs": time.Since(started).Milliseconds()})
		return
	}
	if strings.TrimSpace(in.Input) == "" {
		if searchTest {
			in.Input = "请联网搜索最近一次 DeepSeek 官方模型更新，并引用官方来源。"
		} else {
			in.Input = "请只回复：连接测试成功"
		}
	}
	messages := make([]domain.ChatMessage, 0, 2)
	if strings.TrimSpace(in.SystemPrompt) != "" {
		messages = append(messages, domain.ChatMessage{Role: "system", Content: in.SystemPrompt})
	}
	messages = append(messages, domain.ChatMessage{Role: "user", Content: in.Input})
	result, err := cl.ChatWith(c, messages, domain.ChatOptions{DisableWebSearch: in.WebSearch != nil && !*in.WebSearch})
	a.recordModelCall(c, "", "", c.Param("id"), "chat_test", result, time.Since(started).Milliseconds(), err)
	if err != nil {
		fail(c, 502, "model_error", err.Error())
		return
	}
	ok(c, gin.H{"kind": kind, "model": model, "content": result.Content, "searched": result.Searched, "searchQueries": result.SearchQueries, "sources": result.Sources, "inputTokens": result.InputTokens, "outputTokens": result.OutputTokens, "latencyMs": time.Since(started).Milliseconds()})
}
