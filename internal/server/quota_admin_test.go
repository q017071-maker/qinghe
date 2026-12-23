// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package server_test

import (
	"context"
	"net/http"
	"strconv"
	"testing"

	"qjrxy/internal/store"
)

func numField(v any) int64 {
	f, _ := v.(float64)
	return int64(f)
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

func errCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func adminCreateTestUser(t *testing.T, env *testEnv, username, password string, initial int) map[string]any {
	t.Helper()
	status, body := env.do(t, http.MethodPost, "/api/admin/users", map[string]any{
		"username": username, "nickname": username, "password": password, "initialUses": initial,
	}, env.token)
	if status != http.StatusCreated {
		t.Fatalf("管理员创建用户失败：%d %v", status, body)
	}
	data, _ := body["data"].(map[string]any)
	u, _ := data["user"].(map[string]any)
	if u == nil {
		t.Fatalf("创建用户响应无 user：%v", body)
	}
	return u
}

func TestAdminQuotaCreateAdjustAndBanFlow(t *testing.T) {
	env := newEnv(t)
	ctx := context.Background()
	u := adminCreateTestUser(t, env, "alice", "AlicePass1", 3)
	uid := numField(u["id"])
	if u["role"] != "user" || numField(u["remainingUses"]) != 3 || u["unlimited"] == true {
		t.Fatalf("新用户字段不对：%v", u)
	}
	// 普通密码不能太弱；管理员创建时服务端也要校验。
	if status, _ := env.do(t, http.MethodPost, "/api/admin/users", map[string]any{
		"username": "weakuser", "password": "123", "initialUses": 1,
	}, env.token); status != http.StatusBadRequest {
		t.Fatalf("弱初始密码应返回 400，得到 %d", status)
	}

	adjust := func(action string, amount int64) (int, map[string]any) {
		return env.do(t, http.MethodPost, "/api/admin/users/"+itoa(uid)+"/quota",
			map[string]any{"action": action, "amount": amount, "note": "测试调整"}, env.token)
	}
	status, body := adjust("add", 2)
	if status != http.StatusOK {
		t.Fatalf("加次数失败：%d %v", status, body)
	}
	if got := numField(body["data"].(map[string]any)["user"].(map[string]any)["remainingUses"]); got != 5 {
		t.Fatalf("加 2 后剩余 = %d", got)
	}
	if status, _ = adjust("subtract", 1); status != http.StatusOK {
		t.Fatalf("减次数失败：%d", status)
	}
	status, body = adjust("set", 7)
	if status != http.StatusOK || numField(body["data"].(map[string]any)["user"].(map[string]any)["remainingUses"]) != 7 {
		t.Fatalf("重置次数失败：%d %v", status, body)
	}
	if status, _ = adjust("subtract", 8); status != http.StatusBadRequest {
		t.Fatalf("把次数减成负数应返回 400，得到 %d", status)
	}
	// 管理员账号不能被手动扣次数，也不能封禁自己。
	if status, _ = env.do(t, http.MethodPost, "/api/admin/users/1/quota",
		map[string]any{"action": "add", "amount": 1}, env.token); status != http.StatusBadRequest {
		t.Fatalf("管理员不应受次数限制，调整应被拒：%d", status)
	}
	if status, _ = env.do(t, http.MethodPost, "/api/admin/users/1/ban", nil, env.token); status != http.StatusBadRequest {
		t.Fatalf("不能封禁管理员：%d", status)
	}

	// 普通用户登录后能看自己的剩余次数与次数流水，但进不了管理员接口。
	status, body = env.do(t, http.MethodPost, "/api/auth/login",
		map[string]string{"username": "alice", "password": "AlicePass1"}, "")
	if status != http.StatusOK {
		t.Fatalf("alice 登录失败：%d %v", status, body)
	}
	aliceToken := body["data"].(map[string]any)["token"].(string)
	if status, body = env.do(t, http.MethodGet, "/api/auth/me", nil, aliceToken); status != http.StatusOK ||
		numField(body["data"].(map[string]any)["user"].(map[string]any)["remainingUses"]) != 7 {
		t.Fatalf("alice 查看自己次数失败：%d %v", status, body)
	}
	if status, _ = env.do(t, http.MethodGet, "/api/admin/users", nil, aliceToken); status != http.StatusForbidden {
		t.Fatalf("普通用户访问管理员用户列表应 403，得到 %d", status)
	}
	if status, _ = env.do(t, http.MethodGet, "/api/admin/config", nil, aliceToken); status != http.StatusForbidden {
		t.Fatalf("普通用户访问管理员配置应 403，得到 %d", status)
	}
	if status, body = env.do(t, http.MethodGet, "/api/usage", nil, aliceToken); status != http.StatusOK {
		t.Fatalf("alice 查看自己的次数流水失败：%d %v", status, body)
	}

	// 管理员全部用户列表包含剩余次数和净成功使用次数。
	status, body = env.do(t, http.MethodGet, "/api/admin/users", nil, env.token)
	if status != http.StatusOK {
		t.Fatalf("管理员用户列表失败：%d", status)
	}
	found := false
	for _, item := range body["data"].(map[string]any)["users"].([]any) {
		if numField(item.(map[string]any)["id"]) == uid {
			found = true
			if _, ok := item.(map[string]any)["usedCount"]; !ok {
				t.Fatal("管理员用户列表缺少 usedCount")
			}
		}
	}
	if !found {
		t.Fatal("管理员用户列表找不到 alice")
	}

	// 封禁：旧会话立即失效，正确密码也被拦截；解封后可以登录。
	if status, body = env.do(t, http.MethodPost, "/api/admin/users/"+itoa(uid)+"/ban", nil, env.token); status != http.StatusOK {
		t.Fatalf("封禁失败：%d %v", status, body)
	}
	if status, _ = env.do(t, http.MethodGet, "/api/auth/me", nil, aliceToken); status != http.StatusUnauthorized {
		t.Fatalf("封禁后旧 token 应失效(401)，得到 %d", status)
	}
	status, body = env.do(t, http.MethodPost, "/api/auth/login",
		map[string]string{"username": "alice", "password": "AlicePass1"}, "")
	if status != http.StatusForbidden || errCode(body) != "user_banned" {
		t.Fatalf("封禁后登录应 403 user_banned，得到 %d %v", status, body)
	}
	if status, body = env.do(t, http.MethodPost, "/api/admin/users/"+itoa(uid)+"/unban", nil, env.token); status != http.StatusOK {
		t.Fatalf("解封失败：%d %v", status, body)
	}
	status, body = env.do(t, http.MethodPost, "/api/auth/login",
		map[string]string{"username": "alice", "password": "AlicePass1"}, "")
	if status != http.StatusOK {
		t.Fatalf("解封后应能登录：%d %v", status, body)
	}
	aliceToken = body["data"].(map[string]any)["token"].(string)

	// 0 次：仍可登录、能看剩余次数和记录；核心 RunTask 被服务端拦截。
	if status, body = adjust("set", 0); status != http.StatusOK {
		t.Fatalf("清零失败：%d %v", status, body)
	}
	if status, body = env.do(t, http.MethodGet, "/api/auth/me", nil, aliceToken); status != http.StatusOK ||
		numField(body["data"].(map[string]any)["user"].(map[string]any)["remainingUses"]) != 0 {
		t.Fatalf("0 次仍应能查看 /me：%d %v", status, body)
	}
	if status, _ = env.do(t, http.MethodGet, "/api/usage", nil, aliceToken); status != http.StatusOK {
		t.Fatalf("0 次仍应能看次数记录：%d", status)
	}
	acc, err := env.db.CreateAccount(ctx, &store.Account{
		UserID: uid, SchoolName: "测试大学", Username: "2024001", Host: "t.campusphere.net", LoginStatus: "authorized",
	})
	if err != nil {
		t.Fatal(err)
	}
	status, body = env.do(t, http.MethodPost, "/api/tasks/run",
		map[string]any{"accountId": acc.ID, "taskId": 0, "kind": "attendance"}, aliceToken)
	if status != http.StatusForbidden || errCode(body) != "quota_exhausted" {
		t.Fatalf("0 次 RunTask 应 403 quota_exhausted，得到 %d %v", status, body)
	}
}

func TestAdminViewsAllExecutionAndUsageRecordsButUserCannot(t *testing.T) {
	env := newEnv(t)
	ctx := context.Background()
	admin, err := env.db.UserByUsername(ctx, "apiuser")
	if err != nil {
		t.Fatal(err)
	}
	alice := adminCreateTestUser(t, env, "bob", "BobPass123!", 2)
	uid := numField(alice["id"])
	adminAcc, err := env.db.CreateAccount(ctx, &store.Account{UserID: admin.ID, SchoolName: "测试大学", Username: "admin-a", Host: "t.campusphere.net"})
	if err != nil {
		t.Fatal(err)
	}
	aliceAcc, err := env.db.CreateAccount(ctx, &store.Account{UserID: uid, SchoolName: "测试大学", Username: "bob-a", Host: "t.campusphere.net"})
	if err != nil {
		t.Fatal(err)
	}
	adminLog, _ := env.db.CreateLog(ctx, &store.Log{UserID: admin.ID, AccountID: adminAcc.ID, TaskName: "管理员任务", Status: store.StatusSuccess})
	aliceLog, _ := env.db.CreateLog(ctx, &store.Log{UserID: uid, AccountID: aliceAcc.ID, TaskName: "Bob任务", Status: store.StatusFailed})

	status, body := env.do(t, http.MethodGet, "/api/admin/logs", nil, env.token)
	if status != http.StatusOK || numField(body["data"].(map[string]any)["total"]) < 2 {
		t.Fatalf("管理员应能看到全部执行记录：%d %v", status, body)
	}
	status, body = env.do(t, http.MethodGet, "/api/admin/usage", nil, env.token)
	if status != http.StatusOK || numField(body["data"].(map[string]any)["total"]) < 1 {
		t.Fatalf("管理员应能看到全部次数记录：%d %v", status, body)
	}
	status, body = env.do(t, http.MethodPost, "/api/auth/login", map[string]string{"username": "bob", "password": "BobPass123!"}, "")
	if status != http.StatusOK {
		t.Fatalf("bob 登录失败：%d %v", status, body)
	}
	bobToken := body["data"].(map[string]any)["token"].(string)
	if status, _ = env.do(t, http.MethodGet, "/api/admin/logs", nil, bobToken); status != http.StatusForbidden {
		t.Fatalf("普通用户不能看管理员执行记录，得到 %d", status)
	}
	status, body = env.do(t, http.MethodGet, "/api/usage", nil, bobToken)
	if status != http.StatusOK {
		t.Fatalf("普通用户读取自己的次数流水失败：%d", status)
	}
	for _, r := range body["data"].(map[string]any)["records"].([]any) {
		if numField(r.(map[string]any)["userId"]) != uid {
			t.Fatal("普通用户的次数流水混入了其他用户记录")
		}
	}
	for _, path := range []string{"/api/accounts/" + itoa(adminAcc.ID), "/api/logs/" + itoa(adminLog), "/api/admin/users"} {
		if status, _ = env.do(t, http.MethodGet, path, nil, bobToken); status != http.StatusForbidden && status != http.StatusNotFound {
			t.Errorf("普通用户 %s 越权返回 %d", path, status)
		}
	}
	status, body = env.do(t, http.MethodGet, "/api/logs", nil, bobToken)
	if status != http.StatusOK {
		t.Fatalf("普通用户读取自己的日志失败：%d", status)
	}
	for _, l := range body["data"].(map[string]any)["logs"].([]any) {
		if numField(l.(map[string]any)["id"]) == adminLog {
			t.Fatal("普通用户的日志列表混入了管理员的记录")
		}
		if numField(l.(map[string]any)["id"]) != aliceLog {
			t.Fatal("普通用户日志列表出现非自己的记录")
		}
	}
}

func TestLegacyAdminMustSetStrongPassword(t *testing.T) {
	env := newEnv(t)
	ctx := context.Background()
	admin, err := env.db.UserByUsername(ctx, "apiuser")
	if err != nil {
		t.Fatal(err)
	}
	// 模拟升级前的管理员：密码策略版本为 0。不知道旧明文强度，必须强制升级一次。
	if _, err := env.db.ExecContext(ctx, `UPDATE users SET password_policy_version = 0 WHERE id = ?`, admin.ID); err != nil {
		t.Fatal(err)
	}
	status, body := env.do(t, http.MethodGet, "/api/admin/users", nil, env.token)
	if status != http.StatusForbidden || errCode(body) != "password_change_required" {
		t.Fatalf("未升级管理员应被要求先改密：%d %v", status, body)
	}
	status, body = env.do(t, http.MethodGet, "/api/auth/me", nil, env.token)
	me := body["data"].(map[string]any)["user"].(map[string]any)
	if status != http.StatusOK || me["mustChangePassword"] != true {
		t.Fatalf("/me 应保留会话并标记 mustChangePassword：%d %v", status, body)
	}
	status, _ = env.do(t, http.MethodPost, "/api/auth/password",
		map[string]string{"oldPassword": "secret123", "newPassword": "weakpass123"}, env.token)
	if status != http.StatusBadRequest {
		t.Fatalf("弱的新管理员密码应被拒，得到 %d", status)
	}
	status, body = env.do(t, http.MethodPost, "/api/auth/password",
		map[string]string{"oldPassword": "secret123", "newPassword": "QingHe#2026!Strong"}, env.token)
	if status != http.StatusOK {
		t.Fatalf("强密码改密失败：%d %v", status, body)
	}
	if me, _ := body["data"].(map[string]any)["user"].(map[string]any); me == nil || me["mustChangePassword"] != false {
		t.Fatalf("改密响应应带新的管理员状态：%v", body)
	}
	status, body = env.do(t, http.MethodGet, "/api/admin/users", nil, env.token)
	if status != http.StatusOK {
		t.Fatalf("完成强密码升级后应放行管理员：%d %v", status, body)
	}
}
