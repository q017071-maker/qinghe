// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package service

import (
	"testing"

	"qjrxy/internal/cpdaily"
	"qjrxy/internal/store"
)

func TestSmartDormTaskFromState(t *testing.T) {
	state := &cpdaily.SmartDormState{
		InDate: true, Date: "2026-12-23", StartClock: "22:00", EndClock: "22:30:00",
		IsInList: true, Dorm: "测试宿舍楼",
	}
	tasks := smartDormTaskFromState(state)
	if len(tasks) != 1 {
		t.Fatalf("tasks = %d", len(tasks))
	}
	got := tasks[0]
	if got.Kind != "attendance" || got.SignInstanceWID != "smartdorm:2026-12-23" {
		t.Fatalf("identity = %+v", got)
	}
	if got.SignDate != "2026-12-23" || got.BeginClock != "22:00" || got.EndClock != "22:30" {
		t.Fatalf("window = %+v", got)
	}
	if got.SignStatus != "" || got.Status == "done" {
		t.Fatalf("should rely on time window, got %+v", got)
	}
}

func TestSmartDormTaskFromStateSigned(t *testing.T) {
	got := smartDormTaskFromState(&cpdaily.SmartDormState{HasSigned: true, Date: "2026-12-23", Dorm: "测试宿舍楼"})[0]
	if got.Status != "done" || got.SignStatus != "4" {
		t.Fatalf("signed task = %+v", got)
	}
}

func TestSmartDormSignRangeFromState(t *testing.T) {
	state := &cpdaily.SmartDormState{
		InDate: true, Date: "2026-12-23", StartClock: "22:00", EndClock: "22:30:00",
		IsInList: true, Dorm: "测试宿舍楼",
		Points: []cpdaily.SmartDormPoint{
			{Name: "其他宿舍楼", Long: 116, Lat: 39, Radius: 100},
			{Name: "测试宿舍楼", Long: 117.396275, Lat: 31.917263, Radius: 150},
		},
	}
	rng, err := smartDormSignRangeFromState(state, &store.Account{})
	if err != nil {
		t.Fatal(err)
	}
	if rng.Lon != 117.396275 || rng.Lat != 31.917263 || rng.Radius != 150 || rng.Address != "测试宿舍楼" {
		t.Fatalf("range = %+v", rng)
	}
	if rng.TaskName != "智能查寝 · 测试宿舍楼" || rng.SignInstanceWID != "smartdorm:2026-12-23" {
		t.Fatalf("identity = %+v", rng)
	}
	if rng.BeginTime != "2026-12-23 22:00" || rng.EndTime != "2026-12-23 22:30" {
		t.Fatalf("window = %+v", rng)
	}
}

func TestSmartLeaveTasksFromRecords(t *testing.T) {
	got := smartLeaveTasksFromRecords([]cpdaily.SmartLeaveRecord{{
		ID: "SQ1", LeaveType: "病假", ApprovalStatus: "已通过",
		CancelStatus: "已销假", CancelMode: "定位销假", CancelCode: "1",
		Start: "2026-12-16 08:00:00", End: "2026-12-16 12:13:00",
	}})
	if len(got) != 2 {
		t.Fatalf("tasks = %d", len(got))
	}
	leave, cancel := got[0], got[1]
	if leave.Kind != "leave" || leave.TaskName != "病假" || leave.Status != "done" || leave.SignStatusText != "已通过" {
		t.Fatalf("leave = %+v", leave)
	}
	if cancel.Kind != "leave_cancel" || cancel.SignInstanceWID == leave.SignInstanceWID || cancel.Status != "done" {
		t.Fatalf("cancel = %+v", cancel)
	}
	if cancel.SignStatusText != "已销假" || cancel.TaskName != "病假 · 定位销假" {
		t.Fatalf("cancel display = %+v", cancel)
	}
}

func TestSmartLeaveTasksPendingCancel(t *testing.T) {
	got := smartLeaveTasksFromRecords([]cpdaily.SmartLeaveRecord{{ID: "SQ2", LeaveType: "事假", ApprovalStatus: "已通过", CancelCode: "0"}})
	if len(got) != 2 || got[1].Status == "done" || got[1].SignStatusText != "未销假" {
		t.Fatalf("pending cancel = %+v", got)
	}
}

func TestSmartReturnTasksFromRecords(t *testing.T) {
	got := smartReturnTasksFromRecords([]cpdaily.SmartReturnRecord{{
		ID: "R1", Holiday: "元旦", ConfirmStatus: "已确认", ApprovalStatus: "已通过",
		LeaveDate: "2026-12-31", ReturnDate: "2027-01-03",
	}})
	if len(got) != 1 || got[0].Kind != "return_register" || got[0].TaskName != "元旦" || got[0].Status != "done" {
		t.Fatalf("return = %+v", got)
	}
	if got[0].StartTime != "2026-12-31" || got[0].EndTime != "2027-01-03" {
		t.Fatalf("time = %+v", got[0])
	}
}
