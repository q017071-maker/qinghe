// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"qjrxy/internal/cpdaily"
	"qjrxy/internal/events"
	"qjrxy/internal/store"
)

// completeSmartDormScanAdd 是「扫码添加账号」在智慧学工学校上的路径。
// cookieToken 是一次性的，所以必须在旧辅导猫 OAuth 之前就用它换取
// stu.ahly.edu.cn 的新系统会话；学号和姓名来自 getKqInfo 的 SSL_INFO。
func (s *Service) completeSmartDormScanAdd(ctx context.Context, userID int64, t *scanAddTicket, result *ScanLoginResult, base string) (*store.Account, error) {
	if strings.TrimSpace(result.CookieToken) == "" {
		return nil, errors.New("没有收到今日校园账号授权凭据，请回电脑端刷新二维码后重试")
	}
	opts := s.opts
	opts.Label = "scan-add"
	cookies, xerr := cpdaily.ExchangeSmartDormCookieToken(ctx, opts, base, result.CookieToken, result.Device.UserAgent)
	if xerr != nil {
		return nil, fmt.Errorf("今日校园账号授权成功，但智慧学工换票失败：%w", xerr)
	}
	finalCookies, state, ferr := cpdaily.SmartDormFetch(ctx, opts, base, cookies)
	if ferr != nil {
		return nil, fmt.Errorf("智慧学工登录成功，但读取查寝信息失败：%w", ferr)
	}
	username := strings.TrimSpace(state.StudentNo)
	if username == "" {
		return nil, errors.New("智慧学工已登录，但没有返回学号（SSL_INFO.XSBH）")
	}
	alias := strings.TrimSpace(state.Name)
	if alias == "" {
		alias = username
	}

	account, err := s.db.AccountBySchoolUsername(ctx, userID, t.SchoolName, username)
	if errors.Is(err, store.ErrNotFound) {
		account, _, err = s.CreateAccount(ctx, userID, AccountInput{
			SchoolName: t.SchoolName,
			Username:   username,
			Alias:      alias,
		})
		if err != nil {
			return nil, err
		}
		s.notify(userID, events.TopicAccounts)
	} else if err != nil {
		return nil, err
	}
	if strings.TrimSpace(account.Host) == "" {
		account.Host = t.Host
		if err := s.db.UpdateAccount(ctx, account); err != nil {
			return nil, err
		}
	}
	if err := s.db.UpdateAccountSession(ctx, account.ID, encodeCookies(finalCookies), "authorized"); err != nil {
		return nil, err
	}
	if result.AppUserID != "" && result.AppUserID != strings.TrimSpace(account.AppUserID) {
		if err := s.db.UpdateAccountAppUserID(ctx, account.ID, result.AppUserID); err != nil {
			return nil, err
		}
	}
	if err := s.applyScannedDevice(ctx, userID, account, result.Device); err != nil {
		return nil, err
	}
	s.notify(userID, events.TopicAccounts)
	return s.db.AccountByID(ctx, userID, account.ID)
}

// smartDormDatePart 只取日期部分，兼容 "2026-12-23" /
// "2026-12-23 00:00:00" 两种下发格式。
func smartDormDatePart(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return s
}

// smartDormClockPart 取 HH:mm，兼容 "22:00" / "22:00:00"。
func smartDormClockPart(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) >= 5 && s[2] == ':' {
		return s[:5]
	}
	return s
}

// smartDormTaskFromState 把智慧学工的“每日一条查寝状态”映射成前端
// 已经在使用的查寝 Task。接口没有旧辅导猫那种 signInstanceWid，这里用
// smartdorm:<日期> 作为稳定标识；RunTask 会根据账号 host 走新的提交路径。
func smartDormTaskFromState(state *cpdaily.SmartDormState) []store.Task {
	if state == nil {
		return nil
	}
	date := smartDormDatePart(state.Date)
	if date == "" {
		date = time.Now().Format("2006-01-02")
	}
	begin := smartDormClockPart(state.StartClock)
	end := smartDormClockPart(state.EndClock)
	if begin == "" || end == "" {
		// 少数部署只给 IN_TIME/IN_DATE，不给起止时间；至少不要让旧
		// 调度器把空白时间当“随时可执行”，由运行前的服务端实时查询兜底。
		if state.InDate && state.InTime && !state.HasSigned {
			begin, end = "", ""
		}
	}
	name := "智能查寝"
	if strings.TrimSpace(state.Dorm) != "" {
		name += " · " + strings.TrimSpace(state.Dorm)
	}
	t := store.Task{
		Kind:            string(cpdaily.KindAttendance),
		SignInstanceWID: "smartdorm:" + date,
		TaskName:        name,
		Sender:          "智慧学工",
		SignDate:        date,
		BeginClock:      begin,
		EndClock:        end,
		SignStatusText:  "",
	}
	if begin != "" && end != "" {
		t.StartTime = date + " " + begin
		t.EndTime = date + " " + end
	}
	switch {
	case state.HasSigned:
		t.Status = "done"
		t.SignStatus = "4"
		t.SignStatusText = "已签到"
		if state.SignTime != "" {
			t.SignStatusText += " " + state.SignTime
		}
	case state.IsNormal:
		t.Status = "done"
		t.SignStatus = "4"
		t.SignStatusText = "已正常归宿"
	case state.IsLate:
		t.Status = "done"
		t.SignStatus = "4"
		t.SignStatusText = "已记晚归"
	case state.IsLeave:
		t.Status = "leave"
		t.SignStatusText = "已请假"
	}
	// 其余情况不写 signStatus：让前端/调度器按 KQRQ + 起止时段判断，
	// 这样“未到时间”的任务可以被定时器在开始时刻自动唤醒。
	return []store.Task{t}
}

const (
	smartLeaveKind       = "leave"
	smartLeaveCancelKind = "leave_cancel"
	smartReturnKind      = "return_register"
)

func smartStatusDone(s string) bool {
	s = strings.TrimSpace(s)
	return strings.Contains(s, "通过") || strings.Contains(s, "已销假") ||
		strings.Contains(s, "已确认") || strings.Contains(s, "已完成") ||
		strings.Contains(s, "已登记")
}

// smartLeaveTasksFromRecords 把 xsqjapp「我的请假」的每条记录展开成两类视图：
//   - leave：请假记录本身（审批状态显示在 SignStatusText）
//   - leave_cancel：同一条记录的销假状态视图（已销假/未销假）
//
// xsqjapp 没有独立的“待销假列表”；它的官方列表就是 wdqjbg，里面用
// XJZT/XJZT_DISPLAY 同时带回销假状态。这里不做写操作，只读展示。
func smartLeaveTasksFromRecords(recs []cpdaily.SmartLeaveRecord) []store.Task {
	out := make([]store.Task, 0, len(recs)*2)
	for _, r := range recs {
		id := strings.TrimSpace(r.ID)
		if id == "" {
			continue
		}
		leaveType := strings.TrimSpace(r.LeaveType)
		if leaveType == "" {
			leaveType = "请假"
		}
		approval := strings.TrimSpace(r.ApprovalStatus)
		if approval == "" {
			approval = "已提交"
		}
		leaveTask := store.Task{
			Kind:            smartLeaveKind,
			SignInstanceWID: "smartleave:" + id,
			SignWID:         id,
			TaskName:        leaveType,
			Sender:          "智慧学工 · 请假",
			StartTime:       r.Start,
			EndTime:         r.End,
			Status:          "pending",
			SignStatusText:  approval,
		}
		if smartStatusDone(approval) {
			leaveTask.Status = "done"
		}
		out = append(out, leaveTask)

		cancelStatus := strings.TrimSpace(r.CancelStatus)
		if cancelStatus == "" {
			switch strings.TrimSpace(r.CancelCode) {
			case "1":
				cancelStatus = "已销假"
			case "0":
				cancelStatus = "未销假"
			default:
				cancelStatus = "已同步"
			}
		}
		cancelName := leaveType
		if mode := strings.TrimSpace(r.CancelMode); mode != "" {
			cancelName = leaveType + " · " + mode
		}
		cancelTask := store.Task{
			Kind:            smartLeaveCancelKind,
			SignInstanceWID: "smartleave-cancel:" + id,
			SignWID:         id,
			TaskName:        cancelName,
			Sender:          "智慧学工 · 销假",
			StartTime:       r.Start,
			EndTime:         r.End,
			Status:          "pending",
			SignStatusText:  cancelStatus,
		}
		if strings.TrimSpace(r.CancelCode) == "1" || strings.Contains(cancelStatus, "已销假") {
			cancelTask.Status = "done"
		}
		out = append(out, cancelTask)
	}
	return out
}

// smartReturnTasksFromRecords 把 jjrlfxapp 的节假日离返校登记记录映射为
// 「返校登记」任务。没有角色/没有登记时服务端给空列表，这里也就为空。
func smartReturnTasksFromRecords(recs []cpdaily.SmartReturnRecord) []store.Task {
	out := make([]store.Task, 0, len(recs))
	for _, r := range recs {
		id := strings.TrimSpace(r.ID)
		if id == "" {
			continue
		}
		name := strings.TrimSpace(r.Holiday)
		if name == "" {
			name = "返校登记"
		}
		statusText := strings.TrimSpace(r.ConfirmStatus)
		if statusText == "" {
			statusText = strings.TrimSpace(r.ApprovalStatus)
		}
		if statusText == "" {
			statusText = "已登记"
		}
		if approval := strings.TrimSpace(r.ApprovalStatus); approval != "" && approval != statusText {
			statusText += " · " + approval
		}
		t := store.Task{
			Kind:            smartReturnKind,
			SignInstanceWID: "smartreturn:" + id,
			SignWID:         id,
			TaskName:        name,
			Sender:          "智慧学工 · 返校登记",
			StartTime:       r.LeaveDate,
			EndTime:         r.ReturnDate,
			Status:          "pending",
			SignStatusText:  statusText,
		}
		if smartStatusDone(statusText) {
			t.Status = "done"
		}
		out = append(out, t)
	}
	return out
}

func appendPreservedKinds(dst, prev []store.Task, kinds ...string) []store.Task {
	want := make(map[string]bool, len(kinds))
	for _, k := range kinds {
		want[k] = true
	}
	for _, t := range prev {
		if want[t.Kind] {
			dst = append(dst, t)
		}
	}
	return dst
}

// syncSmartDormTasks 从智慧学工 swmzncqapp 拉取当日查寝状态并写入任务缓存。
func (s *Service) syncSmartDormTasks(ctx context.Context, userID int64, account *store.Account, baseURL string) ([]store.Task, error) {
	if !account.HasCookie() || strings.EqualFold(account.LoginStatus, "expired") {
		return nil, fmt.Errorf("请先扫码获取智慧学工登录态")
	}
	opts := s.opts
	opts.Label = accountLabel(account.ID)
	dctx := boundCtx(ctx, account.ID)
	client := cpdaily.NewSmartDormClient(opts, baseURL, decodeCookies(account.Cookies))
	// 上一次同步结束会把 _WEU 切回查寝；但若中途异常/人工调过别的学工应用，
	// 先确保角色是查寝再读 getKqInfo，避免 403 被误当成登录失效。
	if rerr := client.RestoreSmartDormRole(dctx); rerr != nil {
		log.Printf("[smart-dorm] 账号 %d 切回查寝角色失败（继续尝试旧接口）：%v", account.ID, rerr)
	}
	raw, err := client.Info(dctx)
	if err != nil {
		// 业务接口可能尚未绑定查寝角色（403），补一次角色再试。
		if berr := client.BindRole(dctx); berr == nil {
			raw, err = client.Info(dctx)
		} else {
			err = fmt.Errorf("%w（重新选择角色失败：%v）", err, berr)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("拉取智慧学工查寝信息失败：%w", err)
	}
	state, err := cpdaily.ParseSmartDormInfo(raw)
	if err != nil {
		return nil, err
	}
	tasks := smartDormTaskFromState(state)

	// 同一个学校智慧学工网关下还有学生请假（xsqjapp）和节假日离返校
	// （jjrlfxapp）。它们与查寝共用会话，但 _WEU 同一时刻只对一个应用有效，
	// 因此每次都要现取应用角色并切换。请假/返校登记只做只读同步。
	previous, _ := s.db.TasksByAccount(ctx, account.ID)
	leaveRecs, lerr := client.FetchSmartLeaveRecords(dctx)
	if lerr != nil {
		log.Printf("[smart-dorm] 账号 %d 同步请假/销假失败：%v", account.ID, lerr)
		tasks = appendPreservedKinds(tasks, previous, smartLeaveKind, smartLeaveCancelKind)
	} else {
		tasks = append(tasks, smartLeaveTasksFromRecords(leaveRecs)...)
	}
	returnRecs, rerr := client.FetchSmartReturnRecords(dctx)
	if rerr != nil {
		log.Printf("[smart-dorm] 账号 %d 同步返校登记失败：%v", account.ID, rerr)
		tasks = appendPreservedKinds(tasks, previous, smartReturnKind)
	} else {
		tasks = append(tasks, smartReturnTasksFromRecords(returnRecs)...)
	}
	// 无论可选应用是否可用，都把会话切回查寝角色后再落库；这样其它入口
	// （手动签到、探测、photoMode 识别）拿到的 cookie 仍然可直接查寝。
	if rerr := client.RestoreSmartDormRole(dctx); rerr != nil {
		log.Printf("[smart-dorm] 账号 %d 同步后切回查寝角色失败：%v", account.ID, rerr)
	}
	if err := s.db.UpdateAccountSession(ctx, account.ID, encodeCookies(client.Cookies()), "authorized"); err != nil {
		return nil, err
	}
	if err := s.db.ReplaceTasks(ctx, account.ID, tasks); err != nil {
		return nil, err
	}
	s.notify(userID, events.TopicTasks)
	return s.db.TasksByAccount(ctx, account.ID)
}

// probeSmartDormAccount 是智慧学工账号的登录态探测：不访问旧辅导猫，
// 而是用新系统的 getKqInfo 验证会话并顺手同步查寝任务。
func (s *Service) probeSmartDormAccount(ctx context.Context, account *store.Account, _ string, res ProbeResult) ProbeResult {
	if !account.HasCookie() || strings.EqualFold(account.LoginStatus, "expired") {
		res.Status = "expired"
		res.Message = "智慧学工登录态已失效，请重新扫码获取登录态"
		res.Error = res.Message
		_ = s.db.RecordProbe(ctx, account.ID, "expired", res.Message)
		return res
	}
	tasks, err := s.SyncTasks(ctx, account.UserID, account.ID)
	if err != nil {
		status := account.LoginStatus
		if status == "" || status == "unknown" {
			status = "authorized"
		}
		msg := "探测失败：" + err.Error()
		if cpdaily.IsAuthExpired(err) {
			status = "expired"
			msg = "智慧学工登录态已失效，需要重新扫码获取登录态"
			_ = s.db.UpdateAccountSession(ctx, account.ID, account.Cookies, "expired")
		}
		res.Status = status
		res.Message = msg
		res.Error = err.Error()
		_ = s.db.RecordProbe(ctx, account.ID, status, msg)
		return res
	}
	attendance := 0
	for i := range tasks {
		if tasks[i].Kind == string(cpdaily.KindAttendance) {
			attendance++
		}
	}
	res.TaskCount = attendance
	res.Status = "authorized"
	detail := describeAttendanceWindow(s, ctx, account.ID)
	// NextTaskWindow 只看“还能不能执行”，已签到的当天任务会被跳过，
	// 于是 describeAttendanceWindow 会误写成“今日暂无查寝任务”。探测结果
	// 是展示给用户看的一句话，已完成/已请假要说清楚。
	for i := range tasks {
		if tasks[i].Kind != string(cpdaily.KindAttendance) {
			continue
		}
		if tasks[i].Status == "done" || tasks[i].SignStatus == "4" {
			detail = "今日查寝已签到"
			break
		}
		if tasks[i].Status == "leave" {
			detail = "今日查寝已请假"
			break
		}
	}
	res.Message = "登录态正常，" + detail
	_ = s.db.RecordProbe(ctx, account.ID, "authorized", res.Message)
	return res
}

// pickSmartDormPoint 在 DD_LIST 里选本宿舍楼的打卡点。
// 优先宿舍名匹配；没有就取第一个（服务器一般只下发学生本人可签的点）。
func pickSmartDormPoint(state *cpdaily.SmartDormState, account *store.Account) (cpdaily.SmartDormPoint, error) {
	if state == nil || len(state.Points) == 0 {
		return cpdaily.SmartDormPoint{}, fmt.Errorf("智慧学工没有下发可用的签到点")
	}
	dorm := strings.TrimSpace(state.Dorm)
	for _, p := range state.Points {
		if dorm != "" && (strings.Contains(p.Name, dorm) || strings.Contains(dorm, p.Name)) {
			return p, nil
		}
	}
	// 只写“4号宿舍楼”而打卡点名写“4号公寓”这类情况，按数字再匹配一次。
	var digitsB strings.Builder
	for _, r := range dorm {
		if r >= '0' && r <= '9' {
			digitsB.WriteRune(r)
		}
	}
	if digits := digitsB.String(); digits != "" {
		for _, p := range state.Points {
			if strings.Contains(p.Name, digits) {
				return p, nil
			}
		}
	}
	if len(state.Points) == 1 {
		return state.Points[0], nil
	}
	// 最后用账号已保存的坐标挑最近的点（两套坐标系可能有偏差，
	// 但仅用于排序，真正提交的仍是学校返回的点坐标）。
	best := 0
	bestD := math.MaxFloat64
	for i, p := range state.Points {
		if account.Lon == 0 && account.Lat == 0 {
			break
		}
		dx := p.Long - account.Lon
		dy := p.Lat - account.Lat
		if d := dx*dx + dy*dy; d < bestD {
			bestD = d
			best = i
		}
	}
	return state.Points[best], nil
}

func smartDormStateMessage(state *cpdaily.SmartDormState) string {
	switch {
	case state == nil:
		return "没有读到查寝状态"
	case state.HasSigned || state.IsNormal || state.IsLate:
		return "今日已完成查寝"
	case state.IsLeave:
		return "今日已请假，无需签到"
	case !state.IsInList:
		return "今日不在查寝名单内"
	case !state.InDate:
		return "今日不是查寝日"
	case !state.InTime:
		return "当前不在查寝时间段内"
	}
	return ""
}

// runSmartDormTask 走智慧学工的 getKqInfo / addKqInfo 完成一次查寝提交。
func (s *Service) runSmartDormTask(ctx context.Context, opts RunOptions, account *store.Account, baseURL string) (*RunOutcome, error) {
	if opts.Kind != "" && opts.Kind != string(cpdaily.KindAttendance) {
		return nil, fmt.Errorf("当前仅支持查寝任务，其他类型任务不会执行")
	}
	if !account.HasCookie() || strings.EqualFold(account.LoginStatus, "expired") {
		return nil, fmt.Errorf("智慧学工登录态已失效，请在账号页重新扫码获取登录态")
	}
	task, err := s.pickTask(ctx, account, opts)
	if err != nil {
		// 缓存可能还停留在昨天/旧窗口，先刷新一次再挑。
		if _, serr := s.SyncTasks(ctx, account.UserID, account.ID); serr == nil {
			task, err = s.pickTask(ctx, account, opts)
		}
	}
	if err != nil {
		return nil, err
	}
	if err := checkTaskWindow(task); err != nil {
		return nil, err
	}
	traceID := NewTraceID()
	ctx = cpdaily.WithTraceID(ctx, traceID)
	logID, err := s.db.CreateLog(ctx, &store.Log{
		UserID: opts.UserID, AccountID: account.ID, PlanID: opts.PlanID,
		TraceID: traceID, TaskName: task.TaskName, Kind: task.Kind,
		Source: defaultIfEmpty(opts.Source, "manual"), Status: store.StatusExecuting,
		Message: "正在向智慧学工提交",
	})
	if err != nil {
		return nil, err
	}
	defer s.notify(opts.UserID, events.TopicLogs)

	fail := func(status, message string) (*RunOutcome, error) {
		message = sanitizeSchoolMessage(message)
		_ = s.db.UpdateLog(ctx, logID, status, message, marshalDetail(map[string]any{"smartDorm": true, "traceId": traceID}))
		return &RunOutcome{LogID: logID, Status: status, Message: message, Task: task.TaskName}, nil
	}

	clientOpts := s.opts
	clientOpts.Label = accountLabel(account.ID)
	dctx := boundCtx(ctx, account.ID)
	dc := cpdaily.NewSmartDormClient(clientOpts, baseURL, decodeCookies(account.Cookies))
	raw, ierr := dc.Info(dctx)
	if ierr != nil {
		if berr := dc.BindRole(dctx); berr == nil {
			raw, ierr = dc.Info(dctx)
		} else {
			ierr = fmt.Errorf("%w（重新选择角色失败：%v）", ierr, berr)
		}
	}
	if ierr != nil {
		return fail(store.StatusPending, "读取智慧学工查寝状态失败："+ierr.Error())
	}
	state, perr := cpdaily.ParseSmartDormInfo(raw)
	if perr != nil {
		return fail(store.StatusPending, perr.Error())
	}
	_ = s.db.UpdateAccountSession(ctx, account.ID, encodeCookies(dc.Cookies()), "authorized")
	if msg := smartDormStateMessage(state); msg != "" {
		if state != nil && (state.HasSigned || state.IsNormal || state.IsLate) {
			_ = s.db.MarkTaskDone(ctx, account.ID, task.Kind, task.SignInstanceWID)
			s.notify(opts.UserID, events.TopicTasks)
			return fail(store.StatusSuccess, msg)
		}
		return fail(store.StatusPending, msg)
	}
	point, perr := pickSmartDormPoint(state, account)
	if perr != nil {
		return fail(store.StatusFailed, perr.Error())
	}
	payload := map[string]any{
		"KQWZXX": point.Name,
		"JDZB":   strconv.FormatFloat(point.Long, 'f', 6, 64),
		"WDZB":   strconv.FormatFloat(point.Lat, 'f', 6, 64),
	}
	if state.NeedPhoto {
		// 这所学校的 DZ_SFXYPZ=1：必须先通过上传组件把自拍照片关联到
		// fileToken，再把同一个 token 作为 DZ_QDZP 随 addKqInfo 提交。
		photoAbs, _ := s.runPhoto(ctx, account)
		if photoAbs == "" {
			return fail(store.StatusFailed, "学校要求上传本人自拍照片后才能签到，请先在「照片」页添加照片")
		}
		photoBytes, rerr := os.ReadFile(photoAbs)
		if rerr != nil {
			return fail(store.StatusFailed, "读取签到照片失败："+rerr.Error())
		}
		token, terr := cpdaily.NewSmartDormFileToken()
		if terr != nil {
			return fail(store.StatusPending, "生成签到照片标识失败："+terr.Error())
		}
		fileName := "selfie" + strings.ToLower(filepath.Ext(photoAbs))
		if _, uerr := dc.SmartDormUploadPhoto(dctx, fileName, photoBytes, token); uerr != nil {
			return fail(store.StatusPending, "上传签到照片失败："+uerr.Error())
		}
		_ = s.db.UpdateAccountSession(ctx, account.ID, encodeCookies(dc.Cookies()), "authorized")
		payload["DZ_QDZP"] = token
	}
	code, msg, serr := dc.Submit(dctx, payload)
	_ = s.db.UpdateAccountSession(ctx, account.ID, encodeCookies(dc.Cookies()), "authorized")
	if serr != nil {
		return fail(store.StatusPending, "提交智慧学工查寝失败："+serr.Error())
	}
	if strings.TrimSpace(code) != "0" {
		msg = strings.TrimSpace(msg)
		if msg == "" {
			msg = "智慧学工返回 code=" + code
		}
		return fail(store.StatusFailed, msg)
	}
	// 以提交后的 getKqInfo.hasQd 为准，避免学校返回 code=0 但其实没签上。
	verified := false
	for i := 0; i < 3; i++ {
		if raw2, e := dc.Info(dctx); e == nil {
			if st2, e2 := cpdaily.ParseSmartDormInfo(raw2); e2 == nil && (st2.HasSigned || st2.IsNormal || st2.IsLate) {
				verified = true
				state = st2
				break
			}
		}
		time.Sleep(800 * time.Millisecond)
	}
	_ = s.db.UpdateAccountSession(ctx, account.ID, encodeCookies(dc.Cookies()), "authorized")
	if !verified {
		detail := marshalDetail(map[string]any{"smartDorm": true, "point": point.Name, "code": code, "msg": msg, "traceId": traceID, "verified": false})
		_ = s.db.UpdateLog(ctx, logID, store.StatusPending, "智慧学工返回成功，但回查尚未显示已签到", detail)
		return &RunOutcome{LogID: logID, Status: store.StatusPending, Task: task.TaskName,
			Message: "提交已返回成功，但回查还没有显示已签到", Hint: "稍后在任务页刷新「拉取今日任务」核对"}, nil
	}
	detail := marshalDetail(map[string]any{"smartDorm": true, "point": point.Name, "code": code, "msg": msg,
		"traceId": traceID, "verified": true, "signTime": state.SignTime})
	_ = s.db.UpdateLog(ctx, logID, store.StatusSuccess, "智慧学工查寝签到成功", detail)
	_ = s.db.MarkTaskDone(ctx, account.ID, task.Kind, task.SignInstanceWID)
	_, _ = s.SyncTasks(ctx, account.UserID, account.ID)
	s.notify(opts.UserID, events.TopicTasks, events.TopicAccounts)
	log.Printf("[smart-dorm] 账号 %d 签到成功 point=%s", account.ID, point.Name)
	return &RunOutcome{LogID: logID, Status: store.StatusSuccess, Message: "智慧学工查寝签到成功", Task: task.TaskName}, nil
}
