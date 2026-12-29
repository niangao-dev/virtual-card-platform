package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"virtual-card-platform/server/internal/store"
)

const (
	sessionCookie = "session"
	sessionTTL    = 7 * 24 * time.Hour
)

// dummyHash 让不存在的邮箱也做一次密码比对，避免从耗时看出邮箱是否注册。
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy"), bcrypt.DefaultCost)

func (a *api) register(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Username, Password, Invite string }
	if !readJSON(w, r, &in) {
		return
	}
	in.Email = strings.TrimSpace(in.Email)
	in.Username = strings.TrimSpace(in.Username)
	addr, err := mail.ParseAddress(in.Email)
	switch {
	case err != nil || addr.Address != in.Email || len(in.Email) > 254:
		writeError(w, http.StatusBadRequest, "invalid_email", "邮箱格式不正确")
		return
	case in.Username == "" || utf8.RuneCountInString(in.Username) > 32:
		writeError(w, http.StatusBadRequest, "invalid_username", "用户名需为 1 到 32 个字符")
		return
	case len(in.Password) < 8 || len(in.Password) > 72: // bcrypt 最多处理 72 字节
		writeError(w, http.StatusBadRequest, "invalid_password", "密码需为 8 到 72 位")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		serverError(w, r, err)
		return
	}
	u, err := a.db.CreateUser(r.Context(), store.NewUser{
		Email: in.Email, Username: in.Username, PasswordHash: string(hash),
		InviteCode: rand.Text()[:10], InvitedBy: strings.ToUpper(strings.TrimSpace(in.Invite)),
	})
	switch {
	case errors.Is(err, store.ErrEmailTaken):
		writeError(w, http.StatusConflict, "email_taken", "该邮箱已注册")
	case errors.Is(err, store.ErrInviteInvalid):
		writeError(w, http.StatusBadRequest, "invalid_invite", "邀请码无效")
	case err != nil:
		serverError(w, r, err)
	default:
		a.startSession(w, r, u, http.StatusCreated)
	}
}

func (a *api) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if !readJSON(w, r, &in) {
		return
	}
	u, hash, err := a.db.UserByEmail(r.Context(), strings.TrimSpace(in.Email))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		serverError(w, r, err)
		return
	}
	found := err == nil
	if !found {
		hash = string(dummyHash)
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil || !found {
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "邮箱或密码不正确")
		return
	}
	if u.Status == "banned" {
		writeError(w, http.StatusForbidden, "banned", "账户已被封禁，请联系客服")
		return
	}
	a.startSession(w, r, u, http.StatusOK)
}

func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := a.db.DeleteSession(r.Context(), hashToken(c.Value)); err != nil {
			serverError(w, r, err)
			return
		}
	}
	setCookie(w, r, "", -1)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *api) startSession(w http.ResponseWriter, r *http.Request, u store.User, status int) {
	token := rand.Text()
	if err := a.db.CreateSession(r.Context(), hashToken(token), u.ID, time.Now().Add(sessionTTL)); err != nil {
		serverError(w, r, err)
		return
	}
	setCookie(w, r, token, int(sessionTTL.Seconds()))
	writeJSON(w, status, u)
}

func (a *api) withUser(next userHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil {
			writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录")
			return
		}
		u, err := a.db.UserBySession(r.Context(), hashToken(c.Value))
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "登录已过期，请重新登录")
			return
		}
		if err != nil {
			serverError(w, r, err)
			return
		}
		if u.Status == "banned" {
			writeError(w, http.StatusUnauthorized, "banned", "账户已被封禁，请联系客服")
			return
		}
		next(w, r, u)
	}
}

func setCookie(w http.ResponseWriter, r *http.Request, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteLaxMode,
		Secure: r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https",
	})
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "请求格式不正确")
		return false
	}
	return true
}
