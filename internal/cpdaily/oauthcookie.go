// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package cpdaily

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// CookieExchange 是用今日校园 App 的 cookieToken 换到的学校登录态。
type CookieExchange struct {
	Ticket   string
	TGC      string
	FinalURL string
}

// ExchangeCookieToken 用 App 内 setCookieByToken 返回的 cookieToken，
// 在服务端走完学校的 OAuth authorize 重定向链并收下学校 cookie。
//
// 旧版扫码页把 cookie_token 交给 MAMPHTTP 的 authorize，再从响应的
// Set-Cookie 里读 MOD_AUTH_CAS。安卓今日校园 9.9.28 起 MAMPHTTP 的返回值
// 只带 url、不再暴露 Set-Cookie，但 App 原生 cookie 容器其实已经登录。
// cookieToken 本身是官方账号凭据，服务器拿它和学校专属 OAuth 参数重放一次
// authorize，再用带 cookie jar 的 HTTP 客户端跟随重定向即可拿到
// MOD_AUTH_CAS / CASTGC。
func ExchangeCookieToken(ctx context.Context, opts ClientOptions, host, clientID, redirectURI, state, cookieToken, userAgent string) (*CookieExchange, error) {
	host = NormalizeHost(host)
	cookieToken = strings.TrimSpace(cookieToken)
	if host == "" || clientID == "" || redirectURI == "" || cookieToken == "" {
		return nil, errors.New("缺少学校 OAuth 参数或今日校园账号凭据")
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = scanLoginUserAgent
	}
	ctx = WithFlow(ctx, FlowScanLogin)
	jar, _ := cookiejar.New(nil)
	hc := HTTPClient(opts.Label, 45*time.Second,
		&http.Transport{TLSClientConfig: tlsConfigFor(opts.InsecureHosts)}, nil)
	hc.Jar = jar

	u := url.URL{Scheme: "https", Host: "api.campushoy.com", Path: "/connect/oauth2/authorize"}
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("state", state)
	q.Set("cookie_token", cookieToken)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")

	resp, err := hc.Do(req)
	if err != nil {
		// url.Error 会带完整请求 URL（含 cookie_token），不能直接回显到页面日志。
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err
		}
		msg := strings.ReplaceAll(err.Error(), cookieToken, "[redacted]")
		return nil, fmt.Errorf("请求今日校园 OAuth 失败：%s", msg)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	resp.Body.Close()
	final := safeEndpoint(resp.Request.URL.String())
	if strings.Contains(string(body), "error/500") {
		return nil, fmt.Errorf("学校拒绝了本次 OAuth 授权（到达 %s）", final)
	}

	ticket, tgc := jarCookies(jar, host)
	names := cookieNames(jar, host)
	log.Printf("[scan-add oauth] host=%s final=%s status=%d ticket=%t tgc=%t cookies=%v",
		host, final, resp.StatusCode, ticket != "", tgc != "", names)

	// 有些学校只在业务入口的 302 上补发 MOD_AUTH_CAS；用已经装好 TGC /
	// 学校会话的同一个 jar 再走一轮原有换票入口，不能丢失已建立的会话。
	if ticket == "" {
		attempts := []string{
			"https://" + host + "/iap/login?service=" + url.QueryEscape("https://"+host+"/portal/login"),
			"https://" + host + "/wec-counselor-attendance-apps/student/attendance/getStuAttendacesInOneDay",
			"https://" + host + "/wec-counselor-sign-apps/stu/sign/getStuSignInfosInOneDay",
			"https://" + host + "/wec-counselor-collector-apps/stu/collector/queryCollectorProcessingList",
			"https://" + host + "/portal/index.html",
		}
		for i, target := range attempts {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
			if err != nil {
				continue
			}
			req.Header.Set("User-Agent", userAgent)
			req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
			r, err := hc.Do(req)
			if err != nil {
				log.Printf("[scan-add oauth] harvest[%d] error=%v", i, err)
				continue
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 256<<10))
			r.Body.Close()
			ticket, tgc = jarCookies(jar, host)
			if ticket != "" {
				log.Printf("[scan-add oauth] harvest[%d] ok final=%s cookies=%v", i, safeEndpoint(r.Request.URL.String()), cookieNames(jar, host))
				break
			}
		}
	}
	if ticket == "" {
		if len(names) == 0 {
			return nil, fmt.Errorf("今日校园授权完成并已到达 %s，但没有拿到任何学校 cookie", final)
		}
		return nil, fmt.Errorf("今日校园授权完成并已到达 %s，但学校 cookie 里没有 MOD_AUTH_CAS（已有 %s）", final, strings.Join(names, ","))
	}
	return &CookieExchange{Ticket: ticket, TGC: tgc, FinalURL: final}, nil
}

func cookieURL(host string) *url.URL {
	return &url.URL{Scheme: "https", Host: host, Path: "/"}
}

func jarCookies(jar http.CookieJar, host string) (ticket, tgc string) {
	for _, c := range jar.Cookies(cookieURL(host)) {
		switch c.Name {
		case "MOD_AUTH_CAS":
			ticket = c.Value
		case "CASTGC":
			tgc = c.Value
		}
	}
	return ticket, tgc
}

func cookieNames(jar http.CookieJar, host string) []string {
	var out []string
	for _, c := range jar.Cookies(cookieURL(host)) {
		out = append(out, c.Name)
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

func safeEndpoint(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "(未知地址)"
	}
	return u.Scheme + "://" + u.Host + u.Path
}
