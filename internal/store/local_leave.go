// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package store

import (
	"context"
	"strings"
)

// ResolveLeaveLocally 记录管理员在青禾本地把某条请假标为已销假。
// 该标记只影响本地任务显示，不改变学校服务器的真实状态。
func (db *DB) ResolveLeaveLocally(ctx context.Context, accountID int64, leaveID string, operatorID int64) error {
	leaveID = strings.TrimSpace(leaveID)
	if accountID <= 0 || leaveID == "" {
		return ErrNotFound
	}
	_, err := db.ExecContext(ctx, `
		INSERT INTO local_leave_resolutions (account_id, leave_id, resolved_by, resolved_at)
		VALUES (?,?,?,?)
		ON CONFLICT(account_id, leave_id) DO UPDATE SET
			resolved_by=excluded.resolved_by, resolved_at=excluded.resolved_at`,
		accountID, leaveID, operatorID, now())
	return err
}

// LocalLeaveResolutions 返回一个账号在本地已被人工标为已销假的请假编号集合。
func (db *DB) LocalLeaveResolutions(ctx context.Context, accountID int64) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT leave_id FROM local_leave_resolutions WHERE account_id=?`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}
