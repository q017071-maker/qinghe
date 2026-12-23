// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package service

import (
	"context"
	"errors"
	"testing"

	"qjrxy/internal/store"
)

func TestRunTaskQuotaRefundOnPreflightFailure(t *testing.T) {
	svc, admin := newTestService(t)
	ctx := context.Background()
	user, err := svc.AdminCreateUser(ctx, admin.ID, "quota-user", "次数用户", "pass123456", 1)
	if err != nil {
		t.Fatal(err)
	}
	acc, err := svc.DB().CreateAccount(ctx, &store.Account{
		UserID: user.ID, SchoolName: "测试大学", Username: "2023002",
		Host: "t.campusphere.net", LoginStatus: "authorized",
		Cookies: encodeCookies(map[string]string{"sessionToken": "dummy"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.RunTask(ctx, RunOptions{UserID: user.ID, AccountID: acc.ID})
	if err == nil {
		t.Fatal("未绑定设备时应执行失败")
	}
	got, _ := svc.DB().UserByID(ctx, user.ID)
	if got.RemainingUses != 1 {
		t.Fatalf("失败后次数应退回 1，实际 %d", got.RemainingUses)
	}
	users, _ := svc.AdminListUsers(ctx)
	for _, u := range users {
		if u.ID == user.ID && u.UsedCount != 0 {
			t.Fatalf("失败不应计为成功使用：%+v", u)
		}
	}
	records, _, err := svc.DB().ListUsageRecords(ctx, user.ID, 10, 0)
	if err != nil || len(records) < 2 || records[0].Kind != store.UsageKindRefund {
		t.Fatalf("应有预扣+退款流水：%+v, err=%v", records, err)
	}

	if _, err := svc.AdminAdjustQuota(ctx, admin.ID, user.ID, "set", 0, "测试清零"); err != nil {
		t.Fatal(err)
	}
	_, err = svc.RunTask(ctx, RunOptions{UserID: user.ID, AccountID: acc.ID})
	if !errors.Is(err, store.ErrQuotaExhausted) {
		t.Fatalf("0 次应直接被服务端拦截，得到 %v", err)
	}
	got, _ = svc.DB().UserByID(ctx, user.ID)
	if got.RemainingUses != 0 {
		t.Fatalf("0 次拦截不应改变余额：%d", got.RemainingUses)
	}
}
