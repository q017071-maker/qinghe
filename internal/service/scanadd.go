// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"qjrxy/internal/cpdaily"
	"qjrxy/internal/events"
	"qjrxy/internal/secure"
	"qjrxy/internal/store"
)

// ScanAddStart 是电脑端「扫码添加账号」生成一次票据的结果。
//
// OAuth 参数按学校缓存在服务端，不在这份结果里；二维码页只拿到
// 票据可以读取的展示信息。
type ScanAddStart struct {
	Ticket     string
	ExpiresAt  time.Time
	SchoolName string
	Host       string
	OAuth      *cpdaily.ScanLoginOAuth
}

// scanAddTicket 是一次「扫码添加账号」的授权票据。
//
// 与已有账号的扫码登录票据分开：这里的账号还不存在，手机页提交的
// 学校票据先经过 FetchProfileInfo 解析出学号，再自动建档并完成登录。
type scanAddTicket struct {
	UserID     int64
	SchoolName string
	Host       string
	OAuth      cpdaily.ScanLoginOAuth
	ExpiresAt  time.Time
	Result     *ScanLoginResult
}

var (
	scanAddMu      sync.Mutex
	scanAddTickets = map[string]*scanAddTicket{}
)

// CreateScanAddTicket 生成一次扫码添加票据。
//
// 电脑端只选择学校；每校自己的 OAuth client_id 由学校门户的
// cpdailyLogin 端点解析（复用已有扫码登录的 ResolveScanLoginOAuth）。
// 生成前就验证学校域名和 OAuth 参数，避免用户扫码后才发现该校走不通。
func (s *Service) CreateScanAddTicket(ctx context.Context, userID int64, schoolName string) (*ScanAddStart, error) {
	schoolName = strings.TrimSpace(schoolName)
	if schoolName == "" {
		return nil, errors.New("请先选择或填写学校全称")
	}
	tenant, err := s.resolveTenantCached(ctx, schoolName)
	if err != nil {
		return nil, err
	}
	host := cpdaily.NormalizeHost(tenant.Host)
	if host == "" {
		return nil, errors.New("这条学校还没有学校域名，无法生成扫码添加二维码")
	}
	oauth, err := s.ResolveScanLoginOAuth(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("该校暂不支持扫码登录：%w", err)
	}
	if oauth == nil || oauth.ClientID == "" || oauth.RedirectURI == "" {
		return nil, errors.New("该校未返回扫码登录所需的授权参数")
	}
	ticket := secure.RandomID(24)
	expires := time.Now().Add(ticketTTL)
	scanAddMu.Lock()
	now := time.Now()
	for id, t := range scanAddTickets {
		if now.After(t.ExpiresAt) {
			delete(scanAddTickets, id)
		}
	}
	scanAddTickets[ticket] = &scanAddTicket{
		UserID: userID, SchoolName: tenant.Name, Host: host,
		OAuth: *oauth, ExpiresAt: expires,
	}
	scanAddMu.Unlock()
	return &ScanAddStart{
		Ticket: ticket, ExpiresAt: expires,
		SchoolName: tenant.Name, Host: host, OAuth: oauth,
	}, nil
}

// ScanAddTicketInfo 返回手机扫码确认页需要的信息。
// 票据本身即授权，不返回任何已有账号的 cookie 或密码。
func (s *Service) ScanAddTicketInfo(ticket string) (schoolName, host string, oauth *cpdaily.ScanLoginOAuth, expires time.Time, err error) {
	scanAddMu.Lock()
	defer scanAddMu.Unlock()
	t, ok := scanAddTickets[ticket]
	if !ok {
		return "", "", nil, time.Time{}, errors.New("扫码票据无效，请在电脑端重新生成二维码")
	}
	if time.Now().After(t.ExpiresAt) {
		delete(scanAddTickets, ticket)
		return "", "", nil, time.Time{}, errors.New("二维码已过期，请在电脑端重新生成")
	}
	o := t.OAuth
	return t.SchoolName, t.Host, &o, t.ExpiresAt, nil
}

// SubmitScanAdd 由手机扫码确认页提交学校票据与设备指纹。
//
// 字段校验与已有账号的扫码登录保持同一口径：票据只用于「证明这次
// 授权发生在刚扫的这张二维码上」，真正换出学号与学校会话在轮询命中时
// 由服务端完成。
func (s *Service) SubmitScanAdd(ticket string, result ScanLoginResult) error {
	result.Ticket = strings.TrimSpace(result.Ticket)
	result.TGC = strings.TrimSpace(result.TGC)
	result.CookieToken = strings.TrimSpace(result.CookieToken)
	result.AppUserID = strings.TrimSpace(result.AppUserID)
	result.Host = cpdaily.NormalizeHost(result.Host)

	scanAddMu.Lock()
	defer scanAddMu.Unlock()
	t, ok := scanAddTickets[ticket]
	if !ok {
		return errors.New("扫码票据无效，请在电脑端重新生成二维码")
	}
	if time.Now().After(t.ExpiresAt) {
		delete(scanAddTickets, ticket)
		return errors.New("二维码已过期，请在电脑端重新生成")
	}
	if result.Ticket == "" && result.CookieToken == "" {
		return errors.New("没有拿到学校的登录票据，请确认手机上的今日校园已登录")
	}
	if result.CookieToken != "" {
		if len(result.CookieToken) > 4096 {
			return errors.New("今日校园账号凭据过长，疑似异常")
		}
		for _, r := range result.CookieToken {
			if r <= 0x20 || r == 0x7f {
				return errors.New("今日校园账号凭据格式异常")
			}
		}
	}
	if len(result.Ticket) > 2048 {
		return errors.New("登录票据过长，疑似异常")
	}
	for _, r := range result.Ticket {
		if r <= 0x20 || r == 0x7f {
			return errors.New("登录票据格式异常")
		}
	}
	if len(result.TGC) > 2048 {
		return errors.New("CAS 票据过长，疑似异常")
	}
	for _, r := range result.TGC {
		if r <= 0x20 || r == 0x7f {
			return errors.New("CAS 票据格式异常")
		}
	}
	result.Device.DeviceID = strings.TrimSpace(result.Device.DeviceID)
	if result.Device.DeviceID != "" {
		if len(result.Device.DeviceID) < 8 || len(result.Device.DeviceID) > 128 {
			return errors.New("设备 ID 长度需在 8-128 之间")
		}
		for _, r := range result.Device.DeviceID {
			if r <= 0x20 || r == 0x7f {
				return errors.New("设备 ID 不能包含空白或控制字符")
			}
		}
	}
	if len(result.Device.UserAgent) > 512 {
		return errors.New("User-Agent 过长（最多 512 字符）")
	}
	result.Device.CollectedAt = time.Now().Format(time.RFC3339)
	result.Device.Platform = normalizePlatform(result.Device.SystemName)

	// 学校与域名只认生成票据时锁定的值，防止别的学校票据串入。
	result.Host = t.Host
	result.School = t.SchoolName
	t.Result = &result
	return nil
}

// PollScanAdd 供电脑端轮询。拿到手机提交的结果后，在这里完成：
// 读取学校用户资料 → 解析学号 → 自动建档 → 换出学校会话并保存设备指纹。
//
// 返回 pending=true 表示手机还没提交；account 非空表示一次扫码已完整成功。
func (s *Service) PollScanAdd(ctx context.Context, userID int64, ticket string) (pending bool, account *store.Account, err error) {
	scanAddMu.Lock()
	t, ok := scanAddTickets[ticket]
	if !ok {
		scanAddMu.Unlock()
		return false, nil, errors.New("扫码票据无效，请重新生成二维码")
	}
	if t.UserID != userID {
		scanAddMu.Unlock()
		return false, nil, errors.New("票据不属于当前用户，请重新生成二维码")
	}
	if time.Now().After(t.ExpiresAt) {
		delete(scanAddTickets, ticket)
		scanAddMu.Unlock()
		return false, nil, errors.New("二维码已过期，请重新生成")
	}
	if t.Result == nil {
		scanAddMu.Unlock()
		return true, nil, nil
	}
	// 消费票据，避免两个并发轮询同时建档。
	result := *t.Result
	delete(scanAddTickets, ticket)
	scanAddMu.Unlock()

	account, err = s.completeScanAdd(ctx, userID, t, &result)
	return false, account, err
}

func (s *Service) completeScanAdd(ctx context.Context, userID int64, t *scanAddTicket, result *ScanLoginResult) (*store.Account, error) {
	// 学校业务票只用来读资料和换会话；在手机页已提交的字段基础上
	// 重新锁死 host/school，避免前端伪造。
	result.Host = t.Host
	result.School = t.SchoolName

	// 安徽粮食工程职业学院等使用智慧学工“智能查寝”的学校必须在消费
	// cookieToken 之前转入新系统换票；旧辅导猫的 OAuth 虽然也能换到
	// MOD_AUTH_CAS，但对 stu.ahly.edu.cn 完全无效，而且 cookieToken
	// 是一次性的，先走旧流程会把这次扫码机会白白消耗掉。
	if base := cpdaily.SmartDormBaseURL(t.Host); base != "" && strings.TrimSpace(result.Ticket) == "" {
		return s.completeSmartDormScanAdd(ctx, userID, t, result, base)
	}

	// 今日校园安卓 9.9.28 的 MAMPHTTP 不再把 Set-Cookie 回给 JS。
	// 手机页改为把 setCookieByToken 拿到的 cookieToken 交回服务端；
	// 这里用同一套学校 OAuth 参数完成 authorize 与换票，拿到学校 cookie。
	if result.Ticket == "" && result.CookieToken != "" {
		ex, err := cpdaily.ExchangeCookieToken(ctx, s.opts, t.Host,
			t.OAuth.ClientID, t.OAuth.RedirectURI, t.OAuth.State,
			result.CookieToken, result.Device.UserAgent)
		if err != nil {
			return nil, fmt.Errorf("今日校园账号授权成功，但学校换票失败：%w", err)
		}
		result.Ticket = ex.Ticket
		if result.TGC == "" {
			result.TGC = ex.TGC
		}
	}
	if result.Ticket == "" {
		return nil, errors.New("没有取得学校登录票据，请回电脑端刷新二维码后重试")
	}

	profile, err := cpdaily.FetchProfileInfo(ctx, s.opts, t.Host, result.Ticket)
	if err != nil {
		return nil, fmt.Errorf("扫码登录成功，但自动读取学号失败，请重试：%w", err)
	}
	username := strings.TrimSpace(profile.UserAccount)
	if username == "" {
		return nil, errors.New("学校已登录，但未返回学号（userAccount），请在电脑端用「扫码登录」补全后再试")
	}
	alias := strings.TrimSpace(profile.UserName)
	if alias == "" {
		alias = username
	}

	// 同一学校同一学号已存在时，不新建第二条，也不覆盖原来的备注名：
	// 只给它补上本次扫码换出的登录态、TGC 和设备指纹。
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

	// 复用「扫码获取登录态」的落库路径：验证票据、落 cookies、存 TGC、
	// 写 AppUserID、应用设备指纹。这里的临时登录票据只活在本进程内，
	// 不会暴露给前端。
	tmp := "add-" + secure.RandomID(20)
	scanLoginMu.Lock()
	scanLoginTickets[tmp] = ScanLoginTicket{
		UserID: userID, AccountID: account.ID,
		ExpiresAt: time.Now().Add(2 * time.Minute), Result: result,
	}
	scanLoginMu.Unlock()
	got, err := s.CollectScanLogin(ctx, userID, tmp)
	if err != nil {
		// 临时票据失败时删掉，避免留垃圾；账号若已创建则保留，
		// 用户可以在账号页用「扫码登录」重试。
		scanLoginMu.Lock()
		delete(scanLoginTickets, tmp)
		scanLoginMu.Unlock()
		return nil, err
	}
	// 学校姓名作为备注只是新建时的默认值；已有账号不修改备注。
	return got, nil
}
