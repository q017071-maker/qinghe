// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package service

import (
	"strings"

	"qjrxy/internal/cpdaily"
	"qjrxy/internal/store"
)

// legacyLeaveStatusText 映射旧版辅导猫请假记录的状态码。
func legacyLeaveStatusText(code string) string {
	switch strings.TrimSpace(code) {
	case "4", "8", "100":
		return "已完成"
	case "5":
		return "即将休假"
	case "6":
		return "正在休假中"
	case "7":
		return "销假逾期"
	}
	return "已同步"
}

// legacyLeaveTasksFromRecords 将旧版请假列表同时映射成「请假」「销假」两类只读任务。
func legacyLeaveTasksFromRecords(recs []cpdaily.LegacyLeaveRecord) []store.Task {
	out := make([]store.Task, 0, len(recs)*2)
	for _, r := range recs {
		id := strings.TrimSpace(r.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(r.LeaveType)
		if name == "" {
			name = "请假"
		}
		statusText := legacyLeaveStatusText(r.Status)
		if statusText == "已完成" && r.ActStatus == "7" {
			statusText = "销假逾期"
		}
		done := statusText == "已完成" || strings.TrimSpace(r.ActStatus) == "8" || strings.TrimSpace(r.ActStatus) == "100"
		status := "pending"
		if done {
			status = "done"
		}
		out = append(out, store.Task{
			Kind: "leave", SignInstanceWID: "legacy-leave:" + id, SignWID: id,
			TaskName: name, Sender: "今日校园 · 请假", StartTime: r.StartTime, EndTime: r.EndTime,
			Status: status, SignStatusText: statusText,
		})
		out = append(out, store.Task{
			Kind: "leave_cancel", SignInstanceWID: "legacy-leave-cancel:" + id, SignWID: id,
			TaskName: name, Sender: "今日校园 · 销假", StartTime: r.StartTime, EndTime: r.EndTime,
			Status: status, SignStatusText: statusText,
		})
	}
	return out
}
