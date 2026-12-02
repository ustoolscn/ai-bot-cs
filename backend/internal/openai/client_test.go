package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ai-bot/backend/internal/domain"
)

func TestChatAndEmbedding(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Errorf("missing authorization")
		}
		switch r.URL.Path {
		case "/v1/chat/completions":
			var request map[string]any
			_ = json.NewDecoder(r.Body).Decode(&request)
			if request["enable_search"] != true {
				t.Errorf("enable_search=%v", request["enable_search"])
			}
			if request["reasoning_effort"] != "low" {
				t.Errorf("reasoning_effort=%v", request["reasoning_effort"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": "OK"}}}, "usage": map[string]int{"prompt_tokens": 2, "completion_tokens": 1}})
		case "/v1/embeddings":
			var request map[string]any
			_ = json.NewDecoder(r.Body).Decode(&request)
			if request["dimensions"] != float64(2) {
				t.Errorf("dimensions=%v", request["dimensions"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"index": 0, "embedding": []float32{0.1, 0.2}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer s.Close()
	c := New(s.URL+"/v1", "key", "test", time.Second)
	c.Dimensions = 2
	c.ReasoningEffort = "low"
	c.ExtraBody = map[string]any{"enable_search": true}
	chat, err := c.Chat(context.Background(), []domain.ChatMessage{{Role: "user", Content: "hi"}})
	if err != nil || chat.Content != "OK" || chat.InputTokens != 2 {
		t.Fatalf("chat=%+v err=%v", chat, err)
	}
	v, err := c.Embed(context.Background(), []string{"hi"})
	if err != nil || len(v) != 1 || len(v[0]) != 2 {
		t.Fatalf("embedding=%v err=%v", v, err)
	}
}

func TestNonJSONResponseExplainsBaseURL(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html>wrong route</html>"))
	}))
	defer s.Close()
	c := New(s.URL, "", "test", time.Second)
	_, err := c.Embed(context.Background(), []string{"test"})
	if err == nil {
		t.Fatal("expected decode error")
	}
	message := err.Error()
	for _, want := range []string{"模型接口返回非 JSON", "text/html", "wrong route", "/v1"} {
		if !strings.Contains(message, want) {
			t.Fatalf("error %q missing %q", message, want)
		}
	}
}

func TestHTTPStatusErrorCanBeClassified(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":"content moderation"}`, http.StatusForbidden)
	}))
	defer s.Close()

	c := New(s.URL, "", "test", time.Second)
	_, err := c.Chat(context.Background(), []domain.ChatMessage{{Role: "user", Content: "blocked"}})
	if err == nil || !IsHTTPStatus(err, http.StatusForbidden) {
		t.Fatalf("expected classifiable 403 error, got %v", err)
	}
	if IsHTTPStatus(err, http.StatusTooManyRequests) {
		t.Fatalf("403 error must not be classified as 429: %v", err)
	}
}

func TestResponsesWebSearch(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/responses" {
			http.NotFound(w, r)
			return
		}
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		tools, _ := request["tools"].([]any)
		if len(tools) != 1 || tools[0].(map[string]any)["type"] != "web_search" {
			t.Fatalf("unexpected tools: %#v", request["tools"])
		}
		if request["instructions"] != "使用最新信息回答。" {
			t.Fatalf("unexpected instructions: %#v", request["instructions"])
		}
		reasoning, _ := request["reasoning"].(map[string]any)
		if reasoning["effort"] != "high" {
			t.Fatalf("unexpected reasoning: %#v", request["reasoning"])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"output": []any{map[string]any{
				"type":    "message",
				"content": []any{map[string]any{"type": "output_text", "text": "联网搜索结果"}},
			}},
			"usage": map[string]any{"input_tokens": 8, "output_tokens": 4, "total_tokens": 12},
		})
	}))
	defer s.Close()

	c := New(s.URL+"/v1", "key", "gpt-test", time.Second)
	c.UseResponses = true
	c.ReasoningEffort = "high"
	result, err := c.Chat(context.Background(), []domain.ChatMessage{
		{Role: "system", Content: "使用最新信息回答。"},
		{Role: "user", Content: "今天有什么新闻？"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Content != "联网搜索结果" || result.InputTokens != 8 || result.OutputTokens != 4 {
		t.Fatalf("unexpected result: %#v", result)
	}
}

func TestChatCompletionsImageInput(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		messages := request["messages"].([]any)
		content := messages[0].(map[string]any)["content"].([]any)
		if content[0].(map[string]any)["text"] != "这是什么？" {
			t.Fatalf("unexpected text part: %#v", content)
		}
		image := content[1].(map[string]any)
		if image["type"] != "image_url" {
			t.Fatalf("unexpected image part: %#v", image)
		}
		imageURL := image["image_url"].(map[string]any)
		if imageURL["url"] != "data:image/png;base64,aW1hZ2U=" || imageURL["detail"] != "high" {
			t.Fatalf("unexpected image_url: %#v", imageURL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "图片内容"}}}})
	}))
	defer s.Close()

	c := New(s.URL, "", "vision-model", time.Second)
	result, err := c.Chat(context.Background(), []domain.ChatMessage{{
		Role: "user", Content: "这是什么？",
		Parts: []domain.ChatContentPart{{Type: "image", DataURL: "data:image/png;base64,aW1hZ2U=", Detail: "high"}},
	}})
	if err != nil || result.Content != "图片内容" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
}

func TestResponsesImageInput(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request map[string]any
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		input := request["input"].([]any)
		content := input[0].(map[string]any)["content"].([]any)
		image := content[1].(map[string]any)
		if image["type"] != "input_image" || image["image_url"] != "data:image/jpeg;base64,aW1hZ2U=" || image["detail"] != "auto" {
			t.Fatalf("unexpected responses image: %#v", image)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"output_text": "识别完成"})
	}))
	defer s.Close()

	c := New(s.URL, "", "vision-model", time.Second)
	c.UseResponses = true
	result, err := c.Chat(context.Background(), []domain.ChatMessage{{
		Role: "user", Content: "描述图片",
		Parts: []domain.ChatContentPart{{Type: "image", DataURL: "data:image/jpeg;base64,aW1hZ2U="}},
	}})
	if err != nil || result.Content != "识别完成" {
		t.Fatalf("result=%#v err=%v", result, err)
	}
}

func TestCacheTokenUsageAcrossAPIs(t *testing.T) {
	for _, tc := range []struct {
		raw                string
		input, read, write int
	}{
		{`{"input_tokens":100,"input_tokens_details":{"cached_tokens":80,"cache_write_tokens":5}}`, 100, 80, 5},
		{`{"prompt_tokens":100,"prompt_cache_hit_tokens":80,"cache_creation_input_tokens":5}`, 100, 80, 5},
		{`{"input_tokens":15,"cache_read_input_tokens":80,"cache_creation_input_tokens":5}`, 100, 80, 5},
		{`{"prompt_tokens":12}`, 12, 0, 0},
	} {
		var usage tokenUsage
		if err := json.Unmarshal([]byte(tc.raw), &usage); err != nil {
			t.Fatal(err)
		}
		r := usage.result()
		if r.InputTokens != tc.input || r.CachedInputTokens != tc.read || r.CacheWriteTokens != tc.write {
			t.Fatalf("%s => %+v", tc.raw, r)
		}
	}
}

func TestAssistantHistoryImagesAndDeepSeekCarryOver(t *testing.T) {
	imgPart := domain.ChatContentPart{Type: "image", DataURL: "data:image/png;base64,aW1hZ2U="}
	history := []domain.ChatMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Content: "历史图 [图片 img_1]", Parts: []domain.ChatContentPart{{Type: "text", Text: "[图片 img_1]"}, imgPart}},
		{Role: "assistant", Content: "已生成 [图片 img_2]", Parts: []domain.ChatContentPart{{Type: "text", Text: "[图片 img_2]"}, imgPart}},
		{Role: "user", Content: "再改一下"},
	}

	t.Run("completions moves assistant images to user role", func(t *testing.T) {
		var req map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}}}})
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "gpt-vision", time.Second)
		if _, err := c.Chat(context.Background(), history); err != nil {
			t.Fatal(err)
		}
		msgs := req["messages"].([]any)
		for _, raw := range msgs {
			m := raw.(map[string]any)
			if m["role"] == "assistant" {
				if _, isStr := m["content"].(string); !isStr {
					t.Fatalf("assistant message must stay plain text on wire: %#v", m)
				}
			}
		}
		rawJSON, _ := json.Marshal(msgs)
		if strings.Count(string(rawJSON), `"type":"image_url"`) != 2 {
			t.Fatalf("expected both user and assistant history images on wire, got: %s", rawJSON)
		}
	})

	t.Run("responses moves assistant images to user role", func(t *testing.T) {
		var req map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{"output_text": "ok"})
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "gpt-vision", time.Second)
		c.UseResponses = true
		if _, err := c.Chat(context.Background(), history); err != nil {
			t.Fatal(err)
		}
		input := req["input"].([]any)
		for _, raw := range input {
			m := raw.(map[string]any)
			if m["role"] == "assistant" {
				if _, isStr := m["content"].(string); !isStr {
					t.Fatalf("responses assistant message must stay plain text: %#v", m)
				}
			}
		}
		rawJSON, _ := json.Marshal(input)
		if strings.Count(string(rawJSON), `"input_image"`) != 2 {
			t.Fatalf("expected 2 input_image items in responses input, got: %s", rawJSON)
		}
	})

	t.Run("deepseek flattens history text while keeping history images", func(t *testing.T) {
		var req map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "ok"}}}})
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "deepseek-flash", time.Second)
		if _, err := c.Chat(context.Background(), history); err != nil {
			t.Fatal(err)
		}
		rawJSON, _ := json.Marshal(req["messages"])
		if strings.Count(string(rawJSON), `"type":"image_url"`) != 2 {
			t.Fatalf("expected deepseek merged user message to preserve 2 history images, got: %s", rawJSON)
		}
		if !strings.Contains(string(rawJSON), "均非当前消息本轮新发") || !strings.Contains(string(rawJSON), "本轮未附带新图片") {
			t.Fatalf("expected deepseek merged user message to separate history images from image-less current turn, got: %s", rawJSON)
		}
	})
}

func TestMultiSpeakerReplyTargetAndDeepSeekAttribution(t *testing.T) {
	imgPart := domain.ChatContentPart{Type: "image", DataURL: "data:image/png;base64,aW1hZ2U="}
	messages := []domain.ChatMessage{
		{Role: "system", Content: "sys"},
		{Role: "user", Name: "张三", Content: "[15:00] 张三: 401 报错 [图片 img_1]", Parts: []domain.ChatContentPart{{Type: "text", Text: "[图片 img_1｜发送者：张三（其他群友历史发送，非当前发言人）｜15:00]"}, imgPart}},
		{Role: "user", Name: "李四", Content: "[15:01] 李四（当前发言人）: 怎么充值"},
		{Role: "assistant", ReplyTo: "张三", Content: "401 请检查 Key。"},
		{Role: "assistant", ReplyTo: "张三", Content: "补充：也可以重新生成。"},
		{Role: "user", Name: "李四", Content: "【当前待回复群消息｜发言人：李四｜本轮未附带图片】\n李四: 我问的是微信能充吗"},
	}

	t.Run("completions inserts reply-target cue only once for interleaved assistant parts", func(t *testing.T) {
		var req map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "可以"}}}})
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "gpt-vision", time.Second)
		if _, err := c.Chat(context.Background(), messages); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(req["messages"])
		if strings.Count(string(raw), "（以下为机器人对 张三 的历史回复）") != 1 {
			t.Fatalf("expected exactly one reply-target cue for multi-part assistant reply, got: %s", raw)
		}
	})

	t.Run("responses inserts reply-target cue for interleaved assistant reply", func(t *testing.T) {
		var req map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{"output_text": "可以"})
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "gpt-vision", time.Second)
		c.UseResponses = true
		if _, err := c.Chat(context.Background(), messages); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(req["input"])
		if strings.Count(string(raw), "（以下为机器人对 张三 的历史回复）") != 1 {
			t.Fatalf("expected exactly one reply-target cue in responses input, got: %s", raw)
		}
	})

	t.Run("deepseek preserves speaker names and reply target without generic user prefix", func(t *testing.T) {
		var req map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": "可以"}}}})
		}))
		defer srv.Close()
		c := New(srv.URL, "k", "deepseek-chat", time.Second)
		if _, err := c.Chat(context.Background(), messages); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(req["messages"])
		s := string(raw)
		for _, want := range []string{
			"机器人（回复 张三）：401 请检查 Key。",
			"[15:00] 张三: 401 报错 [图片 img_1]",
			"【当前待回复群消息｜发言人：李四｜本轮未附带图片】",
			"当前发言人（李四）本轮未附带新图片",
		} {
			if !strings.Contains(s, want) {
				t.Fatalf("deepseek payload missing %q:\n%s", want, s)
			}
		}
		if strings.Contains(s, "用户：[15:00]") {
			t.Fatalf("deepseek payload should not wrap already-labelled group line with 用户：:\n%s", s)
		}
	})
}
