// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package store

import (
	"context"
	"database/sql"
	"errors"
)

// SignRangeCache 是该账号最近一次从学校任务读取到的签到点。
// 当学校暂时没有下发查寝任务时，用它复用学校此前下发的位置。
type SignRangeCache struct {
	AccountID int64
	Lon       float64
	Lat       float64
	Radius    float64
	Address   string
	TaskName  string
	UpdatedAt string
}

// SaveSignRange 保存或更新账号最近一次成功读取的学校签到点。
func (db *DB) SaveSignRange(ctx context.Context, rangeInfo *SignRangeCache) error {
	nowText := now()
	_, err := db.ExecContext(ctx, `
		INSERT INTO account_sign_ranges (account_id, lon, lat, radius, address, task_name, updated_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(account_id) DO UPDATE SET
			lon=excluded.lon, lat=excluded.lat, radius=excluded.radius,
			address=excluded.address, task_name=excluded.task_name, updated_at=excluded.updated_at`,
		rangeInfo.AccountID, rangeInfo.Lon, rangeInfo.Lat, rangeInfo.Radius, rangeInfo.Address, rangeInfo.TaskName, nowText)
	if err != nil {
		return err
	}
	rangeInfo.UpdatedAt = nowText
	return nil
}

// SignRangeByAccount 读取账号最近一次缓存的学校签到点。
func (db *DB) SignRangeByAccount(ctx context.Context, accountID int64) (*SignRangeCache, error) {
	row := db.QueryRowContext(ctx, `
		SELECT account_id, lon, lat, radius, address, task_name, updated_at
		FROM account_sign_ranges WHERE account_id=?`, accountID)
	var out SignRangeCache
	if err := row.Scan(&out.AccountID, &out.Lon, &out.Lat, &out.Radius, &out.Address, &out.TaskName, &out.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &out, nil
}
