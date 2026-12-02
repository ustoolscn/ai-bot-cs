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
	SenderID    string
	Sender      string
	IsStaff     bool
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
		var dir, senderID, sender, content string
		var isStaff bool
		var at time.Time
		var raw []byte
		if err := a.db.QueryRow(ctx, `SELECT m.direction,m.sender_id,`+memberDisplayNameSQL+`,COALESCE(cm.is_staff,false),display_mentions(m,m.content),m.event_at,m.parts
			FROM messages m
			LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id
			WHERE m.id=$1`, mid).Scan(&dir, &senderID, &sender, &isStaff, &content, &at, &raw); err != nil {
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
					SenderID:    senderID,
					Sender:      sender,
					IsStaff:     isStaff,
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
		rows, err := a.db.Query(ctx, `SELECT m.id::text,m.direction,m.sender_id,`+memberDisplayNameSQL+`,COALESCE(cm.is_staff,false),display_mentions(m,m.content),m.parts,m.event_at
			FROM messages m
			LEFT JOIN conversation_members cm ON cm.conversation_id=m.conversation_id AND cm.platform_user_id=m.sender_id
			LEFT JOIN messages cur ON cur.id=$2
			WHERE m.conversation_id=$1
			  AND `+visibleContextSQL+`
			  AND (cur.id IS NULL OR m.reply_batch IS NULL OR m.reply_batch IS DISTINCT FROM cur.reply_batch)
			  AND (cur.id IS NULL OR (m.event_at,m.created_at,m.id)<(cur.event_at,cur.created_at,cur.id))
			  AND (m.direction='inbound' OR m.status='sent')
			  AND m.event_at >= $3 AND m.event_at <= $4
			  AND m.parts @> '[{"type":"image"}]'::jsonb
			ORDER BY m.event_at DESC,m.created_at DESC,m.id DESC
			LIMIT 80`, conversationID, nullString(currentMessageID), cutoff, eventAt)
		if err != nil {
			if a.log != nil {
				a.log.Warn("query 24h history images failed", "conversation", conversationID, "error", err)
			}
		} else {
			type msgRow struct {
				id, dir, senderID, sender, content string
				isStaff                            bool
				parts                              []domain.ContentPart
				at                                 time.Time
			}
			var msgRows []msgRow
			for rows.Next() {
				var r msgRow
				var raw []byte
				if rows.Scan(&r.id, &r.dir, &r.senderID, &r.sender, &r.isStaff, &r.content, &raw, &r.at) == nil {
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
							SenderID:    r.senderID,
							Sender:      r.sender,
							IsStaff:     r.isStaff,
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
