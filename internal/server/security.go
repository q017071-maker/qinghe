// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package server

import (
	"net/http"
	"net/url"
	"strings"
)

// withBaselineSecurity 添加基础安全响应头，并拒绝浏览器跨站发起的 API 写请求。
// 非浏览器客户端没有 Origin 时仍允许，API 本身仍要求 Bearer 会话。
func withBaselineSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		if isHTTPSRequest(r) {
			header.Set("Strict-Transport-Security", "max-age=15552000")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			header.Set("Cache-Control", "no-store")
			if isUnsafeMethod(r.Method) && !sameOriginRequest(r) {
				writeError(w, &APIError{Status: http.StatusForbidden, Code: "invalid_origin", Message: "请求来源校验失败"})
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isUnsafeMethod(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// sameOriginRequest 只拦浏览器带出的跨站 Origin / Sec-Fetch-Site；
// Host 由反向代理传递原始域名。不匹配时直接拒绝，避免 cookie 型会话被跨站利用。
func sameOriginRequest(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		return false
	}
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	parsed, err := url.Parse(origin)
	return err == nil && parsed.Host != "" && strings.EqualFold(parsed.Host, r.Host)
}

func isHTTPSRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0])
	return strings.EqualFold(proto, "https")
}
