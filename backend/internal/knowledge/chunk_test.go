package knowledge

import (
	"context"
	"strings"
	"testing"
)

func TestChunkUnicodeOverlap(t *testing.T) {
	got := Chunk("一二三四五六七八九十", 4, 1)
	want := []string{"一二三四", "四五六七", "七八九十"}
	if len(got) != len(want) {
		t.Fatalf("got %#v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("chunk %d=%q", i, got[i])
		}
	}
}

func TestParseChunkConfigDefaultsAndExplicitFalse(t *testing.T) {
	def := ParseChunkConfig(nil)
	if !def.PrependTitle || !def.CleanWhitespace || def.Mode != ChunkModeSmart || def.ChunkSize != 600 {
		t.Fatalf("unexpected defaults: %#v", def)
	}

	custom := ParseChunkConfig([]byte(`{"mode":"parent_child","parentSize":900,"childSize":180,"prependTitle":false,"cleanWhitespace":false}`))
	if custom.Mode != ChunkModeParentChild || custom.ParentSize != 900 || custom.ChildSize != 180 || custom.PrependTitle || custom.CleanWhitespace {
		t.Fatalf("explicit false or fields lost: %#v", custom)
	}
}

func TestSplitDocumentSmartPreservesSentencesAndHeadings(t *testing.T) {
	doc := `# 支付指南
## 充值规则
充值通常在 1 分钟内到账，高峰期可能需要 3 分钟。如果超过 10 分钟仍未到账，请核对您的账单流水号。
如遇到银行卡扣款但订单显示未支付，系统会在 24 小时内自动触发退款流程。
若退款超过 48 小时未退回原支付渠道，请联系在线人工客服提供微信或支付宝交易单号以便人工核实处理。`

	cfg := DefaultChunkConfig()
	cfg.ChunkSize = 100
	cfg.ChunkOverlap = 15

	pieces := SplitDocument("使用手册.md", doc, cfg)
	if len(pieces) < 2 {
		t.Fatalf("expected >= 2 pieces, got %d", len(pieces))
	}
	for i, p := range pieces {
		if !strings.Contains(p.Text, "【使用手册 > 支付指南 > 充值规则】") {
			t.Fatalf("piece %d missing heading breadcrumb: %q", i, p.Text)
		}
		trimmed := strings.TrimSpace(p.RawText)
		if !strings.HasSuffix(trimmed, "。") {
			t.Fatalf("piece %d split mid-sentence: %q", i, p.RawText)
		}
	}
}

func TestSplitDocumentProtectsCodeAndRepeatsTableHeader(t *testing.T) {
	doc := "# 套餐与接口\n\n" +
		"| 套餐 | 价格 | 并发 |\n" +
		"| --- | --- | --- |\n" +
		"| 基础版 | 99元 | 10 |\n" +
		"| 专业版 | 299元 | 50 |\n" +
		"| 旗舰版 | 999元 | 200 |\n" +
		"| 尊享版 | 1999元 | 500 |\n\n" +
		"```go\nfunc hello() {\n\tprintln(\"keep intact\")\n}\n```"

	cfg := DefaultChunkConfig()
	cfg.ChunkSize = 110
	cfg.ChunkOverlap = 15

	pieces := SplitDocument("pricing.md", doc, cfg)
	tableChunks := 0
	foundCode := false
	for _, p := range pieces {
		if strings.Contains(p.RawText, "基础版") || strings.Contains(p.RawText, "尊享版") {
			tableChunks++
			if !strings.Contains(p.RawText, "| 套餐 | 价格 | 并发 |") {
				t.Fatalf("split table chunk missing repeated header: %q", p.RawText)
			}
		}
		if strings.Contains(p.RawText, "func hello()") {
			foundCode = true
			if !strings.Contains(p.RawText, "```go") || !strings.Contains(p.RawText, "```") {
				t.Fatalf("code fence broken: %q", p.RawText)
			}
		}
	}
	if tableChunks < 2 {
		t.Fatalf("expected table to split cleanly into >=2 chunks with headers, got %d", tableChunks)
	}
	if !foundCode {
		t.Fatalf("code block missing from chunks")
	}
}

func TestSplitDocumentParentChild(t *testing.T) {
	doc := "## 安装配置\n第一步先下载安装包并解压到目标运行目录之中。第二步编辑配置文件里的数据库连接串与缓存开关参数。第三步启动后台守护服务并认真检查运行日志输出是否完全正常。第四步打开浏览器验证管理控制台端口连通并完成初始化密码设定。"
	cfg := DefaultChunkConfig()
	cfg.Mode = ChunkModeParentChild
	cfg.ParentSize = 320
	cfg.ChildSize = 80
	cfg.ChildOverlap = 15

	pieces := SplitDocument("deploy.md", doc, cfg)
	if len(pieces) < 2 {
		t.Fatalf("expected multiple child chunks, got %d", len(pieces))
	}
	for i, p := range pieces {
		if p.Mode != ChunkModeParentChild {
			t.Fatalf("unexpected mode on child %d: %q", i, p.Mode)
		}
		if !strings.Contains(p.ParentContent, "第一步先下载安装包") || !strings.Contains(p.ParentContent, "初始化密码设定") {
			t.Fatalf("parent content incomplete on child %d: %q", i, p.ParentContent)
		}
	}
}

func TestSplitDocumentCustomSeparators(t *testing.T) {
	doc := "第一部分内容很简短。---第二部分包含另一件事。---第三部分收尾。"
	cfg := DefaultChunkConfig()
	cfg.Mode = ChunkModeCustom
	cfg.Separators = []string{"---"}
	cfg.ChunkSize = 120
	cfg.PrependTitle = false

	pieces := SplitDocument("notes.txt", doc, cfg)
	if len(pieces) != 3 {
		t.Fatalf("expected 3 custom separator pieces, got %d: %#v", len(pieces), pieces)
	}
}

func TestParseChunkConfigSemanticAndContextual(t *testing.T) {
	def := ParseChunkConfig(nil)
	if def.SemanticThreshold != 85 || def.ContextualEnrich {
		t.Fatalf("unexpected semantic defaults: %#v", def)
	}

	custom := ParseChunkConfig([]byte(`{"mode":"semantic","semanticThreshold":120,"contextualEnrich":true,"contextualProfileId":"prof-1"}`))
	if custom.Mode != ChunkModeSemantic || custom.SemanticThreshold != 98 || !custom.ContextualEnrich || custom.ContextualProfileID != "prof-1" {
		t.Fatalf("unexpected parsed semantic cfg: %#v", custom)
	}

	low := ParseChunkConfig([]byte(`{"mode":"semantic","semanticThreshold":10,"contextualEnrich":false}`))
	if low.SemanticThreshold != 50 || low.ContextualEnrich {
		t.Fatalf("expected clamped threshold=50 and contextualEnrich=false: %#v", low)
	}
}

func TestSplitDocumentSemanticBreakpoints(t *testing.T) {
	// 故意不放任何标题与空行，全部连成一段流水文本，仅依靠话题语义突变实现断点切分。
	doc := "用户购买基础版算力包后七天内未消耗任何额度可申请全额退款。审核通过后退款会在一至三个工作日原路返回到您的原支付账户。如果支付超过四十八小时仍未收到退款通知，请联系人工客服核对订单号。" +
		"当调用开放接口返回四零一未授权状态码时请检查鉴权请求头配置。您需要确认请求头中是否完整携带了有效的访问令牌密钥并检查过期时间。若刷新密钥后依然接口报错建议重新签发应用凭证再试。"

	cfg := DefaultChunkConfig()
	cfg.Mode = ChunkModeSemantic
	cfg.SemanticThreshold = 75
	cfg.ChunkSize = 500
	cfg.PrependTitle = false

	embedFn := func(_ context.Context, texts []string) ([][]float32, error) {
		out := make([][]float32, len(texts))
		for i, text := range texts {
			if strings.Contains(text, "接口") || strings.Contains(text, "鉴权") || strings.Contains(text, "密钥") {
				out[i] = []float32{0, 1, 0}
			} else {
				out[i] = []float32{1, 0, 0}
			}
		}
		return out, nil
	}

	pieces, err := SplitDocumentSemantic(context.Background(), "mixed.txt", doc, cfg, embedFn)
	if err != nil {
		t.Fatalf("SplitDocumentSemantic err: %v", err)
	}
	if len(pieces) < 2 {
		t.Fatalf("expected semantic topic shift to create >=2 chunks, got %d: %#v", len(pieces), pieces)
	}
	for _, p := range pieces {
		if p.Mode != ChunkModeSemantic {
			t.Fatalf("expected mode=semantic, got %q", p.Mode)
		}
	}
	if !strings.Contains(pieces[0].RawText, "全额退款") || strings.Contains(pieces[0].RawText, "四零一未授权") {
		t.Fatalf("expected first chunk focused on refund topic only, got: %q", pieces[0].RawText)
	}
	last := pieces[len(pieces)-1]
	if !strings.Contains(last.RawText, "接口") {
		t.Fatalf("expected later chunk focused on API auth topic, got: %q", last.RawText)
	}
}
