package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path"
	"strings"
	"time"

	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
	xdraw "golang.org/x/image/draw"
)

const maxReferenceEditImages = 4

type imageFileInput struct {
	Filename    string
	ContentType string
	Data        []byte
}

type maskRegion struct {
	Shape  string  `json:"shape,omitempty"` // rect (default) | ellipse
	X      float64 `json:"x"`               // normalized 0..1 left
	Y      float64 `json:"y"`               // normalized 0..1 top
	Width  float64 `json:"width"`           // normalized 0..1 width
	Height float64 `json:"height"`          // normalized 0..1 height
}

type imageGenOptions struct {
	Prompt        string
	Images        []imageFileInput
	Mask          *imageFileInput
	MaskRegions   []maskRegion
	MaskInvert    bool
	Size          string
	Quality       string
	Background    string
	InputFidelity string
}

func (a *App) generateImage(ctx context.Context, cl *openai.Client, prompt string) (domain.ContentPart, error) {
	return a.generateImageWithOptions(ctx, cl, imageGenOptions{Prompt: prompt})
}

func (a *App) generateImageWithOptions(ctx context.Context, cl *openai.Client, opts imageGenOptions) (domain.ContentPart, error) {
	var empty domain.ContentPart
	data, contentType, err := a.requestImageWithOptions(ctx, cl, opts)
	if err != nil {
		return empty, err
	}
	name := "generated" + imageExtension(contentType)
	stored, err := a.images.Save(ctx, name, data)
	if err != nil {
		return empty, err
	}
	return domain.ContentPart{Type: "image", Filename: name, ContentType: contentType, StorageKey: stored, SizeBytes: int64(len(data))}, nil
}

func (a *App) requestImage(ctx context.Context, cl *openai.Client, prompt string) ([]byte, string, error) {
	return a.requestImageWithOptions(ctx, cl, imageGenOptions{Prompt: prompt})
}

func (a *App) requestImageWithOptions(ctx context.Context, cl *openai.Client, opts imageGenOptions) ([]byte, string, error) {
	prompt := strings.TrimSpace(opts.Prompt)
	if prompt == "" {
		return nil, "", errors.New("请提供生图描述")
	}
	if len(opts.Images) == 0 && (opts.Mask != nil || len(opts.MaskRegions) > 0) {
		return nil, "", errors.New("使用 mask 蒙版编辑时必须提供至少一张参考图")
	}
	if len(opts.Images) > maxReferenceEditImages {
		return nil, "", fmt.Errorf("参考图最多支持 %d 张", maxReferenceEditImages)
	}

	var req *http.Request
	var err error
	if len(opts.Images) == 0 {
		payload := map[string]any{"model": cl.Model, "prompt": prompt, "n": 1}
		if opts.Size != "" {
			payload["size"] = opts.Size
		}
		if opts.Quality != "" {
			payload["quality"] = opts.Quality
		}
		if opts.Background != "" {
			payload["background"] = opts.Background
		}
		body, mErr := json.Marshal(payload)
		if mErr != nil {
			return nil, "", mErr
		}
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, cl.BaseURL+"/images/generations", bytes.NewReader(body))
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("Content-Type", "application/json")
	} else {
		req, err = buildImageEditRequest(ctx, cl, prompt, opts)
		if err != nil {
			return nil, "", err
		}
	}

	req.Header.Set("Authorization", "Bearer "+cl.APIKey)
	client := *cl.HTTP
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := client.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("生图请求失败: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		errBody, _ := io.ReadAll(io.LimitReader(res.Body, 2048))
		detail := strings.TrimSpace(string(errBody))
		if cl.RedactProxyCredentials != nil {
			detail = cl.RedactProxyCredentials.Replace(detail)
		}
		if len([]rune(detail)) > 300 {
			detail = string([]rune(detail)[:300]) + "…"
		}
		if detail != "" {
			return nil, "", fmt.Errorf("生图接口返回 HTTP %d: %s", res.StatusCode, detail)
		}
		return nil, "", fmt.Errorf("生图接口返回 HTTP %d", res.StatusCode)
	}
	const limit = (maxInboundImageSize+2)/3*4 + 65536
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, "", err
	}
	if len(raw) > limit {
		return nil, "", errors.New("生图响应过大")
	}
	var result struct {
		Data []struct {
			Base64 string `json:"b64_json"`
			URL    string `json:"url"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &result) != nil || len(result.Data) == 0 {
		return nil, "", errors.New("生图接口未返回图片")
	}
	item := result.Data[0]
	var data []byte
	if item.Base64 != "" {
		data, err = base64.StdEncoding.DecodeString(item.Base64)
	} else if item.URL != "" {
		data, _, _, err = downloadImage(ctx, a.imageClient(), item.URL)
	} else {
		return nil, "", errors.New("生图响应缺少 b64_json 或 url")
	}
	if err != nil {
		return nil, "", errors.New("无法读取生成的图片")
	}
	data, contentType, _, err := normalizeQQImage(data)
	if err != nil {
		return nil, "", errors.New("生成的图片格式无效或超过 10 MB")
	}
	return data, contentType, nil
}

func buildImageEditRequest(ctx context.Context, cl *openai.Client, prompt string, opts imageGenOptions) (*http.Request, error) {
	normalized := make([]imageFileInput, 0, len(opts.Images))
	var primaryW, primaryH int
	for i, img := range opts.Images {
		item, w, h, err := normalizeEditInputImage(img, i)
		if err != nil {
			return nil, fmt.Errorf("第 %d 张参考图无效: %w", i+1, err)
		}
		if i == 0 {
			primaryW, primaryH = w, h
		}
		normalized = append(normalized, item)
	}

	var maskPNG []byte
	var err error
	if opts.Mask != nil && len(opts.Mask.Data) > 0 {
		maskPNG, err = normalizeMaskPNG(opts.Mask.Data, primaryW, primaryH)
		if err != nil {
			return nil, fmt.Errorf("蒙版图片无效: %w", err)
		}
	} else if len(opts.MaskRegions) > 0 {
		if primaryW <= 0 || primaryH <= 0 {
			return nil, errors.New("无法读取主参考图尺寸以生成区域蒙版")
		}
		maskPNG, err = renderMaskFromRegions(primaryW, primaryH, opts.MaskRegions, opts.MaskInvert)
		if err != nil {
			return nil, fmt.Errorf("区域蒙版参数无效: %w", err)
		}
	}

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("model", cl.Model); err != nil {
		return nil, err
	}
	if err := writer.WriteField("prompt", prompt); err != nil {
		return nil, err
	}
	if err := writer.WriteField("n", "1"); err != nil {
		return nil, err
	}
	if opts.Size != "" {
		if err := writer.WriteField("size", opts.Size); err != nil {
			return nil, err
		}
	}
	if opts.Quality != "" {
		if err := writer.WriteField("quality", opts.Quality); err != nil {
			return nil, err
		}
	}
	if opts.Background != "" {
		if err := writer.WriteField("background", opts.Background); err != nil {
			return nil, err
		}
	}
	if opts.InputFidelity != "" {
		if err := writer.WriteField("input_fidelity", opts.InputFidelity); err != nil {
			return nil, err
		}
	}

	fieldName := "image"
	if len(normalized) > 1 {
		fieldName = "image[]"
	}
	for _, img := range normalized {
		if err := writeMultipartFile(writer, fieldName, img.Filename, img.ContentType, img.Data); err != nil {
			return nil, err
		}
	}
	if len(maskPNG) > 0 {
		if err := writeMultipartFile(writer, "mask", "mask.png", "image/png", maskPNG); err != nil {
			return nil, err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cl.BaseURL+"/images/edits", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req, nil
}

func writeMultipartFile(w *multipart.Writer, field, filename, contentType string, data []byte) error {
	cleanName := strings.NewReplacer("\"", "", "\r", "", "\n", "").Replace(path.Base(strings.ReplaceAll(filename, "\\", "/")))
	if cleanName == "" || cleanName == "." || cleanName == "/" {
		cleanName = "image.png"
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, cleanName))
	h.Set("Content-Type", contentType)
	part, err := w.CreatePart(h)
	if err != nil {
		return err
	}
	_, err = part.Write(data)
	return err
}

func normalizeEditInputImage(in imageFileInput, index int) (imageFileInput, int, int, error) {
	if len(in.Data) == 0 || len(in.Data) > maxInboundImageSize {
		return imageFileInput{}, 0, 0, errors.New("图片为空或超过 10 MB")
	}
	ct := http.DetectContentType(in.Data)
	ext := imageExtension(ct)
	if ext == "" {
		return imageFileInput{}, 0, 0, fmt.Errorf("不支持的图片格式 %s", ct)
	}
	data := in.Data
	var w, h int
	if img, _, err := decodeSafeImage(data); err == nil {
		b := img.Bounds()
		w, h = b.Dx(), b.Dy()
		if ct == "image/gif" {
			var buf bytes.Buffer
			if encErr := png.Encode(&buf, img); encErr != nil {
				return imageFileInput{}, 0, 0, encErr
			}
			data = buf.Bytes()
			ct = "image/png"
			ext = ".png"
		}
	}
	name := strings.TrimSpace(in.Filename)
	if name == "" {
		name = fmt.Sprintf("image_%d%s", index+1, ext)
	} else {
		base := strings.TrimSuffix(path.Base(strings.ReplaceAll(name, "\\", "/")), path.Ext(name))
		if base == "" || base == "." || base == ".." {
			base = fmt.Sprintf("image_%d", index+1)
		}
		name = base + ext
	}
	return imageFileInput{Filename: name, ContentType: ct, Data: data}, w, h, nil
}

// normalizeMaskPNG converts a mask image into an RGBA PNG matching the target
// dimensions. Existing alpha transparency is preserved (alpha=0 marks areas to
// edit). For opaque grayscale/B&W mask images without alpha, brighter pixels
// are converted to transparent (white = edit, black = keep).
func normalizeMaskPNG(raw []byte, targetW, targetH int) ([]byte, error) {
	if len(raw) == 0 || len(raw) > maxInboundImageSize {
		return nil, errors.New("蒙版为空或超过 10 MB")
	}
	img, _, err := decodeSafeImage(raw)
	if err != nil {
		return nil, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if targetW <= 0 || targetH <= 0 {
		targetW, targetH = w, h
	}
	rgba := image.NewNRGBA(image.Rect(0, 0, targetW, targetH))
	if w == targetW && h == targetH {
		draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	} else {
		xdraw.BiLinear.Scale(rgba, rgba.Bounds(), img, b, draw.Src, nil)
	}

	hasTransparency := false
	for y := 0; y < targetH && !hasTransparency; y++ {
		for x := 0; x < targetW; x++ {
			if rgba.NRGBAAt(x, y).A < 255 {
				hasTransparency = true
				break
			}
		}
	}
	if !hasTransparency {
		// Convert an opaque black/white mask into alpha transparency:
		// white (high luminance) -> transparent (editable), black -> opaque (preserved).
		for y := 0; y < targetH; y++ {
			for x := 0; x < targetW; x++ {
				px := rgba.NRGBAAt(x, y)
				luma := uint8((299*int(px.R) + 587*int(px.G) + 114*int(px.B) + 500) / 1000)
				rgba.SetNRGBA(x, y, color.NRGBA{R: 0, G: 0, B: 0, A: 255 - luma})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, rgba); err != nil {
		return nil, err
	}
	if buf.Len() > maxInboundImageSize {
		return nil, errors.New("生成的蒙版 PNG 超过 10 MB")
	}
	return buf.Bytes(), nil
}

// renderMaskFromRegions synthesizes a standard OpenAI PNG RGBA mask of size
// (width x height) where alpha=0 indicates editable regions and alpha=255
// preserves original pixels.
func renderMaskFromRegions(width, height int, regions []maskRegion, invert bool) ([]byte, error) {
	if width <= 0 || height <= 0 || width > maxImageDecodeDim || height > maxImageDecodeDim || int64(width)*int64(height) > maxImageDecodePixels {
		return nil, fmt.Errorf("蒙版尺寸超出限制 (%dx%d)", width, height)
	}
	if len(regions) == 0 {
		return nil, errors.New("至少需要一个蒙版区域")
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, width, height))
	bg := color.NRGBA{R: 0, G: 0, B: 0, A: 255}
	fg := color.NRGBA{R: 0, G: 0, B: 0, A: 0}
	if invert {
		bg, fg = fg, bg
	}
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)

	validCount := 0
	for _, r := range regions {
		if math.IsNaN(r.X) || math.IsNaN(r.Y) || math.IsNaN(r.Width) || math.IsNaN(r.Height) {
			continue
		}
		if r.Width <= 0 || r.Height <= 0 {
			continue
		}
		x0 := clampInt(int(math.Floor(r.X*float64(width))), 0, width)
		y0 := clampInt(int(math.Floor(r.Y*float64(height))), 0, height)
		x1 := clampInt(int(math.Ceil((r.X+r.Width)*float64(width))), 0, width)
		y1 := clampInt(int(math.Ceil((r.Y+r.Height)*float64(height))), 0, height)
		if x1 <= x0 || y1 <= y0 {
			continue
		}
		validCount++
		shape := strings.ToLower(strings.TrimSpace(r.Shape))
		if shape == "ellipse" || shape == "circle" {
			cx := float64(x0+x1) / 2.0
			cy := float64(y0+y1) / 2.0
			rx := float64(x1-x0) / 2.0
			ry := float64(y1-y0) / 2.0
			for y := y0; y < y1; y++ {
				dy := (float64(y) + 0.5 - cy) / ry
				dy2 := dy * dy
				for x := x0; x < x1; x++ {
					dx := (float64(x) + 0.5 - cx) / rx
					if dx*dx+dy2 <= 1.0 {
						canvas.SetNRGBA(x, y, fg)
					}
				}
			}
		} else {
			for y := y0; y < y1; y++ {
				for x := x0; x < x1; x++ {
					canvas.SetNRGBA(x, y, fg)
				}
			}
		}
	}
	if validCount == 0 {
		return nil, errors.New("蒙版区域坐标无效（x/y/width/height 需在 0~1 范围内且宽高大于 0）")
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

type imageLimitError int

func (e imageLimitError) Error() string {
	return fmt.Sprintf("你今天在本会话的生图次数已用完（每日限额 %d 张），明天再来吧。", e)
}

func (a *App) generateLimitedImage(ctx context.Context, cid, uid, profile, prompt string) (domain.ContentPart, error) {
	return a.generateLimitedImageWithOptions(ctx, cid, uid, profile, imageGenOptions{Prompt: prompt})
}

func (a *App) generateLimitedImageWithOptions(ctx context.Context, cid, uid, profile string, opts imageGenOptions) (domain.ContentPart, error) {
	var part domain.ContentPart
	cl, kind, err := a.loadModel(ctx, profile)
	if err != nil || kind != "image" {
		return part, errors.New("客服未选择可用的生图模型")
	}
	tx, err := a.db.Begin(ctx)
	if err != nil {
		return part, err
	}
	defer tx.Rollback(ctx)
	const day = "(now() AT TIME ZONE 'Asia/Shanghai')::date"
	_, err = tx.Exec(ctx, `INSERT INTO image_daily_usage(conversation_id,user_id,day) VALUES($1,$2,`+day+`) ON CONFLICT DO NOTHING`, cid, uid)
	if err != nil {
		return part, err
	}
	var used, limit int
	err = tx.QueryRow(ctx, `SELECT u.used,coalesce(c.image_daily_limit,(s.value->>'imageDailyLimitDefault')::int,0) FROM image_daily_usage u JOIN conversations c ON c.id=u.conversation_id LEFT JOIN system_settings s ON s.key='runtime_defaults' WHERE u.conversation_id=$1 AND u.user_id=$2 AND u.day=`+day+` FOR UPDATE OF u`, cid, uid).Scan(&used, &limit)
	if err != nil {
		return part, err
	}
	if limit > 0 && used >= limit {
		return part, imageLimitError(limit)
	}
	started := time.Now()
	part, err = a.generateImageWithOptions(ctx, cl, opts)
	if err != nil {
		return part, err
	}
	_, err = tx.Exec(ctx, `UPDATE image_daily_usage SET used=used+1 WHERE conversation_id=$1 AND user_id=$2 AND day=`+day, cid, uid)
	if err != nil {
		return part, err
	}
	err = tx.Commit(ctx)
	a.recordModelCall(ctx, "", "", profile, "image", domain.ChatResult{}, time.Since(started).Milliseconds(), nil)
	return part, err
}
