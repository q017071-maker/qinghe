// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package server_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func rawRequest(t *testing.T, env *testEnv, method, path, body string, headers map[string]string) (int, map[string]any, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, env.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out, resp.Header
}

func TestBaselineSecurityHeadersAndCrossSiteRejected(t *testing.T) {
	env := newEnv(t)
	status, _, header := rawRequest(t, env, http.MethodGet, "/api/health", "", nil)
	if status != http.StatusOK {
		t.Fatalf("health status = %d", status)
	}
	if header.Get("X-Content-Type-Options") != "nosniff" || header.Get("X-Frame-Options") != "DENY" {
		t.Fatalf("缺少基础安全响应头：%v", header)
	}
	if !strings.Contains(header.Get("Cache-Control"), "no-store") {
		t.Fatalf("API 响应应禁止缓存，得到 %q", header.Get("Cache-Control"))
	}

	const loginBody = `{"username":"apiuser","password":"wrong-password"}`
	status, body, _ := rawRequest(t, env, http.MethodPost, "/api/auth/login", loginBody, map[string]string{
		"Content-Type": "application/json", "Origin": "https://evil.example", "Sec-Fetch-Site": "cross-site",
	})
	if status != http.StatusForbidden || errorCode(body) != "invalid_origin" {
		t.Fatalf("跨站写请求应被拒绝：%d %v", status, body)
	}
	status, body, _ = rawRequest(t, env, http.MethodPost, "/api/auth/login", loginBody, map[string]string{
		"Content-Type": "application/json", "Origin": env.srv.URL,
	})
	if status == http.StatusForbidden || errorCode(body) == "invalid_origin" {
		t.Fatalf("同源浏览器请求不应被来源校验误伤：%d %v", status, body)
	}
}

func TestLoginInputValidationAndGenericParseErrors(t *testing.T) {
	env := newEnv(t)
	longName := strings.Repeat("a", 65)
	status, body := env.do(t, http.MethodPost, "/api/auth/login", map[string]string{"username": longName, "password": "wrong"}, "")
	if status != http.StatusBadRequest || errorCode(body) != "bad_request" {
		t.Fatalf("超长用户名应被拒绝：%d %v", status, body)
	}
	status, body = env.do(t, http.MethodPost, "/api/auth/login", map[string]string{"username": "apiuser", "password": strings.Repeat("x", 129)}, "")
	if status != http.StatusBadRequest || errorCode(body) != "bad_request" {
		t.Fatalf("超长密码应被拒绝：%d %v", status, body)
	}

	status, body, _ = rawRequest(t, env, http.MethodPost, "/api/auth/login", `{"username":`, map[string]string{"Content-Type": "application/json"})
	if status != http.StatusBadRequest || strings.Contains(strings.ToLower(body["error"].(map[string]any)["message"].(string)), "eof") {
		t.Fatalf("畸形 JSON 应只返回通用错误：%d %v", status, body)
	}
	status, body, _ = rawRequest(t, env, http.MethodPost, "/api/auth/login", `{"username":"apiuser","password":"x"}{"extra":1}`, map[string]string{"Content-Type": "application/json"})
	if status != http.StatusBadRequest || errorCode(body) != "bad_request" {
		t.Fatalf("多个 JSON 值应被拒绝：%d %v", status, body)
	}
	status, body, _ = rawRequest(t, env, http.MethodPost, "/api/auth/login", `{"username":"apiuser","password":"x","role":"admin"}`, map[string]string{"Content-Type": "application/json"})
	if status != http.StatusBadRequest || errorCode(body) != "bad_request" {
		t.Fatalf("未知字段应被拒绝：%d %v", status, body)
	}
}

func errorCode(body map[string]any) string {
	e, _ := body["error"].(map[string]any)
	code, _ := e["code"].(string)
	return code
}
