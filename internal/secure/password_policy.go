// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package secure

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ValidateUserPassword 校验管理员为普通用户设置/用户自行修改的密码。
func ValidateUserPassword(username, password string) error {
	n := utf8.RuneCountInString(password)
	if n < 8 {
		return errors.New("密码至少 8 位")
	}
	if n > 128 {
		return errors.New("密码不能超过 128 位")
	}
	if strings.EqualFold(strings.TrimSpace(password), strings.TrimSpace(username)) {
		return errors.New("密码不能与用户名相同")
	}
	return nil
}

// ValidateAdminPassword 校验最高管理员密码：至少 12 位，且包含大写字母、
// 小写字母、数字、符号中的至少三类。已有管理员的管理员策略版本升级后，
// 首次登录必须通过本规则重设密码。
func ValidateAdminPassword(username, password string) error {
	n := utf8.RuneCountInString(password)
	if n < 12 {
		return errors.New("管理员密码至少 12 位")
	}
	if n > 128 {
		return errors.New("管理员密码不能超过 128 位")
	}
	if strings.EqualFold(strings.TrimSpace(password), strings.TrimSpace(username)) {
		return errors.New("管理员密码不能与用户名相同")
	}
	var upper, lower, digit, symbol bool
	for _, r := range password {
		switch {
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsLower(r):
			lower = true
		case unicode.IsDigit(r):
			digit = true
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			symbol = true
		}
	}
	classes := 0
	for _, ok := range []bool{upper, lower, digit, symbol} {
		if ok {
			classes++
		}
	}
	if classes < 3 {
		return errors.New("管理员密码需包含大写字母、小写字母、数字、符号中的至少三类")
	}
	return nil
}

// ValidatePasswordForRole 按角色使用不同的密码策略。
func ValidatePasswordForRole(username, password, role string) error {
	if role == "admin" {
		return ValidateAdminPassword(username, password)
	}
	return ValidateUserPassword(username, password)
}
