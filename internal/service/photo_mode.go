package service

import (
	"context"
	"encoding/json"
	"qjrxy/internal/cpdaily"
	"qjrxy/internal/store"
	"time"
)

func photoMode(raw json.RawMessage) string {
	var data struct {
		Photo json.RawMessage `json:"isPhoto"`
	}
	if json.Unmarshal(raw, &data) != nil {
		return "unknown"
	}
	switch string(data.Photo) {
	case "0", `"0"`, "false":
		return "location"
	case "1", `"1"`, "true":
		return "photo"
	}
	return "unknown"
}

// Only resolve details for the account being viewed, never during a dashboard poll.
func (s *Service) AttendanceModes(ctx context.Context, uid, aid int64, tasks []store.Task) map[int64]string {
	modes := map[int64]string{}
	if aid <= 0 {
		return modes
	}
	a, err := s.db.AccountByID(ctx, uid, aid)
	if err != nil || !a.HasCookie() {
		return modes
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	// 智慧学工“智能查寝”的日程不是辅导猫任务，旧 FetchDetail 查不到
	// isPhoto，会返回一条空 photoMode。前端会因此把它归到“暂未确认照片
	// 要求”的未知区，查寝列表显示 0 条——即使任务其实已经拉到并已签到。
	// 新系统的照片要求直接由 getKqInfo 的 CONFIG_INFO.DZ_SFXYPZ 决定。
	if base := cpdaily.SmartDormBaseURL(a.Host); base != "" {
		opts := s.opts
		opts.Label = accountLabel(a.ID)
		dctx := boundCtx(ctx, a.ID)
		sc := cpdaily.NewSmartDormClient(opts, base, decodeCookies(a.Cookies))
		raw, ierr := sc.Info(dctx)
		if ierr != nil {
			if berr := sc.BindRole(dctx); berr == nil {
				raw, ierr = sc.Info(dctx)
			}
		}
		mode := "unknown"
		if ierr == nil {
			if st, perr := cpdaily.ParseSmartDormInfo(raw); perr == nil {
				if st.NeedPhoto {
					mode = "photo"
				} else {
					mode = "location"
				}
			}
		}
		for _, t := range tasks {
			if t.AccountID == aid && t.Kind == "attendance" {
				modes[t.ID] = mode
			}
		}
		return modes
	}
	c := s.clientFor(a)
	for _, t := range tasks {
		if t.AccountID != aid || t.Kind != "attendance" || ctx.Err() != nil {
			continue
		}
		d, err := c.FetchDetail(ctx, a.Host, cpdaily.KindAttendance, cpdaily.Task{SignWID: t.SignWID, SignInstanceWID: t.SignInstanceWID})
		if err == nil && d != nil {
			modes[t.ID] = photoMode(d.Raw)
		}
	}
	return modes
}
