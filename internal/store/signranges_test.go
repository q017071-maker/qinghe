// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package store

import (
	"context"
	"errors"
	"testing"
)

func TestSignRangeCacheRoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	user := mustUser(t, db)
	account, err := db.CreateAccount(ctx, &Account{
		UserID: user.ID, SchoolName: "测试学院", Username: "2023001", Host: "t.campusphere.net",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SignRangeByAccount(ctx, account.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("尚无缓存时应返回 ErrNotFound，得到 %v", err)
	}
	want := &SignRangeCache{
		AccountID: account.ID, Lon: 106.6684, Lat: 26.5652, Radius: 75,
		Address: "4号宿舍楼", TaskName: "智能查寝 · 4号宿舍楼",
	}
	if err := db.SaveSignRange(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := db.SignRangeByAccount(ctx, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Lon != want.Lon || got.Lat != want.Lat || got.Radius != want.Radius ||
		got.Address != want.Address || got.TaskName != want.TaskName || got.UpdatedAt == "" {
		t.Fatalf("缓存读取不一致：%+v", got)
	}
	if err := db.SaveSignRange(ctx, &SignRangeCache{
		AccountID: account.ID, Lon: 1, Lat: 2, Radius: 100, Address: "新签到点", TaskName: "新任务",
	}); err != nil {
		t.Fatal(err)
	}
	got, _ = db.SignRangeByAccount(ctx, account.ID)
	if got.Lon != 1 || got.Lat != 2 || got.Address != "新签到点" {
		t.Fatalf("缓存更新不一致：%+v", got)
	}
}
