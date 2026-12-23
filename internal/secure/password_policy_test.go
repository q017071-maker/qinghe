// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package secure

import "testing"

func TestAdminPasswordPolicy(t *testing.T) {
	ok := []string{"QingHe#2026!Strong", "aB3!aB3!aB3!", "长密码Aa1!长密码Aa1!"}
	for _, p := range ok {
		if err := ValidateAdminPassword("admin", p); err != nil {
			t.Errorf("合法管理员密码 %q 被拒绝：%v", p, err)
		}
	}
	bad := []string{"short", "secret123", "abcdefghijkl", "Abcdefghijkl", "abcdefghij12"}
	for _, p := range bad {
		if err := ValidateAdminPassword("admin", p); err == nil {
			t.Errorf("弱管理员密码 %q 应被拒绝", p)
		}
	}
	if err := ValidateAdminPassword("adminadmin1!A", "adminadmin1!A"); err == nil {
		t.Error("密码不能与用户名相同")
	}
}

func TestUserPasswordPolicy(t *testing.T) {
	if err := ValidateUserPassword("alice", "secret123"); err != nil {
		t.Errorf("普通用户密码至少 8 位，合法密码被拒：%v", err)
	}
	if err := ValidateUserPassword("alice", "secret1"); err == nil {
		t.Error("普通用户短密码应被拒绝")
	}
	if err := ValidateUserPassword("alice", "alice"); err == nil {
		t.Error("与用户名相同的密码应被拒绝")
	}
}
