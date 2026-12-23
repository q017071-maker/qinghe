// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"qjrxy/internal/secure"
	"qjrxy/internal/service"
	"qjrxy/internal/store"
)

// Server 持有 HTTP 服务依赖。
type Server struct {
	svc      *service.Service
	tokenTTL int
	// 登录限流：5 次/分钟（按 IP + 账号名）。公开注册已关闭，不再有注册限流器。
	loginLimiter *rateLimiter
	// 其他关键入口的防刷限流；只做进程内基础防护，不改变业务接口语义。
	loginIPLimiter    *rateLimiter
	publicLimiter     *rateLimiter
	userLimiter       *rateLimiter
	taskRunLimiter    *rateLimiter
	passwordLimiter   *rateLimiter
	adminWriteLimiter *rateLimiter

	// 单用户模式缓存的本地用户（懒加载，见 ensureSingleUser）。
	singleOnce sync.Once
	singleUser *store.User
	singleErr  error

	// done 在进程退出时关闭，用来结束长连接的 SSE 推送。
	done     chan struct{}
	doneOnce sync.Once
}

// New 创建 HTTP 服务。
func New(svc *service.Service) *Server {
	return &Server{
		svc:               svc,
		tokenTTL:          30,
		loginLimiter:      newRateLimiter(5, time.Minute),
		loginIPLimiter:    newRateLimiter(120, time.Minute),
		publicLimiter:     newRateLimiter(120, time.Minute),
		userLimiter:       newRateLimiter(600, time.Minute),
		taskRunLimiter:    newRateLimiter(30, time.Minute),
		passwordLimiter:   newRateLimiter(10, time.Minute),
		adminWriteLimiter: newRateLimiter(120, time.Minute),
		done:              make(chan struct{}),
	}
}

// Close 结束所有 SSE 长连接，让优雅退出不必等满超时。
func (s *Server) Close() {
	s.doneOnce.Do(func() { close(s.done) })
}

// Handler 返回配置好的路由。
func (s *Server) Handler(static http.Handler) http.Handler {
	mux := http.NewServeMux()

	// ---- 公开接口 ----
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/selftest", withIPRateLimit(s.publicLimiter, "selftest", s.handleSelfTest))
	mux.HandleFunc("POST /api/auth/register", withIPRateLimit(s.publicLimiter, "register", s.handleRegister))
	mux.HandleFunc("POST /api/auth/login", withIPRateLimit(s.loginIPLimiter, "login", s.handleLogin))
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/auth/me", s.handleMe)
	mux.HandleFunc("GET /api/schools", s.withUser(s.handleSchools))
	mux.HandleFunc("GET /api/system/info", s.withUser(s.handleSystemInfo))
	// 实时变更推送（SSE）：页面靠它做到「数据变了不用刷新」。
	mux.HandleFunc("GET /api/events", s.withUser(s.handleEvents))
	mux.HandleFunc("POST /api/auth/password", s.withUser(withUserRateLimit(s.passwordLimiter, "password", s.handleChangePassword)))
	mux.HandleFunc("POST /api/device/submit", withIPRateLimit(s.publicLimiter, "device-submit", s.handleDeviceSubmit))
	// 扫码获取登录态：手机页凭票据读取目标账号、提交换到的学校票据。
	// 三个端点都免登录——票据本身即授权，与 /api/device/submit 同一个模型。
	mux.HandleFunc("GET /api/login-scan/info", withIPRateLimit(s.publicLimiter, "login-scan-info", s.handleScanLoginInfo))
	mux.HandleFunc("POST /api/login-scan/submit", withIPRateLimit(s.publicLimiter, "login-scan-submit", s.handleScanLoginSubmit))
	// 扫码页回传换票过程的诊断（原生桥请求不经过服务端，只能由页面自报）。
	mux.HandleFunc("POST /api/login-scan/diag", withIPRateLimit(s.publicLimiter, "login-scan-diag", s.handleScanLoginDiag))
	// 一次扫码添加账号：手机页凭票据读取学校与授权参数、提交学校票据与设备。
	// 电脑端生成票据 / 轮询结果需要登录；手机端两个端点只认随机票据。
	mux.HandleFunc("GET /api/scan-add/info", withIPRateLimit(s.publicLimiter, "scan-add-info", s.handleScanAddInfo))
	mux.HandleFunc("POST /api/scan-add/submit", withIPRateLimit(s.publicLimiter, "scan-add-submit", s.handleScanAddSubmit))
	mux.HandleFunc("POST /api/scan-add/ticket", s.withUser(s.handleScanAddTicket))
	mux.HandleFunc("GET /api/scan-add/poll", s.withUser(s.handleScanAddPoll))

	// ---- 账号 ----
	mux.HandleFunc("GET /api/accounts", s.withUser(s.handleListAccounts))
	mux.HandleFunc("POST /api/accounts", s.withUser(s.handleCreateAccount))
	mux.HandleFunc("GET /api/accounts/{id}", s.withUser(s.handleGetAccount))
	mux.HandleFunc("PATCH /api/accounts/{id}", s.withUser(s.handleUpdateAccount))
	mux.HandleFunc("DELETE /api/accounts/{id}", s.withUser(s.handleDeleteAccount))
	mux.HandleFunc("POST /api/accounts/{id}/login", s.withUser(s.handleAccountLogin))
	mux.HandleFunc("POST /api/accounts/{id}/captcha", s.withUser(s.handleAccountCaptcha))
	mux.HandleFunc("POST /api/accounts/{id}/sms/send", s.withUser(s.handleSMSSend))
	mux.HandleFunc("POST /api/accounts/{id}/sms/login", s.withUser(s.handleSMSLogin))
	mux.HandleFunc("POST /api/accounts/{id}/verify", s.withUser(s.handleVerifySession))
	mux.HandleFunc("POST /api/accounts/probe", s.withUser(withUserRateLimit(s.taskRunLimiter, "accounts-probe", s.handleProbeAccounts)))
	// 导入导出（含登录态凭证，前端做二次确认）
	mux.HandleFunc("GET /api/accounts/export", s.withUser(s.handleExportAccounts))
	mux.HandleFunc("POST /api/accounts/import", s.withUser(s.handleImportAccounts))
	mux.HandleFunc("POST /api/accounts/{id}/photo", s.withUser(s.handleUploadPhoto))
	mux.HandleFunc("GET /api/accounts/{id}/photo", s.withUser(s.handleGetPhoto))
	// 照片池：多张照片按上传顺序轮换
	mux.HandleFunc("GET /api/accounts/{id}/photos", s.withUser(s.handleListAccountPhotos))
	mux.HandleFunc("POST /api/accounts/{id}/photos", s.withUser(s.handleUploadAccountPhotos))
	mux.HandleFunc("GET /api/accounts/{id}/photos/{photoId}", s.withUser(s.handleGetAccountPhoto))
	mux.HandleFunc("DELETE /api/accounts/{id}/photos/{photoId}", s.withUser(s.handleDeleteAccountPhoto))
	mux.HandleFunc("POST /api/accounts/{id}/device-ticket", s.withUser(s.handleDeviceTicket))
	mux.HandleFunc("GET /api/device/poll/{ticket}", s.withUser(s.handleDevicePoll))
	// 扫码获取登录态（与设备扫码是两个独立入口，互不影响）。
	mux.HandleFunc("POST /api/accounts/{id}/login-scan", s.withUser(s.handleScanLoginTicket))
	mux.HandleFunc("GET /api/accounts/{id}/login-scan/poll", s.withUser(s.handleScanLoginPoll))
	mux.HandleFunc("GET /api/accounts/{id}/sign-range", s.withUser(s.handleFetchRange))
	mux.HandleFunc("POST /api/accounts/{id}/sign-range", s.withUser(s.handleApplyRange))

	// ---- 任务 ----
	mux.HandleFunc("GET /api/tasks", s.withUser(s.handleListTasks))
	mux.HandleFunc("POST /api/tasks/sync", s.withUser(withUserRateLimit(s.taskRunLimiter, "tasks-sync", s.handleSyncTasks)))
	mux.HandleFunc("POST /api/tasks/run", s.withUser(withUserRateLimit(s.taskRunLimiter, "tasks-run", s.handleRunTask)))

	// ---- 验证码人工兜底 ----
	// 自动识别失败时签到流程会挂起，前端轮询 pending 取题目，
	// 用户点完格子回传后再继续提交。
	mux.HandleFunc("GET /api/captcha/pending", s.withUser(s.handleCaptchaPending))
	mux.HandleFunc("POST /api/captcha/{token}", s.withUser(s.handleCaptchaSubmit))

	// ---- 计划 ----
	mux.HandleFunc("GET /api/plans", s.withUser(s.handleListPlans))
	mux.HandleFunc("POST /api/plans", s.withUser(s.handleCreatePlan))
	mux.HandleFunc("PATCH /api/plans/{id}", s.withUser(s.handleUpdatePlan))
	mux.HandleFunc("DELETE /api/plans/{id}", s.withUser(s.handleDeletePlan))
	mux.HandleFunc("POST /api/plans/{id}/toggle", s.withUser(s.handleTogglePlan))
	mux.HandleFunc("POST /api/plans/{id}/reset", s.withUser(s.handleResetPlanRun))

	// ---- 记录 ----
	mux.HandleFunc("GET /api/logs", s.withUser(s.handleListLogs))
	mux.HandleFunc("GET /api/logs/trend", s.withUser(s.handleLogTrend))
	mux.HandleFunc("GET /api/logs/audit", s.withUser(s.handleAuditLogs))
	mux.HandleFunc("GET /api/logs/{id}", s.withUser(s.handleGetLog))

	// ---- 工作台 ----
	mux.HandleFunc("GET /api/stats/7d", s.withUser(s.handleStats7d))
	mux.HandleFunc("GET /api/dashboard", s.withUser(s.handleDashboard))
	mux.HandleFunc("GET /api/usage", s.withUser(s.handleMyUsage))

	// ---- 管理员（role=admin 或单用户模式；页面与其余用户隔离） ----
	mux.HandleFunc("GET /api/admin/config", s.withUser(s.requireAdmin(s.handleAdminGetConfig)))
	mux.HandleFunc("POST /api/admin/config", s.withUser(s.requireAdmin(withUserRateLimit(s.adminWriteLimiter, "admin-write", s.handleAdminSaveConfig))))
	mux.HandleFunc("GET /api/admin/users", s.withUser(s.requireAdmin(s.handleAdminListUsers)))
	mux.HandleFunc("POST /api/admin/users", s.withUser(s.requireAdmin(withUserRateLimit(s.adminWriteLimiter, "admin-write", s.handleAdminCreateUser))))
	mux.HandleFunc("POST /api/admin/users/{id}/quota", s.withUser(s.requireAdmin(withUserRateLimit(s.adminWriteLimiter, "admin-write", s.handleAdminAdjustQuota))))
	mux.HandleFunc("POST /api/admin/users/{id}/ban", s.withUser(s.requireAdmin(withUserRateLimit(s.adminWriteLimiter, "admin-write", s.handleAdminBanUser))))
	mux.HandleFunc("POST /api/admin/users/{id}/unban", s.withUser(s.requireAdmin(withUserRateLimit(s.adminWriteLimiter, "admin-write", s.handleAdminUnbanUser))))
	mux.HandleFunc("GET /api/admin/usage", s.withUser(s.requireAdmin(s.handleAdminUsage)))
	mux.HandleFunc("GET /api/admin/logs", s.withUser(s.requireAdmin(s.handleAdminLogs)))

	if static != nil {
		mux.Handle("/", static)
	}
	return withBaselineSecurity(withLogging(mux))
}

// withUser 要求登录，并把用户放进上下文。
// 单用户模式下（cfg.SingleUser）所有请求自动落到唯一的本地用户，
// 无需登录——本地双击 exe 即用的场景。
func (s *Server) withUser(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r)
		user, err := s.svc.Authenticate(r.Context(), token)
		if err != nil && s.svc.Config().SingleUser {
			if user, err = s.ensureSingleUser(r.Context()); err != nil {
				log.Printf("单用户本地用户初始化失败：%v", err)
				writeError(w, &APIError{Status: http.StatusInternalServerError, Code: "internal_error", Message: "服务暂时不可用，请稍后重试"})
				return
			}
		}
		if err != nil {
			if token == "" {
				writeError(w, unauthorized("请先登录"))
				return
			}
			if errors.Is(err, store.ErrUserBanned) {
				writeError(w, err)
				return
			}
			writeError(w, unauthorized("登录状态已失效，请重新登录"))
			return
		}
		if !s.svc.Config().SingleUser && user.MustChangePassword && r.URL.Path != "/api/auth/password" {
			writeError(w, &APIError{
				Status: http.StatusForbidden, Code: "password_change_required",
				Message: "请先设置符合要求的强密码：管理员密码至少 12 位，并包含大写字母、小写字母、数字、符号中的至少三类",
			})
			return
		}
		ctx := context.WithValue(r.Context(), ctxUser, user)
		if ok, wait := s.userLimiter.allow(fmt.Sprintf("api|%d", user.ID), time.Now()); !ok {
			writeTooMany(w, wait)
			return
		}
		next(w, r.WithContext(ctx))
	}
}

// ensureSingleUser 返回单用户模式下唯一的本地用户：
// 优先复用库里已有用户（老数据无缝迁移），否则自动创建 admin。
// 结果缓存在 Server 实例上，避免每个请求都查库。
func (s *Server) ensureSingleUser(ctx context.Context) (*store.User, error) {
	s.singleOnce.Do(func() {
		user, err := s.svc.DB().FirstUser(ctx)
		if errors.Is(err, store.ErrNotFound) {
			// 随机密码：单用户模式不走登录，密码仅用于占位，无法被撞库
			user, err = s.svc.Register(ctx, "admin", secure.RandomID(32), "本地用户")
			if err != nil {
				s.singleErr = fmt.Errorf("创建本地用户失败：%w", err)
				return
			}
			log.Printf("单用户模式：已自动创建本地用户 %s（无需登录，打开即用）", user.Username)
		} else if err != nil {
			s.singleErr = err
			return
		}
		s.singleUser = user
	})
	if s.singleErr != nil {
		return nil, s.singleErr
	}
	return s.singleUser, nil
}

// pathID 读取路径中的 {id}。
func pathID(r *http.Request) (int64, error) {
	raw := r.PathValue("id")
	if strings.TrimSpace(raw) == "" {
		return 0, badRequest("缺少 id")
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, badRequest("id 不合法")
	}
	return id, nil
}
