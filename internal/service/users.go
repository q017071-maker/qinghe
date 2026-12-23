// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"qjrxy/internal/secure"
	"qjrxy/internal/store"
)

const maxQuotaValue = 1_000_000

// AdminCreateUser 创建普通用户。公开注册已经关闭，这是创建普通用户的唯一入口；
// 角色固定为 user，创建者必须已经被服务器管理员鉴权中间件放行。
func (s *Service) AdminCreateUser(ctx context.Context, operatorID int64, username, nickname, password string, initialUses int) (*store.User, error) {
	username = strings.TrimSpace(username)
	nickname = strings.TrimSpace(nickname)
	if utf8.RuneCountInString(username) < 3 {
		return nil, errors.New("用户名至少 3 位")
	}
	if utf8.RuneCountInString(username) > 64 {
		return nil, errors.New("用户名不能超过 64 个字符")
	}
	if nickname == "" {
		nickname = username
	}
	if utf8.RuneCountInString(nickname) > 64 {
		return nil, errors.New("昵称不能超过 64 个字符")
	}
	if initialUses < 0 || initialUses > maxQuotaValue {
		return nil, errors.New("初始次数需在 0-1000000 之间")
	}
	if err := secure.ValidateUserPassword(username, password); err != nil {
		return nil, err
	}
	hash, err := secure.HashPassword(password)
	if err != nil {
		return nil, err
	}
	return s.db.CreateUserWithQuota(ctx, username, nickname, hash, int64(initialUses), operatorID)
}

// AdminListUsers 返回管理员用户列表以及剩余次数、净成功使用次数。
func (s *Service) AdminListUsers(ctx context.Context) ([]store.AdminUser, error) {
	return s.db.ListAdminUsers(ctx)
}

// AdminAdjustQuota 手动增加/减少/重置某个普通用户的剩余次数。
func (s *Service) AdminAdjustQuota(ctx context.Context, operatorID, targetID int64, action string, amount int64, note string) (*store.User, error) {
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > 200 {
		return nil, errors.New("备注不能超过 200 个字符")
	}
	if _, err := s.db.AdjustQuota(ctx, targetID, action, amount, operatorID, note); err != nil {
		return nil, err
	}
	return s.db.UserByID(ctx, targetID)
}

// SetUserBanned 封禁/解封普通用户。封禁立即删除该用户全部会话；
// 管理员账号（最高管理员）不能通过这个接口封禁。
func (s *Service) SetUserBanned(ctx context.Context, operatorID, targetID int64, banned bool) (*store.User, error) {
	target, err := s.db.UserByID(ctx, targetID)
	if err != nil {
		return nil, err
	}
	if target.Role == "admin" || target.ID == operatorID {
		return nil, errors.New("不能封禁管理员账号")
	}
	status := store.UserStatusActive
	if banned {
		status = store.UserStatusBanned
	}
	if err := s.db.UpdateUserStatus(ctx, target.ID, status); err != nil {
		return nil, err
	}
	if banned {
		if err := s.db.DeleteOtherSessions(ctx, target.ID, ""); err != nil {
			return nil, fmt.Errorf("账号已标记封禁，但清理会话失败：%w", err)
		}
	}
	return s.db.UserByID(ctx, target.ID)
}
