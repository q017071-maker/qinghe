// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// 次数流水类型。次数余额永远是 users.remaining_uses，流水只追加、不修改。
const (
	UsageKindConsume       = "consume"
	UsageKindRefund        = "refund"
	UsageKindAdminAdd      = "admin_add"
	UsageKindAdminSubtract = "admin_subtract"
	UsageKindAdminSet      = "admin_set"
)

// 次数相关错误。
var (
	ErrQuotaExhausted = errors.New("剩余次数为 0，核心功能已停用；请联系管理员增加次数")
	ErrAdminUnlimited = errors.New("管理员不受次数限制")
)

// UsageReservation 是一次扣次预占。成功执行保留预扣，失败退款。
type UsageReservation struct {
	EntryID      int64
	UserID       int64
	AccountID    int64
	Charged      bool
	Unlimited    bool
	BalanceAfter int
}

// UsageRecord 是给管理员/用户查看的次数流水。
type UsageRecord struct {
	ID           int64  `json:"id"`
	UserID       int64  `json:"userId"`
	Username     string `json:"username"`
	AccountID    int64  `json:"accountId"`
	AccountAlias string `json:"accountAlias,omitempty"`
	OperatorID   int64  `json:"operatorId"`
	OperatorName string `json:"operatorName,omitempty"`
	Kind         string `json:"kind"`
	Delta        int64  `json:"delta"`
	BalanceAfter int64  `json:"balanceAfter"`
	Source       string `json:"source"`
	Note         string `json:"note"`
	CreatedAt    string `json:"createdAt"`
}

// AdminUser 是管理员列表中的用户视图。
type AdminUser struct {
	User
	UsedCount    int `json:"usedCount"`
	AccountCount int `json:"accountCount"`
}

// ReserveUsage 原子预占一次使用次数。
//
// 余额检查与 UPDATE 在同一事务里完成（UPDATE 自身也带 remaining_uses > 0
// 条件）；管理员不占次数。执行成功调用方保留预扣，失败必须调用
// RefundUsage 退回。0 次仍可登录，但不能进入执行阶段。
func (db *DB) ReserveUsage(ctx context.Context, userID, accountID int64, source string) (*UsageReservation, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	var role, status string
	var remaining int
	if err := tx.QueryRowContext(ctx, `SELECT role, status, remaining_uses FROM users WHERE id = ?`, userID).
		Scan(&role, &status, &remaining); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if role == "admin" {
		return &UsageReservation{UserID: userID, AccountID: accountID, Unlimited: true}, nil
	}
	if status == UserStatusBanned {
		return nil, ErrUserBanned
	}
	if remaining <= 0 {
		return nil, ErrQuotaExhausted
	}
	res, err := tx.ExecContext(ctx, `
		UPDATE users SET remaining_uses = remaining_uses - 1
		WHERE id = ? AND status = ? AND remaining_uses > 0`, userID, UserStatusActive)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, ErrQuotaExhausted
	}
	var balance int
	if err := tx.QueryRowContext(ctx, `SELECT remaining_uses FROM users WHERE id = ?`, userID).Scan(&balance); err != nil {
		return nil, err
	}
	insert, err := tx.ExecContext(ctx, `
		INSERT INTO usage_ledger
			(user_id, account_id, kind, delta, balance_after, source, note, operator_id, related_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 0, 0, ?)`,
		userID, accountID, UsageKindConsume, -1, balance, source, "执行预扣", now())
	if err != nil {
		return nil, err
	}
	id, _ := insert.LastInsertId()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &UsageReservation{EntryID: id, UserID: userID, AccountID: accountID, Charged: true, BalanceAfter: balance}, nil
}

// RefundUsage 退回一次未成功的执行预扣。related_id + 部分唯一索引确保同一次
// 预占不会被重复退回。余额变动与退款流水在同一事务中提交。
func (db *DB) RefundUsage(ctx context.Context, reservation *UsageReservation, note string) error {
	if reservation == nil || !reservation.Charged || reservation.Unlimited {
		return nil
	}
	if strings.TrimSpace(note) == "" {
		note = "执行未成功，退回次数"
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var existing int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM usage_ledger WHERE kind = ? AND related_id = ?`,
		UsageKindRefund, reservation.EntryID).Scan(&existing); err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE users SET remaining_uses = remaining_uses + 1 WHERE id = ?`, reservation.UserID); err != nil {
		return err
	}
	var balance int
	if err := tx.QueryRowContext(ctx, `SELECT remaining_uses FROM users WHERE id = ?`, reservation.UserID).Scan(&balance); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO usage_ledger
			(user_id, account_id, kind, delta, balance_after, source, note, operator_id, related_id, created_at)
		VALUES (?, ?, ?, 1, ?, 'system', ?, 0, ?, ?)`,
		reservation.UserID, reservation.AccountID, UsageKindRefund, balance, note, reservation.EntryID, now()); err != nil {
		return err
	}
	return tx.Commit()
}

// AdjustQuota 是管理员手动增加/减少/设为指定次数的唯一写入口。
func (db *DB) AdjustQuota(ctx context.Context, userID int64, action string, amount int64, operatorID int64, note string) (int64, error) {
	if action != "add" && action != "subtract" && action != "set" {
		return 0, errors.New("未知次数操作")
	}
	if action == "add" || action == "subtract" {
		if amount <= 0 {
			return 0, errors.New("增减次数必须大于 0")
		}
	}
	if action == "set" && amount < 0 {
		return 0, errors.New("剩余次数不能为负数")
	}
	if amount > 1_000_000 {
		return 0, errors.New("单次调整不能超过 1000000")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var role string
	var remaining int64
	if err := tx.QueryRowContext(ctx, `SELECT role, remaining_uses FROM users WHERE id = ?`, userID).
		Scan(&role, &remaining); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	if role == "admin" {
		return 0, ErrAdminUnlimited
	}
	next := remaining
	kind := ""
	switch action {
	case "add":
		next = remaining + amount
		kind = UsageKindAdminAdd
	case "subtract":
		next = remaining - amount
		kind = UsageKindAdminSubtract
	case "set":
		next = amount
		kind = UsageKindAdminSet
	}
	if next < 0 {
		return 0, fmt.Errorf("不能减少到负数：当前剩余 %d 次", remaining)
	}
	if next > 1_000_000 {
		return 0, errors.New("剩余次数不能超过 1000000")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE users SET remaining_uses = ? WHERE id = ?`, next, userID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO usage_ledger
			(user_id, account_id, kind, delta, balance_after, source, note, operator_id, related_id, created_at)
		VALUES (?, 0, ?, ?, ?, 'admin', ?, ?, 0, ?)`,
		userID, kind, next-remaining, next, strings.TrimSpace(note), operatorID, now()); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return next, nil
}

// ListAdminUsers 返回所有用户，并附带净成功使用次数和绑定账号数。
func (db *DB) ListAdminUsers(ctx context.Context) ([]AdminUser, error) {
	rows, err := db.QueryContext(ctx, `
		SELECT `+userColumns+`,
			COALESCE((SELECT SUM(CASE kind WHEN 'consume' THEN 1 WHEN 'refund' THEN -1 ELSE 0 END)
			          FROM usage_ledger ul WHERE ul.user_id = users.id), 0),
			(SELECT COUNT(*) FROM accounts a WHERE a.user_id = users.id)
		FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AdminUser{}
	for rows.Next() {
		var a AdminUser
		var u = &a.User
		var passwordHash string
		if err := rows.Scan(&u.ID, &u.Username, &u.Nickname, &passwordHash, &u.Role, &u.Theme, &u.CreatedAt,
			&u.RemainingUses, &u.Status, &u.PasswordVersion, &a.UsedCount, &a.AccountCount); err != nil {
			return nil, err
		}
		u.PasswordHash = passwordHash
		u.Unlimited = u.Role == "admin"
		u.MustChangePassword = u.Unlimited && u.PasswordVersion < currentPasswordPolicyVersion
		out = append(out, a)
	}
	return out, rows.Err()
}

// CreateUserWithQuota 是管理员开普通账号的唯一存储入口：角色固定为 user，
// 新账号立即拥有初始次数，且第一笔流水与用户创建在同一事务里。
func (db *DB) CreateUserWithQuota(ctx context.Context, username, nickname, passwordHash string, initialUses, operatorID int64) (*User, error) {
	username = normalize(username)
	if username == "" {
		return nil, errors.New("用户名不能为空")
	}
	if initialUses < 0 || initialUses > 1_000_000 {
		return nil, errors.New("初始次数需在 0-1000000 之间")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `
		INSERT INTO users
			(username, nickname, password_hash, role, remaining_uses, status, password_policy_version, theme, created_at)
		VALUES (?, ?, ?, 'user', ?, ?, ?, 'light', ?)`,
		username, nickname, passwordHash, initialUses, UserStatusActive, currentPasswordPolicyVersion, now())
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, errors.New("该用户名已被使用")
		}
		return nil, err
	}
	userID, _ := res.LastInsertId()
	if initialUses > 0 {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO usage_ledger
				(user_id, account_id, kind, delta, balance_after, source, note, operator_id, related_id, created_at)
			VALUES (?, 0, ?, ?, ?, 'admin', '新建用户初始次数', ?, 0, ?)`,
			userID, UsageKindAdminAdd, initialUses, initialUses, operatorID, now()); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return db.UserByID(ctx, userID)
}

// ListUsageRecords 分页读取次数流水。userID=0 表示全部用户（只允许管理端调用）。
func (db *DB) ListUsageRecords(ctx context.Context, userID int64, limit, offset int) ([]UsageRecord, int, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	where := ""
	args := []any{}
	if userID > 0 {
		where = " WHERE ul.user_id = ?"
		args = append(args, userID)
	}
	var total int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM usage_ledger ul`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append(args, limit, offset)
	rows, err := db.QueryContext(ctx, `
		SELECT ul.id, ul.user_id, COALESCE(u.username,''), ul.account_id, COALESCE(a.alias,''),
		       ul.operator_id, COALESCE(op.username,''), ul.kind, ul.delta, ul.balance_after,
		       ul.source, ul.note, ul.created_at
		FROM usage_ledger ul
		LEFT JOIN users u ON u.id = ul.user_id
		LEFT JOIN users op ON op.id = ul.operator_id
		LEFT JOIN accounts a ON a.id = ul.account_id`+where+`
		ORDER BY ul.id DESC LIMIT ? OFFSET ?`, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []UsageRecord{}
	for rows.Next() {
		var r UsageRecord
		if err := rows.Scan(&r.ID, &r.UserID, &r.Username, &r.AccountID, &r.AccountAlias,
			&r.OperatorID, &r.OperatorName, &r.Kind, &r.Delta, &r.BalanceAfter,
			&r.Source, &r.Note, &r.CreatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, r)
	}
	return out, total, rows.Err()
}
