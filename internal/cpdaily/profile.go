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
	"strings"
	"time"
)

// ProfileInfo 是拿到学校业务票据后，从学校门户读到的学号/姓名/手机号。
//
// 扫码添加账号时用户只扫一次码，桌面上没有「学号」可填。这三个字段
// 都来自手机上已有登录态的学校门户：它既是换票的登录凭据，也是唯一
// 能确认「这次扫码的人是谁」的来源。
type ProfileInfo struct {
	UserAccount string
	UserName    string
	Mobile      string
	SchoolID    string
}

const profileUserAgent = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_0 like Mac OS X) " +
	"AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 cpdaily/9.8.8 wisedu/9.8.8"

// FetchProfileInfo 用 MOD_AUTH_CAS 业务票读取学校门户的用户资料。
//
// 这几个端点与今日校园 App 内资料页使用的是同一组：
//   - /portal/desktop/userDesktopInfo
//   - /personCenter/user/getUserInfo
//   - /personCenter/boundCellphone/cellphoneNumber
//
// 字段在不同学校可能包在 datas / data / desktopUserList 等任意一层里，
// 所以按 key 递归查找而不是固定 JSON 路径。userAccount 是学号：扫码添加
// 必须拿到它，拿不到就报错让用户回电脑端重试，绝不伪造一个学号。
func FetchProfileInfo(ctx context.Context, opts ClientOptions, host, casTicket string) (*ProfileInfo, error) {
	host = NormalizeHost(host)
	casTicket = strings.TrimSpace(casTicket)
	if host == "" || casTicket == "" {
		return nil, errors.New("缺少学校域名或登录票据")
	}
	ctx = WithFlow(ctx, FlowScanLogin)
	hc := HTTPClient(opts.Label, 20*time.Second,
		&http.Transport{TLSClientConfig: tlsConfigFor(opts.InsecureHosts)},
		nil,
	)
	info := &ProfileInfo{}
	var problems []string
	for _, path := range []string{
		"/portal/desktop/userDesktopInfo",
		"/personCenter/user/getUserInfo",
	} {
		raw, err := profilePost(ctx, hc, host, path, casTicket)
		if err != nil {
			problems = append(problems, path+": "+err.Error())
			continue
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			problems = append(problems, path+": 返回的不是 JSON")
			continue
		}
		if s := firstJSONString(v, "userAccount"); s != "" && info.UserAccount == "" {
			info.UserAccount = s
		}
		if s := firstJSONString(v, "userName"); s != "" && info.UserName == "" {
			info.UserName = s
		}
		if s := firstJSONString(v, "cellphoneNumber", "mobile"); s != "" && info.Mobile == "" {
			info.Mobile = s
		}
		if s := firstJSONString(v, "schoolId"); s != "" && info.SchoolID == "" {
			info.SchoolID = s
		}
	}
	if info.UserAccount == "" && info.UserName == "" {
		if len(problems) > 0 {
			return nil, fmt.Errorf("读取学校用户信息失败：%s", strings.Join(problems, "；"))
		}
		return nil, errors.New("学校已登录，但返回的用户信息里没有学号")
	}
	return info, nil
}

func profilePost(ctx context.Context, hc *http.Client, host, path, casTicket string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+host+path, strings.NewReader("{}"))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", profileUserAgent)
	req.Header.Set("Content-Type", "application/json;charset=UTF-8")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Origin", "https://"+host)
	req.Header.Set("Referer", "https://"+host+"/portal/index.html")
	req.Header.Set("Cookie", "MOD_AUTH_CAS="+casTicket)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, errors.New("响应为空")
	}
	return body, nil
}

// firstJSONString 在任意 JSON 结构里按 key 找第一个非空标量值。
// 先看当前对象自己的 key，再递归子对象/数组，避免被数组首项的无关字段抢走。
func firstJSONString(v any, keys ...string) string {
	switch x := v.(type) {
	case map[string]any:
		for _, key := range keys {
			if val, ok := x[key]; ok {
				if s := scalarText(val); s != "" {
					return s
				}
			}
		}
		for _, val := range x {
			if s := firstJSONString(val, keys...); s != "" {
				return s
			}
		}
	case []any:
		for _, val := range x {
			if s := firstJSONString(val, keys...); s != "" {
				return s
			}
		}
	}
	return ""
}

func scalarText(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strings.TrimSpace(fmt.Sprintf("%.0f", x))
	case json.Number:
		return strings.TrimSpace(x.String())
	}
	return ""
}
