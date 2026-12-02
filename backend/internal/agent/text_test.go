package agent

import (
	"strings"
	"testing"
)

func TestEstimateTokens(t *testing.T) {
	if got := EstimateTokens("你好世界"); got != 4 {
		t.Fatalf("cjk tokens = %d", got)
	}
	if got := EstimateTokens("abcdefgh"); got != 2 {
		t.Fatalf("ascii tokens = %d", got)
	}
}

func TestFitHistoryKeepsNewest(t *testing.T) {
	turns := []Turn{{Role: "user", Content: strings.Repeat("长", 100)}, {Role: "assistant", Content: "短"}, {Role: "user", Content: "最新"}}
	kept, dropped := FitHistory(turns, 20, 10)
	if dropped != 1 || len(kept) != 2 || kept[1].Content != "最新" {
		t.Fatalf("kept=%v dropped=%d", kept, dropped)
	}
	kept, dropped = FitHistory(turns, 1000, 1)
	if len(kept) != 1 || dropped != 2 {
		t.Fatalf("maxTurns not applied: %v", kept)
	}
}

func TestSanitizeReply(t *testing.T) {
	in := "## 结论\n这是 **重点** 内容。\n\n```bash\n# keep comment\ncurl **x**\n```\n希望以上信息对您有帮助！"
	out := SanitizeReply(in)
	if strings.Contains(out, "##") || strings.Contains(out, "**重点**") || strings.Contains(out, "希望") {
		t.Fatalf("not sanitized: %q", out)
	}
	if !strings.Contains(out, "# keep comment") || !strings.Contains(out, "curl **x**") {
		t.Fatalf("code block modified: %q", out)
	}
	if !strings.Contains(out, "![a](https://x/y.png)") && SanitizeReply("看图 ![a](https://x/y.png)") != "看图 ![a](https://x/y.png)" {
		t.Fatal("image syntax modified")
	}
}

func TestSplitReply(t *testing.T) {
	short := "好的，已经帮你查了。"
	if parts := SplitReply(short, 50, 3); len(parts) != 1 {
		t.Fatalf("short split: %v", parts)
	}
	long := strings.Repeat("第一段内容很长。", 10) + "\n\n" + strings.Repeat("第二段。", 10) + "\n\n" + strings.Repeat("第三段！", 10) + "\n\n最后一句。"
	parts := SplitReply(long, 60, 3)
	if len(parts) < 2 || len(parts) > 3 {
		t.Fatalf("parts=%d %v", len(parts), parts)
	}
	if strings.Join(parts, "") == "" || !strings.Contains(parts[len(parts)-1], "最后一句") {
		t.Fatalf("content lost: %v", parts)
	}
}

func TestExtractJSON(t *testing.T) {
	if got := ExtractJSON("```json\n{\"a\":1}\n```"); got != `{"a":1}` {
		t.Fatalf("got %q", got)
	}
}

func TestBuildSystemPrompt(t *testing.T) {
	s := DefaultSettings()
	s.Examples = []Example{{Question: "怎么充值", Answer: "后台钱包页就能充"}}
	msgs := BuildSystemPrompt(PromptInput{Settings: s, ConversationType: "group", Memories: []Memory{{Content: "用的是 vip 分组"}}, Knowledge: "[1] x", ToolsAvailable: true})
	joined := strings.Join(msgs, "\n")
	for _, want := range []string{"120 字", "后台钱包页就能充", "vip 分组", "知识库检索结果", "调用工具", "严禁把其他群友的发言、报错、提问或图片张冠李戴"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in prompt", want)
		}
	}
}

func TestBuildSystemPromptImageOwnershipRules(t *testing.T) {
	s := DefaultSettings()

	t.Run("history images only explicitly warns current speaker sent no image", func(t *testing.T) {
		msgs := BuildSystemPrompt(PromptInput{
			Settings: s, ConversationType: "group", SenderName: "李四",
			ContextImageCount: 2, CurrentImageCount: 0, HistoryImageCount: 2,
		})
		joined := strings.Join(msgs, "\n")
		for _, want := range []string{"当前发言人（李四）本轮未发送新图片", "2 张历史图片", "绝不可把其他群友的历史图片误当成当前发言人发的图"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing %q in prompt:\n%s", want, joined)
			}
		}
	})

	t.Run("current and history images distinguishes current IDs", func(t *testing.T) {
		msgs := BuildSystemPrompt(PromptInput{
			Settings: s, ConversationType: "group", SenderName: "李四",
			ContextImageCount: 3, CurrentImageCount: 1, CurrentImageIDs: []string{"img_3"}, HistoryImageCount: 2,
		})
		joined := strings.Join(msgs, "\n")
		for _, want := range []string{"本轮附带了 1 张图片（img_3）", "2 张 24 小时内历史图片", "总编号 img_1～img_3"} {
			if !strings.Contains(joined, want) {
				t.Fatalf("missing %q in prompt:\n%s", want, joined)
			}
		}
	})
}

func TestSplitKeepsStructuredReplyUnits(t *testing.T) {
	for _, atom := range []string{
		"https://api.example.cn/v1.2?x=a!b&v=1",
		"[多行？\n链接！](https://example.org/a_(b)?x=1)",
		"[下载？点这里！](https://example.org/a_(b)?x=1)",
		"```go\nfmt.Println(\"a!\")\n\n// done.\n```",
		"~~~js\nfoo();\n~~~",
		"1. 先登录。再下载！\n   最后打开。",
		"- 配置好了？继续下一步。",
	} {
		parts := SplitReply("说明。\n"+atom+"\n结束。", 5, 10)
		found := false
		for _, part := range parts {
			if strings.Contains(part, atom) {
				found = true
			}
		}
		if !found || len(parts) < 2 {
			t.Errorf("%q split into %q", atom, parts)
		}
	}
}

func TestPlainLinksAndDeliveryBoundaries(t *testing.T) {
	const address = "https://docs.example.com/api_(v2)?x=a!b&y=1#section"
	input := "说明。\n[查看[文档]](https://docs.example.com/\napi_(v2)?x=a!b&y=1#section \"指南\")\n结束。"
	got := PlainLinks(input)
	if got != "说明。\n查看[文档] "+address+"\n结束。" {
		t.Fatalf("converted %q", got)
	}
	for _, target := range []string{address, "docs.example.com/api?q=a!b"} {
		parts := SplitReply("说明。"+target+"\n完毕。", 5, 8)
		found := false
		for _, part := range parts {
			if strings.Contains(part, target) {
				found = true
			}
		}
		if !found {
			t.Fatalf("split address: %v", parts)
		}
	}
}
