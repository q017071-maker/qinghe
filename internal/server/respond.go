// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"qjrxy/internal/store"
)

type ctxKey string

const ctxUser ctxKey = "user"

// APIError 是可以直接返回给客户端的错误。
type APIError struct {
	Status  int
	Code    string
	Message string
}

func (e *APIError) Error() string { return e.Message }

func badRequest(msg string) error { return &APIError{Status: 400, Code: "bad_request", Message: msg} }
func unauthorized(msg string) error {
	return &APIError{Status: 401, Code: "unauthorized", Message: msg}
}
func notFound(msg string) error { return &APIError{Status: 404, Code: "not_found", Message: msg} }

// respondJSON 写出统一结构：{ ok, data } / { ok:false, error }。
func respondJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

type envelope struct {
	OK    bool    `json:"ok"`
	Data  any     `json:"data,omitempty"`
	Error *errObj `json:"error,omitempty"`
}

type errObj struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeData(w http.ResponseWriter, status int, data any) {
	respondJSON(w, status, envelope{OK: true, Data: data})
}

func writeError(w http.ResponseWriter, err error) {
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		respondJSON(w, apiErr.Status, envelope{OK: false, Error: &errObj{Code: apiErr.Code, Message: apiErr.Message}})
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		respondJSON(w, 404, envelope{OK: false, Error: &errObj{Code: "not_found", Message: "记录不存在"}})
		return
	}
	if errors.Is(err, store.ErrQuotaExhausted) {
		respondJSON(w, 403, envelope{OK: false, Error: &errObj{Code: "quota_exhausted", Message: err.Error()}})
		return
	}
	if errors.Is(err, store.ErrUserBanned) {
		respondJSON(w, 403, envelope{OK: false, Error: &errObj{Code: "user_banned", Message: err.Error()}})
		return
	}
	// 内部错误只写服务端日志，不把数据库、文件路径或上游栈信息回给客户端。
	if isSafeClientError(err) {
		respondJSON(w, 400, envelope{OK: false, Error: &errObj{Code: "failed", Message: err.Error()}})
		return
	}
	log.Printf("内部错误：%v", err)
	respondJSON(w, http.StatusInternalServerError, envelope{
		OK: false, Error: &errObj{Code: "internal_error", Message: "服务器内部错误，请稍后重试"},
	})
}

// isSafeClientError 只放行无包装、短小、中文的业务校验文案；
// 任何带底层 cause、URL、数据库/文件痕迹或超长消息一律按内部错误处理。
func isSafeClientError(err error) bool {
	if err == nil || errors.Unwrap(err) != nil {
		return false
	}
	msg := err.Error()
	if msg == "" || utf8.RuneCountInString(msg) > 240 || strings.ContainsAny(msg, "\r\n") ||
		strings.Contains(msg, "://") {
		return false
	}
	lower := strings.ToLower(msg)
	for _, marker := range []string{
		"sqlite", "sql:", "database", "constraint", "syntax error", "no such", "panic",
		"goroutine", ".go:", "permission denied", "connection refused", "i/o timeout",
		"deadline exceeded", "no such host", "tls:", "x509:", "invalid character",
	} {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	for _, r := range msg {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// decodeJSON 读取并限制请求体大小，拒绝未知字段、多个 JSON 值和超限请求体。
func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	limited := &io.LimitedReader{R: r.Body, N: (2 << 20) + 1}
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if limited.N == 0 {
			return &APIError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "请求体过大"}
		}
		if errors.Is(err, io.EOF) {
			return badRequest("请求体不能为空")
		}
		return badRequest("请求体格式不正确，包含不支持的字段或缺失字段")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return badRequest("请求体只能包含一个 JSON 对象")
	}
	if limited.N == 0 {
		return &APIError{Status: http.StatusRequestEntityTooLarge, Code: "payload_too_large", Message: "请求体过大"}
	}
	return nil
}

// userFrom 从上下文取当前用户。
func userFrom(ctx context.Context) (*store.User, bool) {
	u, ok := ctx.Value(ctxUser).(*store.User)
	return u, ok
}

// requireUser 取不到用户时返回未授权错误。
func requireUser(ctx context.Context) (*store.User, error) {
	u, ok := userFrom(ctx)
	if !ok || u == nil {
		return nil, unauthorized("请先登录")
	}
	return u, nil
}

// bearerToken 提取 Authorization 或 cookie 中的会话。
func bearerToken(r *http.Request) string {
	if raw := r.Header.Get("Authorization"); raw != "" {
		if len(raw) > 7 && strings.EqualFold(raw[:7], "bearer ") {
			return strings.TrimSpace(raw[7:])
		}
		return strings.TrimSpace(raw)
	}
	if ck, err := r.Cookie("qj_token"); err == nil {
		return ck.Value
	}
	return ""
}

// logging 记录请求耗时。
func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(sw, r)
		if !strings.HasPrefix(r.URL.Path, "/assets/") {
			log.Printf("%s %s %d %s", r.Method, r.URL.Path, sw.status, time.Since(start).Round(time.Millisecond))
		}
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Flush 透传给底层 ResponseWriter。
// 没有它，日志包装层会把 http.Flusher 能力吞掉，SSE 只能等响应结束才下发。
func (s *statusWriter) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap 供 http.ResponseController 逐层取回原始 ResponseWriter。
func (s *statusWriter) Unwrap() http.ResponseWriter {
	return s.ResponseWriter
}
