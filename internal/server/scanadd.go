// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package server

import (
	"encoding/base64"
	"net/http"
	"strings"

	"qjrxy/internal/service"

	qrcode "github.com/skip2/go-qrcode"
)

// handleScanAddTicket 生成「一次扫码添加账号」的二维码。
//
// 与已有账号的 /accounts/{id}/login-scan 区别：这里还没有账号记录。
// 用户只需选一次学校，手机扫码后同一个页面上完成「授权当前设备」
// 和「登录账号」，服务端从学校资料接口读出学号后自动建档。
func (s *Server) handleScanAddTicket(w http.ResponseWriter, r *http.Request) {
	user, err := requireUser(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	var req struct {
		SchoolName string `json:"schoolName"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	start, err := s.svc.CreateScanAddTicket(r.Context(), user.ID, req.SchoolName)
	if err != nil {
		writeError(w, err)
		return
	}
	scanURL := absoluteURL(r) + "/scan-add.html?t=" + start.Ticket
	var png []byte
	if qr, err := qrcode.New(scanURL, qrcode.Medium); err == nil {
		qr.DisableBorder = false
		png, _ = qr.PNG(360)
	}
	writeData(w, http.StatusOK, map[string]any{
		"ticket":     start.Ticket,
		"url":        scanURL,
		"expiresAt":  start.ExpiresAt,
		"qrcode":     "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		"schoolName": start.SchoolName,
		"host":       start.Host,
	})
}

// handleScanAddInfo 给手机扫码确认页读取学校和授权参数。
// 票据本身即授权；这里只返回本次要登录的学校和 OAuth 参数，
// 不返回任何已有账号的 cookie 或密码。
func (s *Server) handleScanAddInfo(w http.ResponseWriter, r *http.Request) {
	ticket := strings.TrimSpace(r.URL.Query().Get("t"))
	if ticket == "" {
		writeError(w, badRequest("缺少票据"))
		return
	}
	school, host, oauth, expires, err := s.svc.ScanAddTicketInfo(ticket)
	if err != nil {
		writeError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"schoolName":  school,
		"host":        host,
		"clientId":    oauth.ClientID,
		"redirectUri": oauth.RedirectURI,
		"state":       oauth.State,
		"expiresAt":   expires,
	})
}

// handleScanAddSubmit 由手机扫码确认页调用：交出学校票据与设备指纹。
func (s *Server) handleScanAddSubmit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Ticket      string `json:"ticket"`
		ModAuth     string `json:"modAuthCas"`
		TGC         string `json:"tgc"`
		CookieToken string `json:"cookieToken"`
		AppUserID   string `json:"appUserId"`
		Host        string `json:"host"`
		School      string `json:"school"`
		Device      struct {
			DeviceID      string `json:"deviceId"`
			DeviceModel   string `json:"deviceModel"`
			SystemVersion string `json:"systemVersion"`
			BuildID       string `json:"buildId"`
			SystemName    string `json:"systemName"`
			AppVersion    string `json:"appVersion"`
			WisDeviceID   string `json:"wisDeviceId"`
			UserAgent     string `json:"userAgent"`
		} `json:"device"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	err := s.svc.SubmitScanAdd(req.Ticket, service.ScanLoginResult{
		Ticket:      req.ModAuth,
		TGC:         req.TGC,
		CookieToken: req.CookieToken,
		AppUserID:   req.AppUserID,
		Host:        req.Host,
		School:      req.School,
		Device: service.DeviceInfo{
			DeviceID:      req.Device.DeviceID,
			DeviceModel:   req.Device.DeviceModel,
			SystemVersion: req.Device.SystemVersion,
			BuildID:       req.Device.BuildID,
			SystemName:    req.Device.SystemName,
			AppVersion:    req.Device.AppVersion,
			WisDeviceID:   req.Device.WisDeviceID,
			UserAgent:     req.Device.UserAgent,
		},
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"message": "登录信息已提交，正在自动识别学号，请稍候",
	})
}

// handleScanAddPoll 由电脑端轮询：命中结果时同步完成自动建档与登录落库。
func (s *Server) handleScanAddPoll(w http.ResponseWriter, r *http.Request) {
	user, err := requireUser(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	ticket := strings.TrimSpace(r.URL.Query().Get("t"))
	if ticket == "" {
		writeError(w, badRequest("缺少票据"))
		return
	}
	pending, account, err := s.svc.PollScanAdd(r.Context(), user.ID, ticket)
	if err != nil {
		writeError(w, err)
		return
	}
	if pending || account == nil {
		writeData(w, http.StatusOK, map[string]any{"pending": true})
		return
	}
	writeData(w, http.StatusOK, map[string]any{
		"pending":   false,
		"collected": true,
		"account":   toAccountView(account),
	})
}
