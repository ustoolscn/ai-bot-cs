package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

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

func makeSolidPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRequestImageEditAndMaskHandling(t *testing.T) {
	ref1 := makeSolidPNG(t, 40, 20, color.NRGBA{R: 20, G: 120, B: 220, A: 255})
	ref2 := makeSolidPNG(t, 20, 20, color.NRGBA{R: 220, G: 60, B: 60, A: 255})
	resultB64 := base64.StdEncoding.EncodeToString(ref1)

	// Build an opaque B&W mask (left half white=edit, right half black=keep) with different size (10x10).
	bwMaskImg := image.NewNRGBA(image.Rect(0, 0, 10, 10))
	for y := 0; y < 10; y++ {
		for x := 0; x < 10; x++ {
			if x < 5 {
				bwMaskImg.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				bwMaskImg.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255})
			}
		}
	}
	var bwMaskBuf bytes.Buffer
	if err := png.Encode(&bwMaskBuf, bwMaskImg); err != nil {
		t.Fatal(err)
	}

	var gotPath string
	var gotFields map[string]string
	var gotImageFields []string
	var gotImageCT []string
	var gotMaskBytes []byte
	var gotMaskCT string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotFields = map[string]string{}
		gotImageFields = nil
		gotImageCT = nil
		gotMaskBytes = nil
		gotMaskCT = ""
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			if err := r.ParseMultipartForm(10 << 20); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			for k, v := range r.MultipartForm.Value {
				if len(v) > 0 {
					gotFields[k] = v[0]
				}
			}
			for field, list := range r.MultipartForm.File {
				for _, fh := range list {
					f, err := fh.Open()
					if err != nil {
						t.Error(err)
						continue
					}
					data, _ := io.ReadAll(f)
					f.Close()
					if field == "mask" {
						gotMaskBytes = data
						gotMaskCT = fh.Header.Get("Content-Type")
					} else {
						gotImageFields = append(gotImageFields, field)
						gotImageCT = append(gotImageCT, fh.Header.Get("Content-Type"))
					}
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"b64_json": resultB64}}})
	}))
	defer srv.Close()

	a := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cl := openai.New(srv.URL+"/v1", "test-key", "gpt-image-2.6-flare", 5*time.Second)

	t.Run("single reference image with opaque B&W mask converts to matching RGBA PNG", func(t *testing.T) {
		out, ct, err := a.requestImageWithOptions(context.Background(), cl, imageGenOptions{
			Prompt:  "把左边换成草地",
			Images:  []imageFileInput{{Filename: "photo.png", Data: ref1}},
			Mask:    &imageFileInput{Filename: "mask.png", Data: bwMaskBuf.Bytes()},
			Size:    "1024x1024",
			Quality: "high",
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(out) == 0 || ct != "image/png" {
			t.Fatalf("unexpected output: len=%d ct=%s", len(out), ct)
		}
		if gotPath != "/v1/images/edits" {
			t.Fatalf("expected /v1/images/edits, got %s", gotPath)
		}
		if len(gotImageFields) != 1 || gotImageFields[0] != "image" || gotImageCT[0] != "image/png" {
			t.Fatalf("unexpected image multipart headers: fields=%v ct=%v", gotImageFields, gotImageCT)
		}
		if gotFields["model"] != "gpt-image-2.6-flare" || gotFields["size"] != "1024x1024" || gotFields["quality"] != "high" {
			t.Fatalf("unexpected fields: %+v", gotFields)
		}
		if gotMaskCT != "image/png" || len(gotMaskBytes) == 0 {
			t.Fatalf("expected mask png, ct=%q len=%d", gotMaskCT, len(gotMaskBytes))
		}
		decodedMask, err := png.Decode(bytes.NewReader(gotMaskBytes))
		if err != nil {
			t.Fatal(err)
		}
		if decodedMask.Bounds().Dx() != 40 || decodedMask.Bounds().Dy() != 20 {
			t.Fatalf("expected mask resized to 40x20, got %v", decodedMask.Bounds())
		}
		_, _, _, leftA := decodedMask.At(2, 10).RGBA()
		_, _, _, rightA := decodedMask.At(38, 10).RGBA()
		if leftA != 0 || rightA != 0xffff {
			t.Fatalf("expected left transparent (0) and right opaque (65535), got left=%d right=%d", leftA, rightA)
		}
	})

	t.Run("multi reference images with mask_regions synthesizes alpha mask and uses image[]", func(t *testing.T) {
		_, _, err := a.requestImageWithOptions(context.Background(), cl, imageGenOptions{
			Prompt: "把两张图的人物牵手合成，只重绘右下角区域",
			Images: []imageFileInput{
				{Filename: "p1.png", Data: ref1},
				{Filename: "p2.png", Data: ref2},
			},
			MaskRegions: []maskRegion{{Shape: "rect", X: 0.5, Y: 0.5, Width: 0.5, Height: 0.5}},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(gotImageFields) != 2 || gotImageFields[0] != "image[]" || gotImageFields[1] != "image[]" {
			t.Fatalf("expected image[] for multi-image edit, got %v", gotImageFields)
		}
		decodedMask, err := png.Decode(bytes.NewReader(gotMaskBytes))
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, topLeftA := decodedMask.At(5, 5).RGBA()
		_, _, _, bottomRightA := decodedMask.At(35, 15).RGBA()
		if topLeftA != 0xffff || bottomRightA != 0 {
			t.Fatalf("expected top-left kept (65535) and bottom-right editable (0), got %d / %d", topLeftA, bottomRightA)
		}
	})

	t.Run("mask without reference image is rejected", func(t *testing.T) {
		_, _, err := a.requestImageWithOptions(context.Background(), cl, imageGenOptions{
			Prompt:      "局部重绘",
			MaskRegions: []maskRegion{{X: 0, Y: 0, Width: 0.5, Height: 0.5}},
		})
		if err == nil || !strings.Contains(err.Error(), "参考图") {
			t.Fatalf("expected error requiring reference image, got %v", err)
		}
	})
}

func TestParseGenerateImageToolArgsAndCatalogLookup(t *testing.T) {
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	photo := makeSolidPNG(t, 24, 24, color.NRGBA{R: 100, G: 180, B: 240, A: 255})
	key, err := store.Save(context.Background(), "owner.png", photo)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{images: store, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	rt := &turnRuntime{
		imageCatalog: map[string]imageAssetRef{
			"img_1": {ID: "img_1", StorageKey: key, ContentType: "image/png", Filename: "owner.png"},
		},
		imageOrder: []string{"img_1"},
	}

	opts, err := a.parseGenerateImageToolArgs(context.Background(), rt, map[string]any{
		"prompt":           "拉着群主的手逛街",
		"reference_images": []any{"[图片 img_1]"},
		"mask_regions":     []any{map[string]any{"shape": "ellipse", "x": 0.2, "y": 0.2, "width": 0.6, "height": 0.6}},
		"mask_invert":      true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(opts.Images) != 1 || !bytes.Equal(opts.Images[0].Data, photo) {
		t.Fatalf("expected catalog image loaded from disk, got %d images", len(opts.Images))
	}
	if len(opts.MaskRegions) != 1 || opts.MaskRegions[0].Shape != "ellipse" || !opts.MaskInvert {
		t.Fatalf("unexpected mask options: %+v", opts)
	}

	if _, err := a.parseGenerateImageToolArgs(context.Background(), rt, map[string]any{
		"prompt":           "改图",
		"reference_images": []any{"img_99"},
	}); err == nil || !strings.Contains(err.Error(), "img_1") {
		t.Fatalf("expected helpful error listing available ids, got %v", err)
	}
}

func TestRunAgentFallsBackWhenModelRejectsHistoryImages(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		raw, _ := io.ReadAll(r.Body)
		if strings.Contains(string(raw), `"image_url"`) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":{"message":"This model does not support image_url input"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"纯文本降级回复成功"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`)
	}))
	defer srv.Close()

	a := &App{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	cl := openai.New(srv.URL, "k", "text-only-model", 5*time.Second)
	imgCtx := contextImageBundle{
		HistoryCount: 1,
		TotalCount:   1,
		ByMessage: map[string][]numberedImage{
			"hist-1": {{
				Ref:  imageAssetRef{ID: "img_1", MessageID: "hist-1"},
				Part: domain.ChatContentPart{Type: "image", URL: "/api/messages/hist-1/attachments/0", DataURL: "data:image/png;base64,aW1hZ2U="},
			}},
		},
	}
	s := agent.DefaultSettings()
	s.ToolsEnabled = false
	out := a.runAgent(context.Background(), agentInput{
		rt:           &turnRuntime{settings: s, conversationType: "group"},
		client:       cl,
		history:      []agent.Turn{{ID: "hist-1", Role: "user", Name: "群友", Content: "看下这张图 [图片]"}},
		userContent:  "怎么解决？",
		imageContext: imgCtx,
	})
	if out.err != nil || out.content != "纯文本降级回复成功" || calls != 2 {
		t.Fatalf("expected automatic fallback on 2nd call: calls=%d err=%v content=%q", calls, out.err, out.content)
	}
}

func TestDecorateMessagePartsMergesMultipleAnswerReplies(t *testing.T) {
	rec := map[string]any{
		"id":    "in-1",
		"parts": []map[string]any{{"type": "image", "url": "https://multimedia.nt.qq.com.cn/a.png"}},
		"answerReplies": []map[string]any{
			{"id": "out-1", "parts": []map[string]any{{"type": "image", "storageKey": "a.png"}}},
			{"id": "out-2", "parts": []map[string]any{{"type": "image", "storageKey": "b.png"}}},
		},
	}
	decorateMessageParts(rec)
	inParts := rec["parts"].([]map[string]any)
	if len(inParts) != 1 || inParts[0]["previewUrl"] != "/api/messages/in-1/attachments/0" {
		t.Fatalf("expected uncached inbound image routed through attachment proxy, got %#v", inParts)
	}
	ansParts := rec["answerParts"].([]map[string]any)
	if len(ansParts) != 2 || ansParts[0]["previewUrl"] != "/api/messages/out-1/attachments/0" || ansParts[1]["previewUrl"] != "/api/messages/out-2/attachments/0" {
		t.Fatalf("expected merged answer parts from both replies, got %#v", ansParts)
	}
}

func TestLoadConversationImageContext24hAndMax20Integration(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool := newIntegrationSchema(t, ctx, dsn)
	store, err := storage.NewLocal(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	imgBytes := makeSolidPNG(t, 16, 16, color.NRGBA{R: 50, G: 150, B: 200, A: 255})
	mediaSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(imgBytes)
	}))
	defer mediaSrv.Close()

	a := &App{db: pool, images: store, imageHTTP: mediaSrv.Client(), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var botID, convID string
	if err := pool.QueryRow(ctx, "INSERT INTO bots(name,app_id,app_secret_enc) VALUES('bot','hist-img','enc') RETURNING id::text").Scan(&botID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, "INSERT INTO conversations(channel,bot_id,type,platform_id) VALUES('qq',$1,'group','g-img') RETURNING id::text", botID).Scan(&convID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)

	// 1. Insert an image older than 24h (25h ago) - must NOT be included.
	oldKey, _ := store.Save(ctx, "old.png", imgBytes)
	oldParts, _ := json.Marshal([]domain.ContentPart{{Type: "image", StorageKey: oldKey, ContentType: "image/png", Filename: "old.png"}})
	var oldID string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,event_type,content,parts,status,event_at,created_at) VALUES('qq',$1,$2,'inbound','u1','老王','GROUP_MESSAGE_CREATE','昨天发的图',$3::jsonb,'received',$4,$4) RETURNING id::text`, botID, convID, string(oldParts), now.Add(-25*time.Hour)).Scan(&oldID); err != nil {
		t.Fatal(err)
	}

	// 2. Insert 22 images within 24h (including 1 uncached inbound image to verify auto-caching).
	var recentIDs []string
	for i := 0; i < 22; i++ {
		at := now.Add(-time.Duration(22-i) * time.Minute)
		var parts []domain.ContentPart
		if i == 21 {
			parts = []domain.ContentPart{{Type: "image", URL: mediaSrv.URL + "/uncached.png", ContentType: "image/png", Filename: "uncached.png"}}
		} else {
			k, _ := store.Save(ctx, "h.png", imgBytes)
			parts = []domain.ContentPart{{Type: "image", StorageKey: k, ContentType: "image/png", Filename: "h.png"}}
		}
		rawParts, _ := json.Marshal(parts)
		dir, status := "inbound", "received"
		if i%5 == 0 {
			dir, status = "outbound", "sent"
		}
		var mid string
		if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,event_type,content,parts,status,event_at,created_at) VALUES('qq',$1,$2,$3,'u2','群友','GROUP_MESSAGE_CREATE','历史图',$4::jsonb,$5,$6,$6) RETURNING id::text`, botID, convID, dir, string(rawParts), status, at).Scan(&mid); err != nil {
			t.Fatal(err)
		}
		recentIDs = append(recentIDs, mid)
	}

	// 3. Insert current message with 1 image.
	currKey, _ := store.Save(ctx, "curr.png", imgBytes)
	currParts, _ := json.Marshal([]domain.ContentPart{{Type: "image", StorageKey: currKey, ContentType: "image/png", Filename: "curr.png"}})
	var currID string
	if err := pool.QueryRow(ctx, `INSERT INTO messages(channel,bot_id,conversation_id,direction,sender_id,sender_name,event_type,content,parts,status,event_at,created_at) VALUES('qq',$1,$2,'inbound','u2','群友','GROUP_MESSAGE_CREATE','当前图',$3::jsonb,'received',$4,$4) RETURNING id::text`, botID, convID, string(currParts), now).Scan(&currID); err != nil {
		t.Fatal(err)
	}

	// Only put the last 5 history messages in the text window so earlier 24h images go into Earlier.
	turns := make([]agent.Turn, 0, 5)
	for _, id := range recentIDs[len(recentIDs)-5:] {
		turns = append(turns, agent.Turn{ID: id, Role: "user", Name: "群友", Content: "历史图 [图片]"})
	}

	bundle := a.loadConversationImageContext(ctx, convID, currID, now, turns, []string{currID})
	if bundle.TotalCount != 20 || bundle.CurrentCount != 1 || bundle.HistoryCount != 19 {
		t.Fatalf("expected 20 total (19 history + 1 current), got total=%d history=%d current=%d", bundle.TotalCount, bundle.HistoryCount, bundle.CurrentCount)
	}
	if len(bundle.Earlier) != 14 {
		t.Fatalf("expected 14 earlier 24h images outside text window, got %d", len(bundle.Earlier))
	}
	for _, ref := range bundle.Catalog {
		if ref.MessageID == oldID {
			t.Fatalf("image older than 24h should not be included")
		}
	}
	// Verify the uncached inbound image was persisted with storageKey in DB.
	var cachedRaw []byte
	if err := pool.QueryRow(ctx, "SELECT parts FROM messages WHERE id=$1", recentIDs[21]).Scan(&cachedRaw); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cachedRaw), `"storageKey"`) {
		t.Fatalf("expected uncached image to be persisted to storageKey, got %s", cachedRaw)
	}
}
