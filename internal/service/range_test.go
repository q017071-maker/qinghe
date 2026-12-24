// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package service

import (
	"context"
	"testing"

	"qjrxy/internal/store"
)

func TestFallbackSignRangeUsesSavedAndCachedPoints(t *testing.T) {
	svc, user := newTestService(t)
	account := newTestAccount(t, svc, user.ID)
	ctx := context.Background()

	// 有已保存位置时，即使没有当日查寝任务也直接复用。
	account.Lon, account.Lat, account.Address = 106.6, 26.5, "已保存的宿舍楼"
	if err := svc.DB().UpdateAccount(ctx, account); err != nil {
		t.Fatal(err)
	}
	rng, err := svc.fallbackSignRange(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if !rng.Cached || rng.Lon != 106.6 || rng.Lat != 26.5 || rng.Address != "已保存的宿舍楼" {
		t.Fatalf("应复用已保存位置：%+v", rng)
	}

	// 没有已保存位置时，复用此前从学校任务读取到的签到点。
	if err := svc.DB().SaveSignRange(ctx, &store.SignRangeCache{
		AccountID: account.ID, Lon: 107.1, Lat: 27.2, Radius: 80,
		Address: "上次学校签到点", TaskName: "智能查寝 · 2号宿舍楼",
	}); err != nil {
		t.Fatal(err)
	}
	account.Lon, account.Lat, account.Address = 0, 0, ""
	rng, err = svc.fallbackSignRange(ctx, account)
	if err != nil {
		t.Fatal(err)
	}
	if !rng.Cached || rng.Lon != 107.1 || rng.Lat != 27.2 || rng.Radius != 80 || rng.TaskName != "智能查寝 · 2号宿舍楼" {
		t.Fatalf("应复用学校签到点缓存：%+v", rng)
	}
}
