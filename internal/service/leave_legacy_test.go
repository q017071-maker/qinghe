// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package service

import (
	"testing"

	"qjrxy/internal/cpdaily"
)

func TestLegacyLeaveTasksFromRecords(t *testing.T) {
	recs := []cpdaily.LegacyLeaveRecord{
		{ID: "old", LeaveType: "事假", Status: "4", ActStatus: "8", StartTime: "11-20 17:59", EndTime: "11-22 17:59"},
		{ID: "overdue", LeaveType: "病假", Status: "7", ActStatus: "7", StartTime: "11-17 12:00", EndTime: "11-20 15:00"},
	}
	tasks := legacyLeaveTasksFromRecords(recs)
	if len(tasks) != 4 {
		t.Fatalf("tasks = %d", len(tasks))
	}
	var overdueLeave, overdueCancel bool
	for _, task := range tasks {
		switch {
		case task.SignWID == "old":
			if task.Status != "done" {
				t.Fatalf("已完成请假不应显示待处理：%+v", task)
			}
		case task.SignWID == "overdue" && task.Kind == "leave":
			overdueLeave = task.Status == "pending" && task.SignStatusText == "销假逾期"
		case task.SignWID == "overdue" && task.Kind == "leave_cancel":
			overdueCancel = task.Status == "pending" && task.SignStatusText == "销假逾期"
		}
	}
	if !overdueLeave || !overdueCancel {
		t.Fatalf("逾期记录应映射为请假和销假待处理：留=%v 销=%v", overdueLeave, overdueCancel)
	}
}
