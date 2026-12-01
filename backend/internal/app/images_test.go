package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
	"ai-bot/backend/internal/storage"
)

var testPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
}

func TestDownloadImage(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(testPNG)
	}))
	defer server.Close()

	data, contentType, ext, err := downloadImage(context.Background(), server.Client(), server.URL+"/image.png")
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(testPNG) || contentType != "image/png" || ext != ".png" {
		t.Fatalf("data=%x contentType=%q ext=%q", data, contentType, ext)
	}
}

func TestDownloadImageRejectsUnsupportedFormat(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not an image"))
	}))
	defer server.Close()

	_, _, _, err := downloadImage(context.Background(), server.Client(), server.URL+"/file.txt")
	if err == nil || !strings.Contains(err.Error(), "不支持的图片格式") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDownloadImageRejectsOversizedContentLength(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "10485761")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	_, _, _, err := downloadImage(context.Background(), server.Client(), server.URL+"/large.png")
	if err == nil || !strings.Contains(err.Error(), "超过 10 MB") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestExtractOutboundImage(t *testing.T) {
	text, parts := extractOutboundImage("给你一张图：![结果](https://example.com/result.png)\n请查收。")
	if text != "给你一张图：\n请查收。" || len(parts) != 1 || parts[0].URL != "https://example.com/result.png" {
		t.Fatalf("text=%q parts=%#v", text, parts)
	}

	text, parts = extractOutboundImage("[IMAGE]http://127.0.0.1/private.png[/IMAGE]")
	if len(parts) != 0 || !strings.Contains(text, "127.0.0.1") {
		t.Fatalf("unsafe image URL should remain text: text=%q parts=%#v", text, parts)
	}
}

func TestPrepareOutboundImagesValidationAndCaching(t *testing.T) {
	// 1x1 lossless WebP (RIFF/WEBP/VP8L).
	testWebP, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA=")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(testPNG)
		case "/photo.webp":
			w.Header().Set("Content-Type", "image/webp")
			_, _ = w.Write(testWebP)
		case "/gen/20261201/hand-hold-cat.jpg":
			// Mimics an SPA fallback returning 200 text/html for a hallucinated .jpg URL.
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte("<!doctype html><html><head><title>New API</title></head></html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a := &App{
		images:    store,
		imageHTTP: server.Client(),
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
	}

	t.Run("valid png is downloaded and cached locally", func(t *testing.T) {
		got := a.prepareOutboundImages(context.Background(), []domain.ContentPart{
			{Type: "image", URL: server.URL + "/ok.png", ContentType: "image/*"},
		})
		if len(got) != 1 {
			t.Fatalf("expected 1 cached image, got %#v", got)
		}
		if got[0].StorageKey == "" || got[0].ContentType != "image/png" || got[0].Filename != "ok.png" || got[0].SizeBytes != int64(len(testPNG)) {
			t.Fatalf("unexpected cached part: %#v", got[0])
		}
		raw, err := store.Read(context.Background(), got[0].StorageKey)
		if err != nil || !bytes.Equal(raw, testPNG) {
			t.Fatalf("cached bytes mismatch: err=%v raw=%x", err, raw)
		}
	})

	t.Run("valid webp is converted to png for QQ compatibility", func(t *testing.T) {
		got := a.prepareOutboundImages(context.Background(), []domain.ContentPart{
			{Type: "image", URL: server.URL + "/photo.webp", ContentType: "image/*"},
		})
		if len(got) != 1 {
			t.Fatalf("expected 1 converted image, got %#v", got)
		}
		if got[0].StorageKey == "" || got[0].ContentType != "image/png" || got[0].Filename != "photo.png" {
			t.Fatalf("expected webp converted to png, got %#v", got[0])
		}
		raw, err := store.Read(context.Background(), got[0].StorageKey)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(bytes.NewReader(raw)); err != nil {
			t.Fatalf("converted payload is not valid png: %v", err)
		}
	})

	t.Run("hallucinated HTML or 404 image URL is dropped", func(t *testing.T) {
		got := a.prepareOutboundImages(context.Background(), []domain.ContentPart{
			{Type: "image", URL: server.URL + "/gen/20261201/hand-hold-cat.jpg", ContentType: "image/*"},
			{Type: "image", URL: server.URL + "/missing.png", ContentType: "image/*"},
		})
		if len(got) != 0 {
			t.Fatalf("expected invalid outbound images to be dropped, got %#v", got)
		}
	})

	t.Run("already cached part is kept without network fetch", func(t *testing.T) {
		in := []domain.ContentPart{{Type: "image", StorageKey: "existing.png", Filename: "existing.png", ContentType: "image/png"}}
		got := a.prepareOutboundImages(context.Background(), in)
		if len(got) != 1 || got[0].StorageKey != "existing.png" {
			t.Fatalf("expected cached part preserved, got %#v", got)
		}
	})
}

func TestCasualToolsSelection(t *testing.T) {
	a := &App{}

	rtNoModel := &turnRuntime{settings: agent.DefaultSettings()}
	if got := a.casualTools(rtNoModel); len(got) != 0 {
		t.Fatalf("expected no casual tools without image profile, got %#v", got)
	}

	s := agent.DefaultSettings()
	s.ImageProfileID = "img-profile-1"
	rtEnabled := &turnRuntime{settings: s}
	got := a.casualTools(rtEnabled)
	if len(got) != 1 || got[0].Name != "generate_image" {
		t.Fatalf("expected only generate_image in casual tools, got %#v", got)
	}

	s.ToolNames = []string{"get_model_price"}
	rtExcluded := &turnRuntime{settings: s}
	if got := a.casualTools(rtExcluded); len(got) != 0 {
		t.Fatalf("expected generate_image omitted when unselected, got %#v", got)
	}
}

func TestRunAgentCasualTurnToolExposure(t *testing.T) {
	var lastBody string
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		lastBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"好的"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer mock.Close()

	a := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cl := openai.New(mock.URL, "k", "mock-chat", 0)
	s := agent.DefaultSettings()
	s.ToolsEnabled = true
	s.ImageProfileID = "img-profile-1"

	t.Run("brief_ack non-chime-in still exposes generate_image without business tools", func(t *testing.T) {
		lastBody = ""
		out := a.runAgent(context.Background(), agentInput{
			rt:          &turnRuntime{settings: s, conversationType: "group"},
			client:      cl,
			replyMode:   "brief_ack",
			socialOnly:  true,
			isChimeIn:   false,
			userContent: "是本人，你生成吧",
		})
		if out.err != nil {
			t.Fatal(out.err)
		}
		if !strings.Contains(lastBody, `"generate_image"`) {
			t.Fatalf("expected generate_image tool in brief_ack turn, got: %s", lastBody)
		}
		if strings.Contains(lastBody, `"get_model_price"`) || strings.Contains(lastBody, "业务工具规范") {
			t.Fatalf("did not expect business tools or prompt in brief_ack turn, got: %s", lastBody)
		}
	})

	t.Run("chime-in casual turn does not expose generate_image", func(t *testing.T) {
		lastBody = ""
		out := a.runAgent(context.Background(), agentInput{
			rt:          &turnRuntime{settings: s, conversationType: "group"},
			client:      cl,
			replyMode:   "banter",
			socialOnly:  true,
			isChimeIn:   true,
			userContent: "哈哈哈太逗了",
		})
		if out.err != nil {
			t.Fatal(out.err)
		}
		if strings.Contains(lastBody, `"generate_image"`) {
			t.Fatalf("did not expect generate_image on chime-in turn, got: %s", lastBody)
		}
	})
}
