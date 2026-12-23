// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package server

import (
	"log"
	"net/http"
	"strconv"
	"strings"

	"qjrxy/internal/store"
)

type adminCreateUserRequest struct {
	Username    string `json:"username"`
	Nickname    string `json:"nickname"`
	Password    string `json:"password"`
	InitialUses int    `json:"initialUses"`
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.svc.AdminListUsers(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"users": users})
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	actor, err := requireUser(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	var req adminCreateUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	user, err := s.svc.AdminCreateUser(r.Context(), actor.ID, req.Username, req.Nickname, req.Password, req.InitialUses)
	if err != nil {
		writeError(w, err)
		return
	}
	log.Printf("[admin] %s 创建普通用户 %s（id=%d，初始次数=%d）", actor.Username, user.Username, user.ID, user.RemainingUses)
	writeData(w, http.StatusCreated, map[string]any{"user": user})
}

type adminQuotaRequest struct {
	Action string `json:"action"`
	Amount int64  `json:"amount"`
	Note   string `json:"note"`
}

func (s *Server) handleAdminAdjustQuota(w http.ResponseWriter, r *http.Request) {
	actor, err := requireUser(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	var req adminQuotaRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	user, err := s.svc.AdminAdjustQuota(r.Context(), actor.ID, id, req.Action, req.Amount, req.Note)
	if err != nil {
		writeError(w, err)
		return
	}
	log.Printf("[admin] %s 调整用户 %s（id=%d）次数：%s %d，当前剩余 %d", actor.Username, user.Username, user.ID, req.Action, req.Amount, user.RemainingUses)
	writeData(w, http.StatusOK, map[string]any{"user": user, "message": "次数已更新"})
}

func (s *Server) handleAdminBanUser(w http.ResponseWriter, r *http.Request) {
	s.setUserBanned(w, r, true)
}

func (s *Server) handleAdminUnbanUser(w http.ResponseWriter, r *http.Request) {
	s.setUserBanned(w, r, false)
}

func (s *Server) setUserBanned(w http.ResponseWriter, r *http.Request, banned bool) {
	actor, err := requireUser(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	user, err := s.svc.SetUserBanned(r.Context(), actor.ID, id, banned)
	if err != nil {
		writeError(w, err)
		return
	}
	action := "解封"
	if banned {
		action = "封禁"
	}
	log.Printf("[admin] %s %s用户 %s（id=%d）", actor.Username, action, user.Username, user.ID)
	writeData(w, http.StatusOK, map[string]any{"user": user, "message": "已" + action})
}

func parseLimitOffset(r *http.Request, defaultLimit int) (int, int) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > 200 {
		limit = 200
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func parseOptionalUserID(r *http.Request) (int64, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("userId"))
	if raw == "" {
		return 0, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest("userId 不合法")
	}
	return id, nil
}

// handleMyUsage 返回当前登录用户自己的次数流水；userID 永远来自会话上下文。
func (s *Server) handleMyUsage(w http.ResponseWriter, r *http.Request) {
	user, err := requireUser(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	limit, offset := parseLimitOffset(r, 50)
	records, total, err := s.svc.DB().ListUsageRecords(r.Context(), user.ID, limit, offset)
	if err != nil {
		writeError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"records": records, "total": total})
}

func (s *Server) handleAdminUsage(w http.ResponseWriter, r *http.Request) {
	userID, err := parseOptionalUserID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	limit, offset := parseLimitOffset(r, 50)
	records, total, err := s.svc.DB().ListUsageRecords(r.Context(), userID, limit, offset)
	if err != nil {
		writeError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"records": records, "total": total})
}

// handleAdminLogs 是管理员只读的执行记录视图，可按 userId 筛选；
// 普通用户的 /api/logs 仍只能查自己的 user.ID。
func (s *Server) handleAdminLogs(w http.ResponseWriter, r *http.Request) {
	userID, err := parseOptionalUserID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	limit, offset := parseLimitOffset(r, 50)
	q := r.URL.Query()
	filter := store.LogFilter{
		UserID:   userID,
		AllUsers: userID == 0,
		Status:   q.Get("status"),
		Kind:     q.Get("kind"),
		Limit:    limit,
		Offset:   offset,
	}
	logs, total, err := s.svc.DB().ListLogs(r.Context(), filter)
	if err != nil {
		writeError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{"logs": logs, "total": total})
}
