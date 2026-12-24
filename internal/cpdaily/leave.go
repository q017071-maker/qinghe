// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package cpdaily

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// LegacyLeaveRecord 是旧版辅导猫请假列表里本项目用于展示的最少字段。
// 列表响应用 FKeyCat 加密，不能直接 json.Unmarshal。
type LegacyLeaveRecord struct {
	ID         string
	LeaveType  string
	Status     string
	ActStatus  string
	ApplyTime  string
	StartTime  string
	EndTime    string
	ActEndTime string
}

// postLegacyLeave 发送旧版请假应用请求，并解码其专属的 AES 响应。
func (c *Client) postLegacyLeave(ctx context.Context, host, path string, payload any) ([]byte, error) {
	host = NormalizeHost(host)
	if host == "" {
		return nil, errors.New("学校域名无效")
	}
	body := []byte("{}")
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	url := "https://" + host + "/wec-counselor-leave-apps" + path
	resp, err := c.do(ctx, http.MethodPost, url, map[string]string{
		"Accept": "application/json, text/plain, */*", "Content-Type": "application/json",
	}, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, &APIError{Code: fmt.Sprintf("%d", resp.StatusCode), Message: "请假接口请求失败"}
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return nil, errors.New("请假接口返回为空")
	}
	if !strings.HasPrefix(text, "{") {
		dec, derr := AESDecryptCBC(text, FKeyCat)
		if derr != nil {
			if looksLikeLoginPage(raw) || looksLikeHTMLPage(raw) {
				return nil, &APIError{Code: "401", Message: "登录状态已失效，需要重新登录"}
			}
			return nil, fmt.Errorf("请假接口响应无法解码：%w", derr)
		}
		text = dec
	}
	return []byte(text), nil
}

// FetchLegacyLeaveRecords 读取旧版辅导猫请假列表（含请假与销假状态）。
func (c *Client) FetchLegacyLeaveRecords(ctx context.Context, host string) ([]LegacyLeaveRecord, error) {
	raw, err := c.postLegacyLeave(ctx, host, "/leave/stu/list", nil)
	if err != nil {
		return nil, err
	}
	var root struct {
		Code    flexString `json:"code"`
		Message string     `json:"message"`
		Datas   struct {
			Rows []struct {
				ID         string     `json:"id"`
				LeaveType  string     `json:"leaveType"`
				Status     flexString `json:"status"`
				ActStatus  flexString `json:"actStatus"`
				ApplyTime  string     `json:"applyTime"`
				StartTime  string     `json:"startTime"`
				EndTime    string     `json:"endTime"`
				ActEndTime string     `json:"actEndTime"`
			} `json:"rows"`
		} `json:"datas"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("解析请假列表失败：%w", err)
	}
	if strings.TrimSpace(string(root.Code)) != "0" {
		return nil, &APIError{Code: string(root.Code), Message: firstNonEmpty(root.Message, "读取请假列表失败")}
	}
	out := make([]LegacyLeaveRecord, 0, len(root.Datas.Rows))
	for _, row := range root.Datas.Rows {
		if strings.TrimSpace(row.ID) == "" {
			continue
		}
		out = append(out, LegacyLeaveRecord{
			ID: row.ID, LeaveType: row.LeaveType, Status: string(row.Status), ActStatus: string(row.ActStatus),
			ApplyTime: row.ApplyTime, StartTime: row.StartTime, EndTime: row.EndTime, ActEndTime: row.ActEndTime,
		})
	}
	return out, nil
}
