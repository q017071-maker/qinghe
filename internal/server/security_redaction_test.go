// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package server

import (
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWriteErrorHidesUnexpectedDetails(t *testing.T) {
	rec := httptest.NewRecorder()
	writeError(rec, errors.New("sqlite: no such table: /var/lib/qinghe/secret.db"))
	if rec.Code != 500 {
		t.Fatalf("unexpected status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, "sqlite") || strings.Contains(body, "secret.db") || !strings.Contains(body, "internal_error") {
		t.Fatalf("内部错误详情泄露或错误码不正确：%s", body)
	}

	rec = httptest.NewRecorder()
	writeError(rec, errors.New("用户名或密码错误"))
	if rec.Code != 400 || !strings.Contains(rec.Body.String(), "用户名或密码错误") {
		t.Fatalf("普通业务校验文案应保留：%d %s", rec.Code, rec.Body.String())
	}
}
