package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ai-bot/backend/internal/agent"
	"github.com/jackc/pgx/v5"
)

type knowledgeReconcileResult struct {
	Action        string   `json:"action"` // create | update | skip
	TargetEntryID string   `json:"targetEntryId"`
	Question      string   `json:"question"`
	Aliases       []string `json:"aliases"`
	Answer        string   `json:"answer"`
	Reason        string   `json:"reason"`
}

type similarEntryCandidate struct {
	ID         string    `json:"id"`
	Question   string    `json:"question"`
	Aliases    []string  `json:"aliases,omitempty"`
	Answer     string    `json:"answer"`
	Source     string    `json:"source"`
	Status     string    `json:"status"`
	UpdatedAt  time.Time `json:"updatedAt"`
	Similarity float64   `json:"similarity"`
}

type entryRevision struct {
	Version          int      `json:"version"`
	Question         string   `json:"question"`
	Aliases          []string `json:"aliases,omitempty"`
	Answer           string   `json:"answer"`
	Source           string   `json:"source,omitempty"`
	UpdatedAt        string   `json:"updatedAt"`
	ReplacedBySource string   `json:"replacedBySource,omitempty"`
	Reason           string   `json:"reason,omitempty"`
}

func (a *App) findSimilarEntries(ctx context.Context, kbID, question string, aliases []string, answer string) ([]similarEntryCandidate, error) {
	if strings.TrimSpace(kbID) == "" || strings.TrimSpace(question) == "" {
		return nil, nil
	}
	found := map[string]similarEntryCandidate{}
	order := []string{}
	addCandidate := func(c similarEntryCandidate) {
		if c.ID == "" {
			return
		}
		if prev, ok := found[c.ID]; ok {
			if c.Similarity > prev.Similarity {
				prev.Similarity = c.Similarity
				found[c.ID] = prev
			}
			return
		}
		found[c.ID] = c
		order = append(order, c.ID)
	}

	// Channel A: Vector similarity search against indexed FAQ chunks in this KB.
	var pid *string
	_ = a.db.QueryRow(ctx, "SELECT embedding_profile_id::text FROM knowledge_bases WHERE id=$1", kbID).Scan(&pid)
	if pid != nil && *pid != "" {
		if cl, kind, err := a.loadModel(ctx, *pid); err == nil && kind == "embedding" {
			probe := "问：" + strings.TrimSpace(question)
			if len(aliases) > 0 {
				probe += "（" + strings.Join(cleanAliases(aliases), "；") + "）"
			}
			if strings.TrimSpace(answer) != "" {
				probe += "\n答：" + agent.TruncateRunes(strings.TrimSpace(answer), 240)
			}
			if vecs, err := a.embed(ctx, cl, *pid, "embedding", []string{probe}); err == nil && len(vecs) == 1 && len(vecs[0]) > 0 {
				rows, err := a.db.Query(ctx, `SELECT e.id::text,e.question,e.aliases,e.answer,e.source,e.status,e.updated_at,1-(c.embedding <=> $2::vector) AS sim
					FROM knowledge_chunks c
					JOIN knowledge_entries e ON e.id=c.entry_id
					JOIN knowledge_bases kb ON kb.id=e.knowledge_base_id
					WHERE e.knowledge_base_id=$1 AND e.status IN ('published','review') AND kb.embedding_profile_id=$3
					AND vector_dims(c.embedding)=$4 AND 1-(c.embedding <=> $2::vector) >= 0.55
					ORDER BY c.embedding <=> $2::vector LIMIT 5`,
					kbID, vectorLiteral(vecs[0]), *pid, len(vecs[0]))
				if err == nil {
					for rows.Next() {
						var c similarEntryCandidate
						var aliasesRaw []byte
						if rows.Scan(&c.ID, &c.Question, &aliasesRaw, &c.Answer, &c.Source, &c.Status, &c.UpdatedAt, &c.Similarity) == nil {
							_ = json.Unmarshal(aliasesRaw, &c.Aliases)
							addCandidate(c)
						}
					}
					rows.Close()
				}
			}
		}
	}

	// Channel B: Text fallback for unindexed/recently-added entries and exact question/alias matches.
	qTrim := strings.TrimSpace(question)
	likePattern := "%" + escapeILIKE(agent.TruncateRunes(qTrim, 40)) + "%"
	rows, err := a.db.Query(ctx, `SELECT id::text,question,aliases,answer,source,status,updated_at,
		CASE
			WHEN lower(trim(question))=lower(trim($2)) THEN 1.0
			WHEN aliases @> to_jsonb(ARRAY[$2::text]) THEN 0.96
			ELSE 0.72
		END AS sim
		FROM knowledge_entries
		WHERE knowledge_base_id=$1 AND status IN ('published','review')
		AND (lower(trim(question))=lower(trim($2)) OR aliases @> to_jsonb(ARRAY[$2::text]) OR question ILIKE $3 ESCAPE '\')
		ORDER BY sim DESC, updated_at DESC LIMIT 5`, kbID, qTrim, likePattern)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var c similarEntryCandidate
		var aliasesRaw []byte
		if rows.Scan(&c.ID, &c.Question, &aliasesRaw, &c.Answer, &c.Source, &c.Status, &c.UpdatedAt, &c.Similarity) == nil {
			_ = json.Unmarshal(aliasesRaw, &c.Aliases)
			addCandidate(c)
		}
	}
	rows.Close()

	out := make([]similarEntryCandidate, 0, len(order))
	for _, id := range order {
		out = append(out, found[id])
	}
	slices.SortStableFunc(out, func(a, b similarEntryCandidate) int {
		switch {
		case a.Similarity > b.Similarity:
			return -1
		case a.Similarity < b.Similarity:
			return 1
		case a.UpdatedAt.After(b.UpdatedAt):
			return -1
		case a.UpdatedAt.Before(b.UpdatedAt):
			return 1
		default:
			return 0
		}
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out, nil
}

func escapeILIKE(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (a *App) reconcileKnowledgeEntry(ctx context.Context, s agent.Settings, fallbackProfile, kbID, question string, aliases []string, answer, source string) (knowledgeReconcileResult, error) {
	q := strings.TrimSpace(question)
	ans := strings.TrimSpace(answer)
	cleanedAliases := cleanAliases(aliases)
	fallback := knowledgeReconcileResult{
		Action:   "create",
		Question: q,
		Aliases:  cleanedAliases,
		Answer:   ans,
	}
	if strings.TrimSpace(kbID) == "" || q == "" || ans == "" {
		return fallback, nil
	}
	similar, err := a.findSimilarEntries(ctx, kbID, q, cleanedAliases, ans)
	if err != nil {
		return fallback, err
	}
	if len(similar) == 0 {
		return fallback, nil
	}

	validTargets := map[string]similarEntryCandidate{}
	items := make([]map[string]any, 0, len(similar))
	var exactMatchID string
	for _, c := range similar {
		validTargets[c.ID] = c
		if exactMatchID == "" && strings.EqualFold(strings.TrimSpace(c.Question), q) {
			exactMatchID = c.ID
		}
		items = append(items, map[string]any{
			"id":         c.ID,
			"question":   c.Question,
			"aliases":    c.Aliases,
			"answer":     c.Answer,
			"status":     c.Status,
			"source":     c.Source,
			"updatedAt":  c.UpdatedAt.In(chinaLocation).Format("2006-01-02 15:04"),
			"similarity": fmt.Sprintf("%.2f", c.Similarity),
		})
	}
	payload, _ := json.Marshal(map[string]any{
		"newKnowledge": map[string]any{
			"question": q,
			"aliases":  cleanedAliases,
			"answer":   ans,
			"source":   source,
		},
		"existingEntries": items,
	})
	var out knowledgeReconcileResult
	if err := a.auxJSON(ctx, s, fallbackProfile, "", "", "knowledge_reconcile", agent.KnowledgeReconcilePrompt, string(payload), &out); err != nil {
		if exactMatchID != "" {
			fallback.Action = "update"
			fallback.TargetEntryID = exactMatchID
			fallback.Reason = "精确匹配已有同题问答自动覆盖"
			return fallback, nil
		}
		return fallback, nil
	}

	action := strings.ToLower(strings.TrimSpace(out.Action))
	switch action {
	case "update", "skip", "create":
	default:
		action = "create"
	}
	res := knowledgeReconcileResult{
		Action:        action,
		TargetEntryID: strings.TrimSpace(out.TargetEntryID),
		Question:      firstNonEmpty(strings.TrimSpace(out.Question), q),
		Aliases:       cleanAliases(append(cleanedAliases, out.Aliases...)),
		Answer:        firstNonEmpty(strings.TrimSpace(out.Answer), ans),
		Reason:        agent.TruncateRunes(strings.TrimSpace(out.Reason), 200),
	}
	if res.Action == "update" {
		if _, ok := validTargets[res.TargetEntryID]; !ok {
			if exactMatchID != "" {
				res.TargetEntryID = exactMatchID
			} else {
				res.Action = "create"
				res.TargetEntryID = ""
			}
		}
	}
	if res.Action == "create" {
		res.TargetEntryID = ""
	}
	return res, nil
}

func appendUniqueJSONRefs(existing, added []byte, limit int) []byte {
	var oldList, newList []any
	if len(existing) > 0 {
		_ = json.Unmarshal(existing, &oldList)
	}
	if len(added) > 0 {
		_ = json.Unmarshal(added, &newList)
	}
	combined := append(oldList, newList...)
	if len(combined) == 0 {
		return []byte("[]")
	}
	seen := map[string]bool{}
	deduped := make([]any, 0, len(combined))
	for _, item := range combined {
		raw, _ := json.Marshal(item)
		key := string(raw)
		if seen[key] {
			continue
		}
		seen[key] = true
		deduped = append(deduped, item)
	}
	if limit > 0 && len(deduped) > limit {
		deduped = deduped[len(deduped)-limit:]
	}
	b, _ := json.Marshal(deduped)
	return b
}

// overwriteEntry updates an existing knowledge entry in-place, records the prior
// version in revision_history, clears old vector chunks, and queues re-indexing.
func overwriteEntry(ctx context.Context, tx pgx.Tx, entryID, kbID, question string, aliases []string, answer, source string, refs []byte, reason string, img *replyImage) (string, bool, error) {
	question, answer = strings.TrimSpace(question), strings.TrimSpace(answer)
	if question == "" || answer == "" {
		return "", false, fmt.Errorf("问题和答案必填")
	}
	if strings.TrimSpace(entryID) == "" || strings.TrimSpace(kbID) == "" {
		return "", false, nil
	}
	var oldQ, oldAns, oldSrc string
	var oldVersion int
	var oldUpdatedAt time.Time
	var oldAliasesRaw, oldRefsRaw, historyRaw []byte
	err := tx.QueryRow(ctx, `SELECT question,aliases,answer,source,source_refs,version,updated_at,revision_history
		FROM knowledge_entries WHERE id=$1 AND knowledge_base_id=$2 FOR UPDATE`, entryID, kbID).
		Scan(&oldQ, &oldAliasesRaw, &oldAns, &oldSrc, &oldRefsRaw, &oldVersion, &oldUpdatedAt, &historyRaw)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}

	var oldAliases []string
	_ = json.Unmarshal(oldAliasesRaw, &oldAliases)
	mergedAliases := cleanAliases(append(append([]string{}, aliases...), oldAliases...))
	aj, _ := json.Marshal(mergedAliases)

	var history []entryRevision
	if len(historyRaw) > 0 {
		_ = json.Unmarshal(historyRaw, &history)
	}
	history = append(history, entryRevision{
		Version:          oldVersion,
		Question:         oldQ,
		Aliases:          oldAliases,
		Answer:           oldAns,
		Source:           oldSrc,
		UpdatedAt:        oldUpdatedAt.UTC().Format(time.RFC3339),
		ReplacedBySource: source,
		Reason:           strings.TrimSpace(reason),
	})
	if len(history) > 10 {
		history = history[len(history)-10:]
	}
	hj, _ := json.Marshal(history)

	mergedRefs := appendUniqueJSONRefs(oldRefsRaw, refs, 20)

	updateMaterials := false
	var meta []byte
	var data [][]byte
	updateLegacyImage := false
	var imgMime any
	var imgData []byte
	if img != nil {
		if img.plan != nil {
			oldMats, e := loadMaterials(ctx, tx, "knowledge_entries", entryID, true)
			if e != nil {
				return "", false, e
			}
			items, e := img.plan.resolve(oldMats)
			if e != nil {
				return "", false, e
			}
			meta, data = materialColumns(items)
			updateMaterials = true
			if len(items) == 0 {
				updateLegacyImage = true
			}
		} else if img.data != nil {
			items, e := uploadedPlan([]material{{Kind: "image", MIME: img.mime, Filename: "image" + imageExtension(img.mime), Size: len(img.data), Data: img.data}}).resolve(nil)
			if e == nil && len(items) > 0 {
				meta, data = materialColumns(items)
				updateMaterials = true
			}
			updateLegacyImage = true
			imgMime = nullString(img.mime)
			imgData = img.data
		}
	}

	if updateMaterials {
		_, err = tx.Exec(ctx, `UPDATE knowledge_entries SET
			question=$1,aliases=$2::jsonb,answer=$3,source=$4,source_refs=$5::jsonb,
			status='published',version=version+1,index_status='pending',index_error='',
			helpful_count=0,unhelpful_count=0,revision_history=$6::jsonb,
			material_meta=$7,material_data=$8,
			image_mime=CASE WHEN $9 THEN $10 ELSE image_mime END,
			image_data=CASE WHEN $9 THEN $11 ELSE image_data END,
			updated_at=now()
			WHERE id=$12`,
			question, string(aj), answer, firstNonEmpty(source, oldSrc), string(mergedRefs),
			string(hj), meta, data, updateLegacyImage, imgMime, imgData, entryID)
	} else {
		_, err = tx.Exec(ctx, `UPDATE knowledge_entries SET
			question=$1,aliases=$2::jsonb,answer=$3,source=$4,source_refs=$5::jsonb,
			status='published',version=version+1,index_status='pending',index_error='',
			helpful_count=0,unhelpful_count=0,revision_history=$6::jsonb,
			updated_at=now()
			WHERE id=$7`,
			question, string(aj), answer, firstNonEmpty(source, oldSrc), string(mergedRefs),
			string(hj), entryID)
	}
	if err != nil {
		return "", false, err
	}
	if _, err = tx.Exec(ctx, "DELETE FROM knowledge_chunks WHERE entry_id=$1", entryID); err != nil {
		return "", false, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO agent_jobs(kind,payload) VALUES('index_entry',jsonb_build_object('entryId',$1::text))`, entryID); err != nil {
		return "", false, err
	}
	return entryID, true, nil
}
