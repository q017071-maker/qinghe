// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package cpdaily

import "testing"

func TestParseSmartDormInfo(t *testing.T) {
	raw := []byte(`{"code":"0","msg":"","data":{
		"CONFIG_INFO":{"IN_DATE":true,"IN_TIME":false,"KQRQ":"2026-12-23","CQKSSJ":"22:00","CQJSSJ":"22:30:00","DZ_SFXYPZ":"1"},
		"QD_INFO":{"hasQd":false,"IS_ZCGS":0,"IS_WG":"false"},
		"DD_LIST":[{"QDDD":"测试宿舍楼","JDZB":"120.000000","WDZB":"30.000000","YXFW":30,"DDDM":"D1"}],
		"SSL_INFO":{"SSLDM_DISPLAY":"测试宿舍楼","XSBH":"demo-student-001","XM":"测试学生"},
		"IS_CQMD":true,"IS_QJ":false
	}}`)
	got, err := ParseSmartDormInfo(raw)
	if err != nil {
		t.Fatal(err)
	}
	if !got.InDate || got.InTime {
		t.Fatalf("flags = inDate:%v inTime:%v", got.InDate, got.InTime)
	}
	if got.Date != "2026-12-23" || got.StartClock != "22:00" || got.EndClock != "22:30:00" {
		t.Fatalf("config = %q %q %q", got.Date, got.StartClock, got.EndClock)
	}
	if got.HasSigned || got.IsLeave || !got.IsInList {
		t.Fatalf("state = %+v", got)
	}
	if !got.NeedPhoto {
		t.Fatal("DZ_SFXYPZ=1 should require a selfie photo")
	}
	if got.Dorm != "测试宿舍楼" || got.StudentNo != "demo-student-001" {
		t.Fatalf("student = %+v", got)
	}
	if len(got.Points) != 1 || got.Points[0].Name != "测试宿舍楼" || got.Points[0].Radius != 30 {
		t.Fatalf("points = %+v", got.Points)
	}
}

// 智慧学工部分部署的 getKqInfo 实际上没有 IS_CQMD 字段；缺省时不能把学生误判为
// “不在查寝名单”，否则即使时间、位置都满足也不会提交。
func TestParseSmartDormInfoMissingCqmdDefaultsInList(t *testing.T) {
	got, err := ParseSmartDormInfo([]byte(`{"code":"0","data":{"CONFIG_INFO":{"IN_DATE":true,"IN_TIME":true},"QD_INFO":{"hasQd":false}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsInList {
		t.Fatal("missing IS_CQMD should default to in-list for this deployment")
	}
}

func TestParseSmartDormInfoSigned(t *testing.T) {
	got, err := ParseSmartDormInfo([]byte(`{"code":0,"data":{"QD_INFO":{"hasQd":true,"QDSJ":"2026-12-23 22:05:00"},"CONFIG_INFO":{"IN_TIME":true}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !got.HasSigned || got.SignTime != "2026-12-23 22:05:00" || !got.InTime {
		t.Fatalf("got %+v", got)
	}
}
