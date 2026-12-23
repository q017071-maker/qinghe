// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package cpdaily

import (
	"encoding/json"
	"testing"
)

func TestFirstJSONStringFindsNestedProfileFields(t *testing.T) {
	var desktop any
	if err := json.Unmarshal([]byte(`{
		"code": 0,
		"datas": {"userName": "张三", "schoolId": "1020277664241825", "desktopUserList": []}
	}`), &desktop); err != nil {
		t.Fatal(err)
	}
	if got := firstJSONString(desktop, "userName"); got != "张三" {
		t.Fatalf("userName = %q", got)
	}
	if got := firstJSONString(desktop, "schoolId"); got != "1020277664241825" {
		t.Fatalf("schoolId = %q", got)
	}

	var person any
	if err := json.Unmarshal([]byte(`{
		"code": "200",
		"data": {"userInfo": {"userAccount": "demo-account-001", "userName": "张三", "cellphoneNumber": "13800000000"}}
	}`), &person); err != nil {
		t.Fatal(err)
	}
	if got := firstJSONString(person, "userAccount"); got != "demo-account-001" {
		t.Fatalf("userAccount = %q", got)
	}
	if got := firstJSONString(person, "cellphoneNumber", "mobile"); got != "13800000000" {
		t.Fatalf("mobile = %q", got)
	}
}

func TestFirstJSONStringSkipsEmptyValues(t *testing.T) {
	var v any
	if err := json.Unmarshal([]byte(`{"userAccount":"","userInfo":{"userAccount":"20240001"}}`), &v); err != nil {
		t.Fatal(err)
	}
	if got := firstJSONString(v, "userAccount"); got != "20240001" {
		t.Fatalf("userAccount = %q", got)
	}
}
