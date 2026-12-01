package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
)

func randomToken() (string, []byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	t := hex.EncodeToString(b)
	h := sha256.Sum256([]byte(t))
	return t, h[:], nil
}

func (a *App) login(c *gin.Context) {
	var in struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if c.ShouldBindJSON(&in) != nil {
		fail(c, 400, "invalid_request", "请输入用户名和密码")
		return
	}
	var id, hash string
	if err := a.db.QueryRow(c, "SELECT id::text,password_hash FROM admin_users WHERE username=$1", in.Username).Scan(&id, &hash); err != nil || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
		fail(c, 401, "invalid_credentials", "用户名或密码错误")
		return
	}
	t, h, err := randomToken()
	if err != nil {
		fail(c, 500, "internal_error", "创建会话失败")
		return
	}
	exp := time.Now().Add(7 * 24 * time.Hour)
	if _, err = a.db.Exec(c, "INSERT INTO admin_sessions(user_id,token_hash,expires_at) VALUES($1,$2,$3)", id, h, exp); err != nil {
		fail(c, 500, "internal_error", "创建会话失败")
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: "aibot_session", Value: t, Path: "/", HttpOnly: true, Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, Expires: exp})
	ok(c, gin.H{"id": id, "username": in.Username})
}

func (a *App) logout(c *gin.Context) {
	if t, err := c.Cookie("aibot_session"); err == nil {
		h := sha256.Sum256([]byte(t))
		_, _ = a.db.Exec(c, "DELETE FROM admin_sessions WHERE token_hash=$1", h[:])
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: "aibot_session", Value: "", Path: "/", HttpOnly: true, MaxAge: -1})
	ok(c, gin.H{"loggedOut": true})
}

func (a *App) requireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		t, err := c.Cookie("aibot_session")
		if err != nil {
			fail(c, 401, "unauthorized", "请先登录")
			return
		}
		h := sha256.Sum256([]byte(t))
		var id, user string
		err = a.db.QueryRow(c, "SELECT u.id::text,u.username FROM admin_sessions s JOIN admin_users u ON u.id=s.user_id WHERE s.token_hash=$1 AND s.expires_at>now()", h[:]).Scan(&id, &user)
		if err != nil {
			fail(c, 401, "unauthorized", "会话已失效")
			return
		}
		c.Set("userId", id)
		c.Set("username", user)
		c.Next()
	}
}

func (a *App) me(c *gin.Context) {
	ok(c, gin.H{"id": c.GetString("userId"), "username": c.GetString("username")})
}

func (a *App) changePassword(c *gin.Context) {
	var in struct {
		Current string `json:"currentPassword"`
		New     string `json:"newPassword"`
	}
	if c.ShouldBindJSON(&in) != nil || len(in.New) < 8 {
		fail(c, 400, "invalid_request", "新密码至少8位")
		return
	}
	var hash string
	_ = a.db.QueryRow(c, "SELECT password_hash FROM admin_users WHERE id=$1", c.GetString("userId")).Scan(&hash)
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) != nil {
		fail(c, 400, "invalid_password", "当前密码错误")
		return
	}
	h, _ := bcrypt.GenerateFromPassword([]byte(in.New), bcrypt.DefaultCost)
	token, _ := c.Cookie("aibot_session")
	tokenHash := sha256.Sum256([]byte(token))
	tx, err := a.db.Begin(c)
	if err != nil {
		fail(c, 500, "database_error", "更新密码失败")
		return
	}
	defer tx.Rollback(c)
	if _, err = tx.Exec(c, "UPDATE admin_users SET password_hash=$1,updated_at=now() WHERE id=$2", string(h), c.GetString("userId")); err == nil {
		_, err = tx.Exec(c, "DELETE FROM admin_sessions WHERE user_id=$1 AND token_hash<>$2", c.GetString("userId"), tokenHash[:])
	}
	if err != nil || tx.Commit(c) != nil {
		fail(c, 500, "database_error", "更新密码失败")
		return
	}
	ok(c, gin.H{"changed": true})
}
