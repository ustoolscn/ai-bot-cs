package app

import "github.com/gin-gonic/gin"

func (a *App) listBots(c *gin.Context) {
	queryList(c, a, `SELECT
		coalesce((SELECT value->>'publicBaseUrl' FROM system_settings WHERE key='runtime_defaults'),'') || '/callbacks/qq/' || b.id::text AS "callbackUrl",
		b.id::text,
		b.name,
		b.channel,
		b.app_id AS "appId",
		b.enabled,
		b.status,
		b.last_event_at AS "lastEventAt",
		b.created_at AS "createdAt",
		b.app_secret_enc<>'' AS "hasSecret",
		(SELECT jsonb_build_object(
			'id', s.id::text,
			'name', s.name,
			'instructions', coalesce(s.instructions, ''),
			'chatProfileId', coalesce(s.chat_profile_id::text, ''),
			'modelName', coalesce(nullif(mp.name, ''), nullif(mp.model, ''), ''),
			'liveDataEnabled', coalesce((s.settings->'liveData'->>'enabled')::boolean, false),
			'liveDataUrl', coalesce(s.settings->'liveData'->>'baseUrl', '')
		) FROM bot_services s LEFT JOIN model_profiles mp ON mp.id = s.chat_profile_id WHERE s.bot_id = b.id) AS service,
		(SELECT count(*)::int FROM conversations c WHERE c.bot_id = b.id AND c.human_operator) AS "operatorCount"
	FROM bots b
	ORDER BY b.created_at DESC`)
}

func (a *App) saveBot(c *gin.Context) {
	var in struct {
		Name      string `json:"name"`
		AppID     string `json:"appId"`
		AppSecret string `json:"appSecret"`
		Enabled   *bool  `json:"enabled"`
	}
	if c.ShouldBindJSON(&in) != nil || in.Name == "" || in.AppID == "" {
		fail(c, 400, "invalid_request", "名称和 AppID 必填")
		return
	}
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	id := c.Param("id")
	if id == "" {
		if in.AppSecret == "" {
			fail(c, 400, "invalid_request", "AppSecret 必填")
			return
		}
		enc, _ := a.cipher.Encrypt(in.AppSecret)
		tx, err := a.db.Begin(c)
		if err != nil {
			fail(c, 500, "database_error", "保存机器人失败")
			return
		}
		defer tx.Rollback(c)
		err = tx.QueryRow(c, "INSERT INTO bots(name,app_id,app_secret_enc,enabled) VALUES($1,$2,$3,$4) RETURNING id::text", in.Name, in.AppID, enc, enabled).Scan(&id)
		if err == nil {
			_, err = tx.Exec(c, "INSERT INTO bot_services(bot_id,name) VALUES($1,$2) ON CONFLICT(bot_id) DO NOTHING", id, in.Name)
		}
		if err != nil || tx.Commit(c) != nil {
			fail(c, 500, "database_error", "保存机器人失败")
			return
		}
		created(c, gin.H{"id": id})
		return
	}
	var err error
	if in.AppSecret != "" {
		enc, _ := a.cipher.Encrypt(in.AppSecret)
		_, err = a.db.Exec(c, "UPDATE bots SET name=$1,app_id=$2,app_secret_enc=$3,enabled=$4,updated_at=now() WHERE id=$5", in.Name, in.AppID, enc, enabled, id)
	} else {
		_, err = a.db.Exec(c, "UPDATE bots SET name=$1,app_id=$2,enabled=$3,updated_at=now() WHERE id=$4", in.Name, in.AppID, enabled, id)
	}
	if err != nil {
		fail(c, 500, "database_error", "保存机器人失败")
		return
	}
	ok(c, gin.H{"id": id})
}

func (a *App) deleteBot(c *gin.Context) {
	a.deleteRecord(c, "DELETE FROM bots WHERE id=$1")
}

func (a *App) deleteConversation(c *gin.Context) {
	a.deleteRecord(c, "DELETE FROM conversations WHERE id=$1")
}
