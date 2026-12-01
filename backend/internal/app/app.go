package app

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"time"

	"ai-bot/backend/internal/config"
	"ai-bot/backend/internal/secure"
	"ai-bot/backend/internal/storage"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type App struct {
	cfg       config.Config
	db        *pgxpool.Pool
	cipher    *secure.Cipher
	files     *storage.Local
	images    *storage.Local
	imageHTTP *http.Client
	log       *slog.Logger

	events adminEvents
}

func New(ctx context.Context, cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger) (*App, error) {
	c, err := secure.NewCipher(cfg.MasterKey)
	if err != nil {
		return nil, err
	}
	f, err := storage.NewLocal(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	images, err := storage.NewLocal(filepath.Join(cfg.DataDir, "message-images"))
	if err != nil {
		return nil, err
	}
	a := &App{cfg: cfg, db: pool, cipher: c, files: f, images: images, imageHTTP: newSafeImageHTTPClient(), log: logger}
	if err := a.ensureRuntimeSettings(ctx); err != nil {
		return nil, err
	}
	if err := a.recoverTasks(ctx); err != nil {
		return nil, err
	}
	if err := a.ensureAdmin(ctx); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *App) recoverTasks(ctx context.Context) error {
	queries := []string{
		"UPDATE message_stages SET status='failed',detail='服务重启，结束时间未记录' WHERE status='processing'",
		"UPDATE inbox_tasks SET status='pending',locked_at=NULL,next_attempt_at=now(),updated_at=now() WHERE status='processing'",
		"UPDATE outbox_tasks SET status='pending',locked_at=NULL,next_attempt_at=now(),updated_at=now() WHERE status='processing'",
		"UPDATE knowledge_documents SET status='pending',next_attempt_at=now(),updated_at=now() WHERE status='processing'",
		"UPDATE agent_jobs SET status='pending',locked_at=NULL,next_attempt_at=now(),updated_at=now() WHERE status='processing'",
	}
	for _, query := range queries {
		if _, err := a.db.Exec(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) ensureAdmin(ctx context.Context) error {
	var exists bool
	if err := a.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM admin_users)").Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	h, err := bcrypt.GenerateFromPassword([]byte(a.cfg.AdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = a.db.Exec(ctx, "INSERT INTO admin_users(username,password_hash) VALUES($1,$2)", a.cfg.AdminUsername, string(h))
	return err
}

func ok(c *gin.Context, data any)      { c.JSON(http.StatusOK, gin.H{"data": data}) }
func created(c *gin.Context, data any) { c.JSON(http.StatusCreated, gin.H{"data": data}) }
func fail(c *gin.Context, status int, code, msg string) {
	c.AbortWithStatusJSON(status, gin.H{"error": gin.H{"code": code, "message": msg}})
}

func (a *App) requestLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		a.log.Info("http request", "method", c.Request.Method, "path", c.Request.URL.Path, "status", c.Writer.Status(), "latency", time.Since(start))
	}
}

func rowsJSON(rows pgx.Rows) ([]map[string]any, error) {
	defer rows.Close()
	return pgx.CollectRows(rows, pgx.RowToMap)
}

func queryList(c *gin.Context, a *App, sql string, args ...any) {
	rows, err := a.db.Query(c, sql, args...)
	if err != nil {
		fail(c, 500, "database_error", "读取数据失败")
		return
	}
	data, err := rowsJSON(rows)
	if err != nil {
		fail(c, 500, "database_error", "读取数据失败")
		return
	}
	ok(c, data)
}

func (a *App) deleteRecord(c *gin.Context, statement string) {
	if parseUUID(c.Param("id")) != nil {
		fail(c, 400, "invalid_id", "ID 格式无效")
		return
	}
	tag, err := a.db.Exec(c, statement, c.Param("id"))
	if err != nil {
		a.log.Error("delete record", "error", err)
		fail(c, 500, "database_error", "删除失败")
		return
	}
	if tag.RowsAffected() == 0 {
		fail(c, 404, "not_found", "记录不存在")
		return
	}
	ok(c, gin.H{"deleted": true})
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func parseUUID(v string) error { _, err := uuid.Parse(v); return err }
func jsonValue(v any) []byte   { b, _ := json.Marshal(v); return b }
