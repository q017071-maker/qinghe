// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package store

import (
	"context"
	"testing"
)

func TestLocalLeaveResolutionRoundTrip(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	user := mustUser(t, db)
	account, err := db.CreateAccount(ctx, &Account{
		UserID: user.ID, SchoolName: "测试学院", Username: "2023001", Host: "t.campusphere.net",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ResolveLeaveLocally(ctx, account.ID, "leave-1", user.ID); err != nil {
		t.Fatal(err)
	}
	got, err := db.LocalLeaveResolutions(ctx, account.ID)
	if err != nil || !got["leave-1"] || len(got) != 1 {
		t.Fatalf("本地销假标记异常：%v %v", got, err)
	}
	// 重复标记应幂等，且只影响该账号。
	if err := db.ResolveLeaveLocally(ctx, account.ID, "leave-1", user.ID); err != nil {
		t.Fatal(err)
	}
	got, _ = db.LocalLeaveResolutions(ctx, account.ID+9999)
	if len(got) != 0 {
		t.Fatalf("不应串到其他账号：%v", got)
	}
}
