// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package server

import (
	"errors"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"qjrxy/internal/buildinfo"
	"qjrxy/internal/cpdaily"
	"qjrxy/internal/diag"
	"qjrxy/internal/secure"
	"qjrxy/internal/store"
)

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeData(w, http.StatusOK, map[string]any{
		"status": "ok",
		"time":   time.Now().Format(time.RFC3339),
		"name":   "青禾 · 今日校园签到与查寝",
	})
}

// handleSelfTest 校验加密链路与数据库连通性，便于部署后自检。
func (s *Server) handleSelfTest(w http.ResponseWriter, r *http.Request) {
	result := map[string]any{
		"crypto": "ok", "database": "ok",
		"appVersion": buildinfo.Version, "clientVersion": cpdaily.AppVersion,
	}
	if err := cpdaily.CryptoSelfTest(); err != nil {
		log.Printf("自检加密链路失败：%v", err)
		result["crypto"] = "failed"
	}
	if _, err := s.svc.DB().CountUsers(r.Context()); err != nil {
		log.Printf("自检数据库失败：%v", err)
		result["database"] = "failed"
	}
	status := http.StatusOK
	if result["crypto"] != "ok" || result["database"] != "ok" {
		status = http.StatusInternalServerError
	}
	writeData(w, status, result)
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	// 自助注册已永久关闭：普通账号只能由已登录的管理员在后台创建。
	// 单用户模式没有账号体系，保留原有错误码方便前端/旧客户端判断。
	if s.svc.Config().SingleUser {
		writeError(w, &APIError{Status: http.StatusForbidden, Code: "single_user", Message: "单用户模式无需注册，打开即用；服务器多人使用请设置 QINGJIN_MULTI_USER=true"})
		return
	}
	writeError(w, &APIError{
		Status: http.StatusForbidden, Code: "registration_closed",
		Message: "自助注册已关闭，请联系管理员在后台开通账号",
	})
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	req.Username = strings.TrimSpace(req.Username)
	if utf8.RuneCountInString(req.Username) < 3 || utf8.RuneCountInString(req.Username) > 64 || req.Password == "" || len(req.Password) > 128 {
		writeError(w, badRequest("请输入有效的用户名和密码"))
		return
	}
	// 登录限流：挡住针对单账号的撞库，避免无限次尝试。
	limitKey := authLimitKey(r, req.Username)
	if ok, wait := s.loginLimiter.allow(limitKey, time.Now()); !ok {
		writeTooMany(w, wait)
		return
	}
	user, token, err := s.svc.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		writeError(w, err)
		return
	}
	s.loginLimiter.reset(limitKey)
	s.setTokenCookie(w, r, token)
	writeData(w, http.StatusOK, map[string]any{"user": user, "token": token})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	token := bearerToken(r)
	if token != "" {
		_ = s.svc.Logout(r.Context(), token)
	}
	http.SetCookie(w, &http.Cookie{
		Name: "qj_token", Value: "", Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPSRequest(r),
	})
	writeData(w, http.StatusOK, map[string]any{"message": "已退出登录"})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, err := s.svc.Authenticate(r.Context(), bearerToken(r))
	if err != nil && s.svc.Config().SingleUser {
		// 单用户模式：无 token 也返回本地用户，前端跳过登录页
		if user, err = s.ensureSingleUser(r.Context()); err != nil {
			log.Printf("单用户本地用户初始化失败：%v", err)
			writeError(w, &APIError{Status: http.StatusInternalServerError, Code: "internal_error", Message: "服务暂时不可用，请稍后重试"})
			return
		}
	}
	if err != nil {
		if errors.Is(err, store.ErrUserBanned) {
			writeError(w, err)
			return
		}
		writeError(w, unauthorized("未登录"))
		return
	}
	if s.svc.Config().SingleUser && user.MustChangePassword {
		// 单用户本地模式没有需要人工设置的登录密码，不能把本地自用锁死。
		copy := *user
		copy.MustChangePassword = false
		user = &copy
	}
	writeData(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) handleSchools(w http.ResponseWriter, r *http.Request) {
	keyword := r.URL.Query().Get("q")
	schools, err := s.svc.SearchSchools(r.Context(), keyword, 80)
	if err != nil {
		writeError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"schools": schools, "total": len(schools)})
}

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	features := []string{
		"manual-sign", "auto-plan", "multi-account", "photo",
		"password-login", "device-id",
	}
	writeData(w, http.StatusOK, map[string]any{
		// appVersion 是产品版本（页脚/关于页展示），clientVersion 才是模拟的
		// 今日校园客户端版本；两者混用会把 9.9.24 当成 Qjrxy 的版本号。
		"appVersion":    buildinfo.Version,
		"clientVersion": cpdaily.AppVersion,
		"apiVersion":    "v1",
		"serverTime":    time.Now().Format(time.RFC3339),
		"tokenTTLDay":   s.tokenTTL,
		"diagEnabled":   diag.Enabled(),
		"multiUser":     !s.svc.Config().SingleUser,
		// 局域网可访问地址：扫码授权需要手机用这些地址打开本机
		"lanUrls":  LANBaseURLs(s.svc.Config().Addr),
		"features": features,
	})
}

func (s *Server) issueSession(r *http.Request, userID int64) (string, error) {
	token := secure.NewToken()
	if err := s.svc.DB().CreateSession(r.Context(), token, userID, time.Duration(s.tokenTTL)*24*time.Hour); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Server) setTokenCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name: "qj_token", Value: token, Path: "/",
		MaxAge: s.tokenTTL * 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPSRequest(r),
	})
}
