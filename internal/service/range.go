// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"qjrxy/internal/cpdaily"
	"qjrxy/internal/events"
	"qjrxy/internal/store"
)

// SignRange 是服务端下发的签到范围。
type SignRange struct {
	TaskName        string  `json:"taskName"`
	SignInstanceWID string  `json:"signInstanceWid"`
	Lon             float64 `json:"lon"`
	Lat             float64 `json:"lat"`
	Radius          float64 `json:"radius"`
	Address         string  `json:"address"`
	BeginTime       string  `json:"beginTime"`
	EndTime         string  `json:"endTime"`
	// Applied 表示已写入账号
	Applied bool `json:"applied"`
	// Cached 表示当前没有今日任务，复用的是已保存位置或此前学校下发的签到点。
	Cached bool `json:"cached,omitempty"`
}

// FetchSignRange 从服务端的查寝任务详情里读取签到点坐标与半径。
//
// 不依赖用户手动选点：学校设置的中心点和半径就是最稳妥的值，
// 直接用它们提交不会出现"范围外"。
func (s *Service) FetchSignRange(ctx context.Context, userID, accountID int64) (*SignRange, error) {
	account, err := s.db.AccountByID(ctx, userID, accountID)
	if err != nil {
		return nil, err
	}
	if !account.HasCookie() {
		return nil, errors.New("账号尚未登录，请先登录")
	}
	// 智慧学工（如安徽粮食工程职业学院）的查寝数据在 getKqInfo，
	// 不走旧的 wec-counselor-attendance-apps；旧接口会回 404 HTML 登录页。
	if baseURL := cpdaily.SmartDormBaseURL(account.Host); baseURL != "" {
		rng, err := s.fetchSmartDormSignRange(ctx, account, baseURL)
		if err == nil {
			s.rememberSignRange(ctx, account.ID, rng)
		}
		return rng, err
	}

	client := s.clientFor(account)
	kinds := []cpdaily.TaskKind{cpdaily.KindAttendance}
	tasks, err := client.ListAllTasks(ctx, account.Host, kinds)
	if err != nil {
		return nil, fmt.Errorf("获取查寝任务失败：%w", err)
	}
	if len(tasks) == 0 {
		return s.fallbackSignRange(ctx, account)
	}

	// 优先选有签到点的任务
	var picked *cpdaily.Task
	var pickedDetail *cpdaily.TaskDetail
	for i := range tasks {
		t := tasks[i]
		detail, err := client.FetchDetail(ctx, account.Host, t.Kind, t)
		if err != nil {
			continue
		}
		if len(detail.SignPlaces) > 0 {
			picked = &t
			pickedDetail = detail
			break
		}
	}
	if picked == nil || pickedDetail == nil {
		return s.fallbackSignRange(ctx, account)
	}

	place := pickedDetail.SignPlaces[0]
	result := &SignRange{
		TaskName:        pickedDetail.TaskName,
		SignInstanceWID: pickedDetail.SignInstanceWID,
		Lon:             place.Longitude.Float(),
		Lat:             place.Latitude.Float(),
		Radius:          place.Radius.Float(),
		Address:         firstNonEmptyStr(place.Address, place.PlaceName),
		BeginTime:       picked.StartTime,
		EndTime:         picked.EndTime,
	}
	s.rememberSignRange(ctx, account.ID, result)
	return result, nil
}

// rememberSignRange 缓存学校最近一次下发的签到点，仅供之后“今日暂无任务”时复用。
// 缓存写失败不影响本次读取结果。
func (s *Service) rememberSignRange(ctx context.Context, accountID int64, rng *SignRange) {
	if rng == nil || !usableStoredPosition(rng.Lon, rng.Lat) {
		return
	}
	err := s.db.SaveSignRange(ctx, &store.SignRangeCache{
		AccountID: accountID, Lon: rng.Lon, Lat: rng.Lat, Radius: rng.Radius,
		Address: rng.Address, TaskName: rng.TaskName,
	})
	if err != nil {
		log.Printf("缓存学校签到点失败：account=%d err=%v", accountID, err)
	}
}

// fallbackSignRange 在没有当日查寝任务时，优先复用账号已保存的位置，
// 其次复用此前从学校任务读取并缓存的签到点。两者都没有时明确提示需要手动保存一次。
func (s *Service) fallbackSignRange(ctx context.Context, account *store.Account) (*SignRange, error) {
	if usableStoredPosition(account.Lon, account.Lat) {
		return &SignRange{
			TaskName: "账号已保存的签到位置",
			Lon:      account.Lon,
			Lat:      account.Lat,
			Address:  account.Address,
			Cached:   true,
		}, nil
	}
	cached, err := s.db.SignRangeByAccount(ctx, account.ID)
	if err == nil && cached != nil && usableStoredPosition(cached.Lon, cached.Lat) {
		name := strings.TrimSpace(cached.TaskName)
		if name == "" {
			name = "上次学校下发的签到点"
		}
		return &SignRange{
			TaskName: name,
			Lon:      cached.Lon,
			Lat:      cached.Lat,
			Radius:   cached.Radius,
			Address:  cached.Address,
			Cached:   true,
		}, nil
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return nil, errors.New("当前没有查寝任务，也没有可复用的历史位置；请手动填写并保存一次位置，之后无任务时也可直接复用")
}

func usableStoredPosition(lon, lat float64) bool {
	return lon != 0 && lat != 0 && lon >= -180 && lon <= 180 && lat >= -90 && lat <= 90
}

// fetchSmartDormSignRange 从智慧学工下发的打卡点里读取位置。
// 复用实际签到提交时相同的角色切换、状态解析和签到点选择逻辑。
func (s *Service) fetchSmartDormSignRange(ctx context.Context, account *store.Account, baseURL string) (*SignRange, error) {
	opts := s.opts
	opts.Label = accountLabel(account.ID)
	dctx := boundCtx(ctx, account.ID)
	client := cpdaily.NewSmartDormClient(opts, baseURL, decodeCookies(account.Cookies))
	raw, err := client.Info(dctx)
	if err != nil {
		if berr := client.BindRole(dctx); berr == nil {
			raw, err = client.Info(dctx)
		} else {
			err = fmt.Errorf("%w（重新选择角色失败：%v）", err, berr)
		}
	}
	if err != nil {
		if cpdaily.IsAuthExpired(err) {
			_ = s.db.UpdateAccountSession(ctx, account.ID, account.Cookies, "expired")
			return nil, errors.New("智慧学工登录状态已失效，请在账号页重新扫码获取登录态")
		}
		return nil, fmt.Errorf("拉取智慧学工查寝信息失败：%w", err)
	}
	state, err := cpdaily.ParseSmartDormInfo(raw)
	if err != nil {
		return nil, err
	}
	if err := s.db.UpdateAccountSession(ctx, account.ID, encodeCookies(client.Cookies()), "authorized"); err != nil {
		return nil, err
	}
	return smartDormSignRangeFromState(state, account)
}

// smartDormSignRangeFromState 把当前查寝状态和学校下发的打卡点映射成界面使用的范围。
func smartDormSignRangeFromState(state *cpdaily.SmartDormState, account *store.Account) (*SignRange, error) {
	if state == nil {
		return nil, errors.New("智慧学工没有下发可用查寝状态")
	}
	point, err := pickSmartDormPoint(state, account)
	if err != nil {
		return nil, err
	}
	task := smartDormTaskFromState(state)[0]
	return &SignRange{
		TaskName:        task.TaskName,
		SignInstanceWID: task.SignInstanceWID,
		Lon:             point.Long,
		Lat:             point.Lat,
		Radius:          point.Radius,
		Address:         point.Name,
		BeginTime:       task.StartTime,
		EndTime:         task.EndTime,
	}, nil
}

// ApplySignRange 把服务端签到点写入账号，完成自动定位。
func (s *Service) ApplySignRange(ctx context.Context, userID, accountID int64) (*store.Account, *SignRange, error) {
	rng, err := s.FetchSignRange(ctx, userID, accountID)
	if err != nil {
		return nil, nil, err
	}
	account, err := s.db.AccountByID(ctx, userID, accountID)
	if err != nil {
		return nil, nil, err
	}
	account.Lon = rng.Lon
	account.Lat = rng.Lat
	if rng.Address != "" {
		account.Address = rng.Address
	}
	if err := s.db.UpdateAccount(ctx, account); err != nil {
		return nil, nil, err
	}
	s.notify(userID, events.TopicAccounts)
	rng.Applied = true
	return account, rng, nil
}

func firstNonEmptyStr(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
