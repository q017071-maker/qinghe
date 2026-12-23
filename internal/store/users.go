// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrNotFound 表示记录不存在。
var ErrNotFound = errors.New("记录不存在")

// ErrUserBanned 表示账号已被管理员封禁。
var ErrUserBanned = errors.New("账号已被管理员封禁")

// 用户状态常量。次数用尽不落库修改 status，而是由剩余次数实时推导：
// 管理员增加次数后即可恢复，不需要再人工解封一次。
const (
	UserStatusActive = "active"
	UserStatusBanned = "banned"
)

const currentPasswordPolicyVersion = 1

const userColumns = `id, username, nickname, password_hash, role, theme, created_at,
	remaining_uses, status, password_policy_version`

// User 是平台用户。
type User struct {
	ID                 int64  `json:"id"`
	Username           string `json:"username"`
	Nickname           string `json:"nickname"`
	Role               string `json:"role"`
	Theme              string `json:"theme"`
	CreatedAt          string `json:"createdAt"`
	RemainingUses      int    `json:"remainingUses"`
	Status             string `json:"status"`
	Unlimited          bool   `json:"unlimited"`
	MustChangePassword bool   `json:"mustChangePassword"`
	PasswordHash       string `json:"-"`
	PasswordVersion    int    `json:"-"`
}

// CreateUser 新建用户。
func (db *DB) CreateUser(ctx context.Context, username, nickname, passwordHash string) (*User, error) {
	username = normalize(username)
	if username == "" {
		return nil, errors.New("用户名不能为空")
	}
	res, err := db.ExecContext(ctx, `
		INSERT INTO users (username, nickname, password_hash, role, created_at)
		VALUES (?, ?, ?, 'user', ?)`,
		username, nickname, passwordHash, now())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, errors.New("该用户名已被注册")
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return db.UserByID(ctx, id)
}

// UserByID 按 ID 查询用户。
func (db *DB) UserByID(ctx context.Context, id int64) (*User, error) {
	row := db.QueryRowContext(ctx, `
		SELECT `+userColumns+`
		FROM users WHERE id = ?`, id)
	return scanUser(row)
}

// UserByUsername 按用户名查询（登录用）。
func (db *DB) UserByUsername(ctx context.Context, username string) (*User, error) {
	row := db.QueryRowContext(ctx, `
		SELECT `+userColumns+`
		FROM users WHERE username = ?`, normalize(username))
	return scanUser(row)
}

// FirstUser 返回最早创建的用户（单用户模式落到已有数据时使用）。
func (db *DB) FirstUser(ctx context.Context) (*User, error) {
	row := db.QueryRowContext(ctx, `
		SELECT `+userColumns+`
		FROM users ORDER BY id LIMIT 1`)
	return scanUser(row)
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanUser(row rowScanner) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.Nickname, &u.PasswordHash, &u.Role,
		&u.Theme, &u.CreatedAt, &u.RemainingUses, &u.Status, &u.PasswordVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.Unlimited = u.Role == "admin"
	u.MustChangePassword = u.Unlimited && u.PasswordVersion < currentPasswordPolicyVersion
	return &u, nil
}

// CountUsers 返回用户总数（用于首次启动创建管理员）。
func (db *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// UpdateUserTheme 保存主题偏好。
func (db *DB) UpdateUserTheme(ctx context.Context, userID int64, theme string) error {
	_, err := db.ExecContext(ctx, `UPDATE users SET theme = ? WHERE id = ?`, theme, userID)
	return err
}

// UpdateUserPassword 更新密码哈希。
func (db *DB) UpdateUserPassword(ctx context.Context, userID int64, hash string) error {
	_, err := db.ExecContext(ctx,
		`UPDATE users SET password_hash = ?, password_policy_version = ? WHERE id = ?`,
		hash, currentPasswordPolicyVersion, userID)
	return err
}

// MarkPasswordPolicyCurrent 标记账号的密码已经满足当前策略。
// 用于首次通过可信入口（环境变量/首次初始化）创建的管理员，避免首次登录强制改密。
func (db *DB) MarkPasswordPolicyCurrent(ctx context.Context, userID int64) error {
	_, err := db.ExecContext(ctx, `UPDATE users SET password_policy_version = ? WHERE id = ?`,
		currentPasswordPolicyVersion, userID)
	return err
}

// UpdateUserStatus 设置账号状态（active / banned）。
func (db *DB) UpdateUserStatus(ctx context.Context, userID int64, status string) error {
	if status != UserStatusActive && status != UserStatusBanned {
		return errors.New("未知用户状态：" + status)
	}
	res, err := db.ExecContext(ctx,
		`UPDATE users SET status = ? WHERE id = ? AND role <> 'admin'`, status, userID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("不能修改管理员账号或账号不存在")
	}
	return nil
}

// DeleteOtherSessions 删除该用户除 keepToken 之外的全部会话（改密后调用）。
//
// 密码一旦被改，旧密码签发的 token 就不该继续有效——否则账号被盗后
// 改密形同虚设，攻击者手里的 30 天 token 照样能用。
func (db *DB) DeleteOtherSessions(ctx context.Context, userID int64, keepToken string) error {
	if strings.TrimSpace(keepToken) == "" {
		_, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, userID)
		return err
	}
	_, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND token <> ?`, userID, keepToken)
	return err
}

// ---------- 会话 ----------

// CreateSession 写入登录会话。
func (db *DB) CreateSession(ctx context.Context, token string, userID int64, ttl time.Duration) error {
	_, err := db.ExecContext(ctx,
		`INSERT INTO sessions (token, user_id, expires_at, created_at) VALUES (?, ?, ?, ?)`,
		token, userID, time.Now().Add(ttl).Format(time.RFC3339), now())
	return err
}

// SessionUser 校验会话并返回用户。
func (db *DB) SessionUser(ctx context.Context, token string) (*User, error) {
	var userID int64
	var expires string
	err := db.QueryRowContext(ctx, `SELECT user_id, expires_at FROM sessions WHERE token = ?`, token).
		Scan(&userID, &expires)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	exp, err := time.Parse(time.RFC3339, expires)
	if err != nil || time.Now().After(exp) {
		_, _ = db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token)
		return nil, ErrNotFound
	}
	return db.UserByID(ctx, userID)
}

// DeleteSession 注销会话。
func (db *DB) DeleteSession(ctx context.Context, token string) error {
	_, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE token = ?`, token)
	return err
}

// PurgeExpiredSessions 清理过期会话。
func (db *DB) PurgeExpiredSessions(ctx context.Context) error {
	_, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at < ?`, now())
	return err
}

// UpdateUserRole 设置用户角色（admin/user）。
// 仅用于「首个注册用户成为管理员」与服务端预置管理员两类场景；
// 普通的运行时角色变更不在产品范围内。
func (db *DB) UpdateUserRole(ctx context.Context, userID int64, role string) error {
	if role != "admin" && role != "user" {
		return errors.New("未知角色：" + role)
	}
	_, err := db.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, role, userID)
	return err
}
