// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package store

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func newQuotaUser(t *testing.T, db *DB, remaining int64) *User {
	t.Helper()
	u, err := db.CreateUserWithQuota(context.Background(), "quota-user", "测试用户", "hash", remaining, 1)
	if err != nil {
		t.Fatalf("创建配额用户失败：%v", err)
	}
	return u
}

func TestReserveRefundUsage(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := newQuotaUser(t, db, 5)
	if !u.Unlimited && u.RemainingUses != 5 {
		t.Fatalf("初始剩余次数 = %d", u.RemainingUses)
	}
	res, err := db.ReserveUsage(ctx, u.ID, 0, "manual")
	if err != nil || !res.Charged || res.Unlimited {
		t.Fatalf("ReserveUsage = %+v, %v", res, err)
	}
	again, _ := db.UserByID(ctx, u.ID)
	if again.RemainingUses != 4 {
		t.Fatalf("预扣后剩余 = %d", again.RemainingUses)
	}
	if err := db.RefundUsage(ctx, res, "测试失败退回"); err != nil {
		t.Fatal(err)
	}
	// 同一次预占不能重复退款。
	if err := db.RefundUsage(ctx, res, "重复调用"); err != nil {
		t.Fatal(err)
	}
	again, _ = db.UserByID(ctx, u.ID)
	if again.RemainingUses != 5 {
		t.Fatalf("退款后剩余 = %d", again.RemainingUses)
	}
	users, _ := db.ListAdminUsers(ctx)
	if len(users) != 1 || users[0].UsedCount != 0 {
		t.Fatalf("退款后不应计为成功使用：%+v", users)
	}
	kept, err := db.ReserveUsage(ctx, u.ID, 0, "auto")
	if err != nil {
		t.Fatal(err)
	}
	_ = kept
	users, _ = db.ListAdminUsers(ctx)
	if users[0].UsedCount != 1 || users[0].RemainingUses != 4 {
		t.Fatalf("成功使用后统计不对：%+v", users[0])
	}
	if _, _, err := db.ListUsageRecords(ctx, u.ID, 50, 0); err != nil {
		t.Fatal(err)
	}
}

func TestReserveUsageConcurrentAndZero(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := newQuotaUser(t, db, 1)
	const n = 12
	var wg sync.WaitGroup
	ok, exhausted := 0, 0
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := db.ReserveUsage(ctx, u.ID, 0, "manual")
			if err == nil {
				ok++
			} else if errors.Is(err, ErrQuotaExhausted) {
				exhausted++
			} else {
				t.Errorf("并发预扣错误 = %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 1 || exhausted != n-1 {
		t.Fatalf("并发预扣成功=%d 用尽=%d，期望 1/%d", ok, exhausted, n-1)
	}
	again, _ := db.UserByID(ctx, u.ID)
	if again.RemainingUses != 0 {
		t.Fatalf("并发后余额 = %d", again.RemainingUses)
	}
	if _, err := db.ReserveUsage(ctx, u.ID, 0, "manual"); !errors.Is(err, ErrQuotaExhausted) {
		t.Fatalf("0 次预扣应为 ErrQuotaExhausted，得到 %v", err)
	}
}

func TestAdjustQuotaAndAdminExempt(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := newQuotaUser(t, db, 10)
	got, err := db.AdjustQuota(ctx, u.ID, "add", 5, 1, "充值")
	if err != nil || got != 15 {
		t.Fatalf("add = %d, %v", got, err)
	}
	got, err = db.AdjustQuota(ctx, u.ID, "subtract", 3, 1, "扣减")
	if err != nil || got != 12 {
		t.Fatalf("subtract = %d, %v", got, err)
	}
	got, err = db.AdjustQuota(ctx, u.ID, "set", 4, 1, "重置")
	if err != nil || got != 4 {
		t.Fatalf("set = %d, %v", got, err)
	}
	if _, err := db.AdjustQuota(ctx, u.ID, "subtract", 5, 1, ""); err == nil {
		t.Fatal("不允许扣成负数")
	}
	again, _ := db.UserByID(ctx, u.ID)
	if again.RemainingUses != 4 {
		t.Fatalf("失败调整不应改变余额：%d", again.RemainingUses)
	}
	recs, total, err := db.ListUsageRecords(ctx, u.ID, 50, 0)
	if err != nil || total != 4 || len(recs) < 1 {
		t.Fatalf("流水 = %d(%v), err=%v", total, recs, err)
	}
	admin, err := db.CreateUserWithQuota(ctx, "admin-quota", "管理员", "hash", 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateUserRole(ctx, admin.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	r, err := db.ReserveUsage(ctx, admin.ID, 0, "manual")
	if err != nil || !r.Unlimited || r.Charged {
		t.Fatalf("管理员应不限次数：%+v, %v", r, err)
	}
	if _, err := db.AdjustQuota(ctx, admin.ID, "add", 1, 1, ""); !errors.Is(err, ErrAdminUnlimited) {
		t.Fatalf("管理员不应当被调整次数，得到 %v", err)
	}
}

func TestBannedUserReserve(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := newQuotaUser(t, db, 3)
	if err := db.UpdateUserStatus(ctx, u.ID, UserStatusBanned); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReserveUsage(ctx, u.ID, 0, "manual"); !errors.Is(err, ErrUserBanned) {
		t.Fatalf("封禁用户预扣应报 ErrUserBanned，得到 %v", err)
	}
	if err := db.UpdateUserStatus(ctx, u.ID, UserStatusActive); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReserveUsage(ctx, u.ID, 0, "manual"); err != nil {
		t.Fatalf("解封后应可预扣：%v", err)
	}
}

func TestSchedulerQueriesSkipExhaustedAndBanned(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	u := newQuotaUser(t, db, 1)
	acc, err := db.CreateAccount(ctx, &Account{UserID: u.ID, SchoolName: "测试大学", Username: "2023001", Host: "t.campusphere.net"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePlan(ctx, &Plan{UserID: u.ID, AccountID: acc.ID, Name: "测试计划", Kind: "attendance", Mode: "school", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	enabled := func() int {
		plans, err := db.ListEnabledPlans(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(plans)
	}
	if enabled() != 1 {
		t.Fatal("有次数的用户计划应可被调度")
	}
	res, err := db.ReserveUsage(ctx, u.ID, acc.ID, "manual")
	if err != nil {
		t.Fatal(err)
	}
	if enabled() != 0 {
		t.Fatal("次数用尽后自动计划应被跳过")
	}
	// 探测仍允许为 0 次用户保留登录态，但封禁用户必须彻底跳过。
	if accounts, _ := db.ListAllAccounts(ctx); len(accounts) != 1 {
		t.Fatal("0 次用户仍应在探测名单中")
	}
	if err := db.RefundUsage(ctx, res, "测试退回"); err != nil {
		t.Fatal(err)
	}
	if enabled() != 1 {
		t.Fatal("次数退回后自动计划应恢复")
	}
	if err := db.UpdateUserStatus(ctx, u.ID, UserStatusBanned); err != nil {
		t.Fatal(err)
	}
	if enabled() != 0 {
		t.Fatal("封禁用户自动计划应被跳过")
	}
	if accounts, _ := db.ListAllAccounts(ctx); len(accounts) != 0 {
		t.Fatal("封禁用户不应继续后台探测")
	}
}
