package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"ai-bot/backend/internal/domain"
	"ai-bot/backend/internal/openai"
)

// imageAssetRef points to the original full-resolution image stored for a
// message attachment so image-to-image / mask tools can read pristine bytes.
type imageAssetRef struct {
	ID          string
	MessageID   string
	PartIndex   int
	StorageKey  string
	URL         string
	ContentType string
	Filename    string
	Sender      string
	Direction   string
	EventAt     time.Time
	Caption     string
}

type numberedImage struct {
	Ref  imageAssetRef
	Part domain.ChatContentPart
}

type contextImageBundle struct {
	Catalog      map[string]imageAssetRef
	Order        []string
	ByMessage    map[string][]numberedImage
	Earlier      []numberedImage
	Current      []numberedImage
	HistoryCount int
	CurrentCount int
	TotalCount   int
}

const earlierImagesMessageName = "24小时内更早图片"

// loadConversationImageContext gathers up to maxContextImages (20) images from
// the current turn plus the last 24 hours of visible messages in the same
// conversation, assigns chronological IDs (img_1..img_N), and builds both the
// compact multimodal parts for the LLM and the pristine asset catalog for
// image-to-image / mask editing tools.
func (a *App) loadConversationImageContext(
	ctx context.Context,
	conversationID, currentMessageID string,
	eventAt time.Time,
	turns []agent.Turn,
	currentImageIDs []string,
) contextImageBundle {
	bundle := contextImageBundle{
		Catalog:   map[string]imageAssetRef{},
		ByMessage: map[string][]numberedImage{},
	}
	if a.db == nil || a.images == nil || conversationID == "" {
		return bundle
	}
	if eventAt.IsZero() {
		eventAt = time.Now().UTC()
	}

	type loadedEntry struct {
		ref      imageAssetRef
		part     domain.ChatContentPart
		isCurr   bool
		inWindow bool
	}

	currentIDSet := map[string]bool{}
	for _, id := range currentImageIDs {
		if id != "" {
			currentIDSet[id] = true
		}
	}
	turnIDSet := map[string]bool{}
	for _, t := range turns {
		if t.ID != "" {
			turnIDSet[t.ID] = true
		}
	}

	// 1. Collect current-turn images first (in natural chronological order),
	// capped at maxContextImages.
	var currentEntries []loadedEntry
	seenCurrMsg := map[string]bool{}
	for _, mid := range currentImageIDs {
		if mid == "" || seenCurrMsg[mid] || len(currentEntries) >= maxContextImages {
			continue
		}
		seenCurrMsg[mid] = true
		var dir, sender, content string
		var at time.Time
		var raw []byte
		if err := a.db.QueryRow(ctx, `SELECT direction,COALESCE(NULLIF(sender_name,''),sender_id),content,event_at,parts FROM messages WHERE id=$1`, mid).Scan(&dir, &sender, &content, &at, &raw); err != nil {
			continue
		}
		var parts []domain.ContentPart
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &parts)
		}
		for idx, p := range parts {
			if !isImagePart(p) {
				continue
			}
			if len(currentEntries) >= maxContextImages {
				break
			}
			data, cached, err := a.loadOrCacheMessageImage(ctx, mid, idx)
			if err != nil {
				if a.log != nil {
					a.log.Warn("load current image for context failed", "message", mid, "index", idx, "error", err)
				}
				continue
			}
			ct, dataURL := encodeImageForModel(data, cached.ContentType, currentImageMaxDim, currentImageTargetSize)
			currentEntries = append(currentEntries, loadedEntry{
				ref: imageAssetRef{
					MessageID:   mid,
					PartIndex:   idx,
					StorageKey:  cached.StorageKey,
					URL:         cached.URL,
					ContentType: cached.ContentType,
					Filename:    cached.Filename,
					Sender:      sender,
					Direction:   dir,
					EventAt:     at,
					Caption:     strings.TrimSpace(content),
				},
				part: domain.ChatContentPart{
					Type:        "image",
					URL:         fmt.Sprintf("/api/messages/%s/attachments/%d", mid, idx),
					ContentType: ct,
					Detail:      "auto",
					DataURL:     dataURL,
				},
				isCurr: true,
			})
		}
	}

	// 2. Fill remaining budget (up to 20 total) from the last 24 hours of
	// visible conversation messages, newest first so recent images win.
	budget := maxContextImages - len(currentEntries)
	var historyEntries []loadedEntry
	if budget > 0 {
		cutoff := eventAt.Add(-historyImageWindow)
		rows, err := a.db.Query(ctx, `SELECT m.id::text,m.direction,COALESCE(NULLIF(m.sender_name,''),m.sender_id),display_mentions(m,m.content),m.parts,m.event_at
			FROM messages m
			LEFT JOIN messages cur ON cur.id=$2
			WHERE m.conversation_id=$1
			  AND `+visibleContextSQL+`
			  AND (cur.id IS NULL OR m.reply_batch IS NULL OR m.reply_batch IS DISTINCT FROM cur.reply_batch)
			  AND (cur.id IS NULL OR (m.event_at,m.created_at,m.id)<(cur.event_at,cur.created_at,cur.id))
			  AND (m.direction='inbound' OR m.status='sent')
			  AND m.event_at >= $3 AND m.event_at <= $4
			  AND m.event_type NOT IN ('PROCESSING_ACK')
			  AND m.parts @> '[{"type":"image"}]'::jsonb
			ORDER BY m.event_at DESC,m.created_at DESC,m.id DESC
			LIMIT 80`, conversationID, nullString(currentMessageID), cutoff, eventAt)
		if err != nil {
			if a.log != nil {
				a.log.Warn("query 24h history images failed", "conversation", conversationID, "error", err)
			}
		} else {
			type msgRow struct {
				id, dir, sender, content string
				parts                    []domain.ContentPart
				at                       time.Time
			}
			var msgRows []msgRow
			for rows.Next() {
				var r msgRow
				var raw []byte
				if rows.Scan(&r.id, &r.dir, &r.sender, &r.content, &raw, &r.at) == nil {
					_ = json.Unmarshal(raw, &r.parts)
					msgRows = append(msgRows, r)
				}
			}
			rows.Close()

			for _, r := range msgRows {
				if len(historyEntries) >= budget {
					break
				}
				if currentIDSet[r.id] || r.id == currentMessageID {
					continue
				}
				// Scan parts in reverse within a single newest-first message so
				// reversing at the end preserves natural part order.
				var msgEntries []loadedEntry
				for idx, p := range r.parts {
					if !isImagePart(p) {
						continue
					}
					if len(historyEntries)+len(msgEntries) >= budget {
						break
					}
					data, cached, loadErr := a.loadOrCacheMessageImage(ctx, r.id, idx)
					if loadErr != nil {
						if a.log != nil {
							a.log.Warn("skip unavailable 24h history image", "message", r.id, "index", idx, "error", loadErr)
						}
						continue
					}
					ct, dataURL := encodeImageForModel(data, cached.ContentType, historyImageMaxDim, historyImageTargetSize)
					msgEntries = append(msgEntries, loadedEntry{
						ref: imageAssetRef{
							MessageID:   r.id,
							PartIndex:   idx,
							StorageKey:  cached.StorageKey,
							URL:         cached.URL,
							ContentType: cached.ContentType,
							Filename:    cached.Filename,
							Sender:      r.sender,
							Direction:   r.dir,
							EventAt:     r.at,
							Caption:     strings.TrimSpace(r.content),
						},
						part: domain.ChatContentPart{
							Type:        "image",
							URL:         fmt.Sprintf("/api/messages/%s/attachments/%d", r.id, idx),
							ContentType: ct,
							Detail:      "auto",
							DataURL:     dataURL,
						},
						inWindow: turnIDSet[r.id],
					})
				}
				// Reverse per-message slice before appending to newest-first list,
				// so a final full reverse restores chronological order AND original part order.
				slices.Reverse(msgEntries)
				historyEntries = append(historyEntries, msgEntries...)
			}
			slices.Reverse(historyEntries)
		}
	}

	// 3. Assign chronological img_1..img_N IDs across history + current images.
	all := make([]loadedEntry, 0, len(historyEntries)+len(currentEntries))
	all = append(all, historyEntries...)
	all = append(all, currentEntries...)
	for i := range all {
		id := fmt.Sprintf("img_%d", i+1)
		all[i].ref.ID = id
		item := numberedImage{Ref: all[i].ref, Part: all[i].part}
		bundle.Catalog[id] = all[i].ref
		bundle.Order = append(bundle.Order, id)
		switch {
		case all[i].isCurr:
			bundle.Current = append(bundle.Current, item)
		case all[i].inWindow:
			bundle.ByMessage[all[i].ref.MessageID] = append(bundle.ByMessage[all[i].ref.MessageID], item)
		default:
			bundle.Earlier = append(bundle.Earlier, item)
		}
	}
	bundle.HistoryCount = len(historyEntries)
	bundle.CurrentCount = len(currentEntries)
	bundle.TotalCount = len(all)
	return bundle
}

func formatImageTags(items []numberedImage) string {
	if len(items) == 0 {
		return ""
	}
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.Ref.ID)
	}
	return "[图片 " + strings.Join(ids, ", ") + "]"
}

func buildLabeledImageParts(items []numberedImage) []domain.ChatContentPart {
	if len(items) == 0 {
		return nil
	}
	parts := make([]domain.ChatContentPart, 0, len(items)*2)
	for _, it := range items {
		parts = append(parts,
			domain.ChatContentPart{Type: "text", Text: fmt.Sprintf("[图片 %s]", it.Ref.ID)},
			it.Part,
		)
	}
	return parts
}

func replaceImagePlaceholder(content string, items []numberedImage) string {
	tag := formatImageTags(items)
	if tag == "" {
		return content
	}
	if strings.Contains(content, "[图片]") {
		return strings.Replace(content, "[图片]", tag, 1)
	}
	return strings.TrimSpace(content + " " + tag)
}

func historyMessagesWithImages(turns []agent.Turn, imgs contextImageBundle, conversationType string) []domain.ChatMessage {
	out := make([]domain.ChatMessage, 0, len(turns)+1)
	if len(imgs.Earlier) > 0 {
		var lines []string
		lines = append(lines, "【24小时内本会话更早的聊天图片（按时间排序，可供理解指代或作为改图参考）】")
		for _, it := range imgs.Earlier {
			who := it.Ref.Sender
			if it.Ref.Direction == "outbound" {
				who = "机器人"
			} else if who == "" {
				who = "用户"
			}
			at := it.Ref.EventAt.In(chinaLocation).Format("15:04")
			caption := agent.TruncateRunes(it.Ref.Caption, 60)
			if caption != "" {
				lines = append(lines, fmt.Sprintf("- %s %s：%s [图片 %s]", at, who, caption, it.Ref.ID))
			} else {
				lines = append(lines, fmt.Sprintf("- %s %s：[图片 %s]", at, who, it.Ref.ID))
			}
		}
		out = append(out, domain.ChatMessage{
			Role:    "user",
			Name:    earlierImagesMessageName,
			Content: strings.Join(lines, "\n"),
			Parts:   buildLabeledImageParts(imgs.Earlier),
		})
	}
	for _, t := range turns {
		attached := imgs.ByMessage[t.ID]
		if t.Role == "assistant" {
			text := replaceImagePlaceholder(t.Content, attached)
			out = append(out, domain.ChatMessage{Role: "assistant", Content: text, Parts: buildLabeledImageParts(attached)})
			continue
		}
		content := replaceImagePlaceholder(t.Content, attached)
		switch {
		case t.Staff:
			content = "【官方客服】" + firstNonEmpty(t.Name, "客服") + ": " + content
		case t.Name != "" && conversationType == "group":
			content = t.Name + ": " + content
		}
		out = append(out, domain.ChatMessage{Role: "user", Name: t.Name, Content: content, Parts: buildLabeledImageParts(attached)})
	}
	return out
}

// stripHistoryImages drops historical image attachments while keeping the
// current user turn intact, allowing text-only or strict chat models to
// recover automatically if they reject multimodal history payloads.
func stripHistoryImages(messages []domain.ChatMessage) ([]domain.ChatMessage, bool) {
	lastUser := -1
	for i, m := range messages {
		if m.Role == "user" {
			lastUser = i
		}
	}
	changed := false
	out := make([]domain.ChatMessage, 0, len(messages))
	for i, m := range messages {
		if i == lastUser {
			out = append(out, m)
			continue
		}
		if m.Role == "user" && m.Name == earlierImagesMessageName {
			changed = true
			continue
		}
		if len(m.Parts) > 0 {
			m.Parts = nil
			changed = true
		}
		out = append(out, m)
	}
	return out, changed
}

func isMultimodalHistoryRejected(err error) bool {
	if openai.IsHTTPStatus(err, 413) {
		return true
	}
	if !openai.IsHTTPStatus(err, 400) && !openai.IsHTTPStatus(err, 422) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, kw := range []string{"image", "vision", "multimodal", "input_image", "image_url", "too large", "payload", "media", "unsupported"} {
		if strings.Contains(msg, kw) {
			return true
		}
	}
	return false
}
