// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package cpdaily

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// 智慧学工里的其它学生应用（与智能查寝共用 stu.<school> 的 xsfw 网关和登录态）。
const (
	smartDormApp     = "swmzncqapp"
	smartDormAppID   = "5405362541914944"
	smartLeaveApp    = "xsqjapp"
	smartLeaveAppID  = "4810794463325921"
	smartReturnApp   = "jjrlfxapp"
	smartReturnAppID = "4646764215281018"
)

// SmartLeaveRecord 是 xsqjapp「我的请假」列表里本项目会用到的字段。
// 原接口一行有四十多个键，其中学号、手机、住址等敏感原文一律不落这里。
type SmartLeaveRecord struct {
	ID             string // SQBH，申请编号
	LeaveType      string // QJLX_DISPLAY
	ApprovalStatus string // SHZT_DISPLAY（兼容接口拼写 SHZT_DISPALY）
	CancelStatus   string // XJZT_DISPLAY
	CancelMode     string // XJLX_DISPLAY
	CancelCode     string // XJZT：0 未销假 / 1 已销假（实测）
	Start          string // QJKSRQ
	End            string // QJJSRQ
	ApplyDate      string // SQRQ
	Days           string // QJTS
}

// SmartReturnRecord 是 jjrlfxapp「节假日离返校」登记记录里本项目会用到的字段。
type SmartReturnRecord struct {
	ID             string // WID
	Holiday        string // JJRDM_DISPLAY
	ApprovalStatus string // SHZT_DISPLAY
	ConfirmStatus  string // QRZT_DISPLAY
	RegisterDate   string // DJRQ
	LeaveDate      string // LXRQ
	ReturnDate     string // YJFXRQ
	Reason         string // LXYYDM_DISPLAY
	Destination    string // QXMDD
	Note           string // BZ
	SchoolYear     string // DJXN_DISPLAY
}

// xsfwPost 发送 xsfw 应用常见的表单 POST。与 swmzncqapp 的 data=JSON
// 包装不同，xsqjapp/jjrlfxapp 的表格查询直接使用 pageSize=... 的普通表单。
func (s *SmartDormClient) xsfwPost(ctx context.Context, app, path, body string) ([]byte, error) {
	referer := s.baseURL + "/xsfw/sys/" + app + "/*default/index.do"
	headers := map[string]string{
		"Accept":           "application/json, text/plain, */*",
		"Content-Type":     "application/x-www-form-urlencoded; charset=UTF-8",
		"X-Requested-With": "XMLHttpRequest",
		"Origin":           s.baseURL,
		"Referer":          referer,
	}
	ctx = WithFlow(ctx, FlowScanLogin)
	resp, err := s.c.do(ctx, http.MethodPost, s.baseURL+path, headers, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, &APIError{Code: strconv.Itoa(resp.StatusCode),
			Message: fmt.Sprintf("智慧学工接口 HTTP %d：%s", resp.StatusCode, truncate(string(raw), 160))}
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return raw, nil
	}
	if !strings.HasPrefix(trimmed, "{") {
		if looksLikeLoginPage(raw) || looksLikeHTMLPage(raw) {
			return nil, &APIError{Code: "401", Message: "智慧学工登录状态已失效，请重新扫码获取登录态"}
		}
		return nil, fmt.Errorf("智慧学工返回的不是 JSON：%s", truncate(trimmed, 120))
	}
	return raw, nil
}

// EnsureXsfwRole 切到某个智慧学工应用的角色。智慧学工的 _WEU 同一时刻
// 只对一个应用有效：查寝、请假、节假日离返校之间每次切换都要重新取
// 当前账号在该应用下的角色 id（不能写死，且可能因账号为空）。
//
// 返回 ok=false 表示服务器 200 但没有给这个账号任何角色，按“该应用当前
// 不可用/无数据”处理；error 才是真正的请求或解析失败。
func (s *SmartDormClient) EnsureXsfwRole(ctx context.Context, app, appID string) (bool, error) {
	cfgURL := "/xsfw/sys/swpubapp/indexmenu/getAppConfig.do?appId=" + url.QueryEscape(appID) + "&appName=" + url.QueryEscape(app)
	raw, err := s.xsfwPost(ctx, app, cfgURL, "")
	if err != nil {
		return false, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return false, nil
	}
	var cfg struct {
		Header struct {
			DropMenu []struct {
				ID string `json:"id"`
			} `json:"dropMenu"`
		} `json:"HEADER"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return false, fmt.Errorf("解析智慧学工应用配置失败：%w", err)
	}
	if len(cfg.Header.DropMenu) == 0 || strings.TrimSpace(cfg.Header.DropMenu[0].ID) == "" {
		return false, nil
	}
	roleID := strings.TrimSpace(cfg.Header.DropMenu[0].ID)
	path := "/xsfw/sys/funauthapp/api/changeAppRole/" + url.PathEscape(app) + "/" + url.PathEscape(roleID) + ".do"
	changed, err := s.xsfwPost(ctx, app, path, "")
	if err != nil {
		return false, err
	}
	var result struct {
		Success bool `json:"success"`
	}
	if err := json.Unmarshal(changed, &result); err != nil || !result.Success {
		return false, errors.New("智慧学工切换应用角色失败")
	}
	return true, nil
}

// RestoreSmartDormRole 把 _WEU 切回学生查寝，供下一次 getKqInfo 使用。
func (s *SmartDormClient) RestoreSmartDormRole(ctx context.Context) error {
	ok, err := s.EnsureXsfwRole(ctx, smartDormApp, smartDormAppID)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("智慧学工未返回查寝角色")
	}
	return nil
}

func smartJSONInt(raw json.RawMessage) int {
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		n, _ = strconv.Atoi(strings.TrimSpace(s))
	}
	return n
}

// queryXsfwTable 分页读取一个 emap 模型。只取页大小可控的几页，避免学校
// 返回异常 totalSize 时无限循环；记录多时任务列表会显示最近几页。
func (s *SmartDormClient) queryXsfwTable(ctx context.Context, app, appID, module, model string) ([]map[string]json.RawMessage, error) {
	const pageSize = 50
	var all []map[string]json.RawMessage
	total := -1
	for pageNo := 1; pageNo <= 10; pageNo++ {
		path := "/xsfw/sys/" + app + "/modules/" + url.PathEscape(module) + "/" + url.PathEscape(model) + ".do"
		body := "pageSize=" + strconv.Itoa(pageSize) + "&pageNumber=" + strconv.Itoa(pageNo) + "&querySetting=%5B%5D"
		raw, err := s.xsfwPost(ctx, app, path, body)
		if err != nil {
			return nil, err
		}
		var root struct {
			Code  jsonRawString              `json:"code"`
			Msg   string                     `json:"msg"`
			Datas map[string]json.RawMessage `json:"datas"`
		}
		if err := json.Unmarshal(raw, &root); err != nil {
			return nil, fmt.Errorf("解析智慧学工 %s 失败：%w", model, err)
		}
		if string(root.Code) != "0" {
			msg := strings.TrimSpace(root.Msg)
			if msg == "" {
				msg = "code=" + string(root.Code)
			}
			return nil, &APIError{Code: string(root.Code), Message: msg}
		}
		tableRaw, ok := root.Datas[model]
		if !ok {
			return nil, fmt.Errorf("智慧学工 %s 返回缺少 datas.%s", model, model)
		}
		var table struct {
			TotalSize json.RawMessage              `json:"totalSize"`
			Rows      []map[string]json.RawMessage `json:"rows"`
		}
		if err := json.Unmarshal(tableRaw, &table); err != nil {
			return nil, fmt.Errorf("解析智慧学工 %s 列表失败：%w", model, err)
		}
		total = smartJSONInt(table.TotalSize)
		for _, row := range table.Rows {
			// smartAnyString expects a lower-cased key map; keep the same
			// convention as ParseSmartDormInfo's nested response maps.
			all = append(all, smartLowerMap(row))
		}
		if len(table.Rows) == 0 || (total >= 0 && len(all) >= total) {
			break
		}
	}
	return all, nil
}

// FetchSmartLeaveRecords 读 xsqjapp「我的请假」。每一行既是请假申请，也带有
// 销假状态（XJZT/XJZT_DISPLAY）；上层按这个状态分别生成请假和销假两类任务。
func (s *SmartDormClient) FetchSmartLeaveRecords(ctx context.Context) ([]SmartLeaveRecord, error) {
	ok, err := s.EnsureXsfwRole(ctx, smartLeaveApp, smartLeaveAppID)
	if err != nil || !ok {
		return nil, err
	}
	rows, err := s.queryXsfwTable(ctx, smartLeaveApp, smartLeaveAppID, "wdqj", "wdqjbg")
	if err != nil {
		return nil, err
	}
	out := make([]SmartLeaveRecord, 0, len(rows))
	for _, m := range rows {
		id := smartAnyString(m, "SQBH")
		if id == "" {
			continue
		}
		approval := smartAnyString(m, "SHZT_DISPLAY", "SHZT_DISPALY")
		out = append(out, SmartLeaveRecord{
			ID:             id,
			LeaveType:      smartAnyString(m, "QJLX_DISPLAY", "QJLX"),
			ApprovalStatus: approval,
			CancelStatus:   smartAnyString(m, "XJZT_DISPLAY"),
			CancelMode:     smartAnyString(m, "XJLX_DISPLAY"),
			CancelCode:     smartAnyString(m, "XJZT"),
			Start:          smartAnyString(m, "QJKSRQ"),
			End:            smartAnyString(m, "QJJSRQ"),
			ApplyDate:      smartAnyString(m, "SQRQ"),
			Days:           smartAnyString(m, "QJTS"),
		})
	}
	return out, nil
}

// FetchSmartReturnRecords 读 jjrlfxapp「节假日离返校」的校内登记历史。
// 账号在 jjrlfxapp 没有角色时 getAppConfig 返回空，按“暂无可用任务”处理。
func (s *SmartDormClient) FetchSmartReturnRecords(ctx context.Context) ([]SmartReturnRecord, error) {
	ok, err := s.EnsureXsfwRole(ctx, smartReturnApp, smartReturnAppID)
	if err != nil || !ok {
		return nil, err
	}
	rows, err := s.queryXsfwTable(ctx, smartReturnApp, smartReturnAppID, "register", "xsdjlsjlbg")
	if err != nil {
		return nil, err
	}
	out := make([]SmartReturnRecord, 0, len(rows))
	for _, m := range rows {
		id := smartAnyString(m, "WID")
		if id == "" {
			continue
		}
		out = append(out, SmartReturnRecord{
			ID:             id,
			Holiday:        smartAnyString(m, "JJRDM_DISPLAY", "JJRDM"),
			ApprovalStatus: smartAnyString(m, "SHZT_DISPLAY", "SHZT_DISPALY"),
			ConfirmStatus:  smartAnyString(m, "QRZT_DISPLAY", "QRZT"),
			RegisterDate:   smartAnyString(m, "DJRQ"),
			LeaveDate:      smartAnyString(m, "LXRQ"),
			ReturnDate:     smartAnyString(m, "YJFXRQ"),
			Reason:         smartAnyString(m, "LXYYDM_DISPLAY"),
			Destination:    smartAnyString(m, "QXMDD"),
			Note:           smartAnyString(m, "BZ"),
			SchoolYear:     smartAnyString(m, "DJXN_DISPLAY"),
		})
	}
	return out, nil
}
