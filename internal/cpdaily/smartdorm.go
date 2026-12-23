// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors

package cpdaily

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// 智慧学工（金智教育）的“智能查寝”使用的是 xsfw/sys/swmzncqapp 这一套
// 完全不同的接口与登录方式，不是旧的 wec-counselor-attendance-apps。
//
// 当前已确认的学校：安徽粮食工程职业学院。它的新系统在 stu.ahly.edu.cn，
// 首页会经今日校园 OAuth（api.campushoy.com）授权后种下 stu 域的会话。
// 其他学校若启用同类智慧学工系统，可以在这里继续登记 host -> 学工域名。
var smartDormBases = map[string]string{
	"ahly.campusphere.net": "https://stu.ahly.edu.cn",
}

// SmartDormBaseURL 返回该校“智慧学工·智能查寝”的站点根地址；
// 没有启用该系统的学校返回空字符串。
func SmartDormBaseURL(host string) string {
	return smartDormBases[NormalizeHost(host)]
}

const (
	smartDormEntryPath = "/xsfw/sys/swmzncqapp/kqController/getKqInfo.do"
)

// ExchangeSmartDormCookieToken 用今日校园 App 的 cookieToken 换取新智慧学工的会话。
//
// 流程：GET 业务入口 → 302 到 api.campushoy.com/connect/oauth2/authorize
// （client_id 是该校智慧学工专属的）→ 带上 cookie_token 再走一遍 OAuth →
// 回调到 stu.ahly.edu.cn 并设置该域自己的会话 cookie。手机仍只需要把
// setCookieByToken 的 cookieToken 交回来，不需要密码。
func ExchangeSmartDormCookieToken(ctx context.Context, opts ClientOptions, baseURL, cookieToken, userAgent string) (map[string]string, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	cookieToken = strings.TrimSpace(cookieToken)
	if baseURL == "" || cookieToken == "" {
		return nil, errors.New("缺少智慧学工地址或今日校园账号凭据")
	}
	if strings.TrimSpace(userAgent) == "" {
		userAgent = scanLoginUserAgent
	}
	ctx = WithFlow(ctx, FlowScanLogin)
	jar, _ := cookiejar.New(nil)
	tr := &http.Transport{TLSClientConfig: tlsConfigFor(opts.InsecureHosts)}
	entry := baseURL + smartDormEntryPath

	// 第一跳只看 Location；不能让客户端自行跟随，否则会跑到/authTransit 的 JS 页面。
	first := HTTPClient(opts.Label, 45*time.Second, tr,
		func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse })
	first.Jar = jar
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, entry, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	resp, err := first.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求智慧学工入口失败：%w", err)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 256<<10))
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound {
		return nil, fmt.Errorf("智慧学工入口返回 HTTP %d", resp.StatusCode)
	}
	loc := resp.Header.Get("Location")
	oauthURL, err := url.Parse(loc)
	if err != nil {
		return nil, errors.New("智慧学工返回的授权地址无法解析")
	}
	q := oauthURL.Query()
	if !strings.Contains(oauthURL.Host, "campushoy.com") || q.Get("client_id") == "" || q.Get("redirect_uri") == "" {
		return nil, errors.New("智慧学工没有返回今日校园授权参数")
	}
	q.Set("cookie_token", cookieToken)
	oauthURL.RawQuery = q.Encode()

	// 这一跳开始要跟完整条 OAuth 重定向链并保留 cookie jar。
	follow := HTTPClient(opts.Label, 45*time.Second, tr, nil)
	follow.Jar = jar
	req2, err := http.NewRequestWithContext(ctx, http.MethodGet, oauthURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req2.Header.Set("User-Agent", userAgent)
	req2.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	resp2, err := follow.Do(req2)
	if err != nil {
		msg := strings.ReplaceAll(err.Error(), cookieToken, "[redacted]")
		return nil, fmt.Errorf("智慧学工授权失败：%s", msg)
	}
	body, _ := io.ReadAll(io.LimitReader(resp2.Body, 512<<10))
	resp2.Body.Close()
	final := safeEndpoint(resp2.Request.URL.String())
	if strings.Contains(string(body), "error/500") {
		return nil, fmt.Errorf("智慧学工拒绝了本次今日校园授权（到达 %s）", final)
	}

	// 只取新系统域下、业务路径能看到的 cookie；账号里原来旧门户的
	// MOD_AUTH_CAS 对新系统无效，整体替换为这一组。
	baseU, _ := url.Parse(baseURL)
	cookieURL := &url.URL{Scheme: "https", Host: baseU.Host, Path: "/xsfw/sys/swmzncqapp/kqController/getKqInfo.do"}
	out := map[string]string{}
	for _, ck := range jar.Cookies(cookieURL) {
		out[ck.Name] = ck.Value
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("今日校园授权完成并已到达 %s，但智慧学工没有下发登录 cookie", final)
	}
	return out, nil
}

// SmartDormClient 是“智慧学工·智能查寝”的业务客户端。它沿用 Client 的
// cookie 容器来接收 set-cookie（setAppRole 会重发带角色的 _WEU）。
type SmartDormClient struct {
	baseURL string
	c       *Client
}

// NewSmartDormClient 用已换到的 cookie 创建业务客户端。
func NewSmartDormClient(opts ClientOptions, baseURL string, cookies map[string]string) *SmartDormClient {
	return &SmartDormClient{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		c:       NewClient(opts, cookies),
	}
}

// Cookies 返回随本次请求更新后的完整 cookie 快照。
func (s *SmartDormClient) Cookies() map[string]string { return s.c.Cookies() }

// post 发送 data=<urlencoded JSON> 请求。
//
// 公共接口（swpubapp）必须用 application/x-www-form-urlencoded；
// 查寝业务接口在较新的部署上用 text/plain 才认。业务接口先按新版发；
// 如果 400/403 也会回退到旧版的 form 编码再试一次（老部署需要）。
func (s *SmartDormClient) post(ctx context.Context, path, data string, public bool) ([]byte, error) {
	ctx = WithFlow(ctx, FlowScanLogin)
	body := "data=" + url.QueryEscape(data)
	headers := map[string]string{
		"Accept": "application/json, text/plain, */*",
	}
	if !public {
		// 业务接口带业务 Origin；swpubapp 的公共接口反而不能带。
		headers["Origin"] = s.baseURL
		headers["Referer"] = s.baseURL + "/xsfw/sys/swmzncqapp/*default/index.do"
	}
	try := func(contentType string) (int, []byte, error) {
		h := make(map[string]string, len(headers)+1)
		for k, v := range headers {
			h[k] = v
		}
		h["Content-Type"] = contentType
		resp, err := s.c.do(ctx, http.MethodPost, s.baseURL+path, h, strings.NewReader(body))
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		if rerr != nil {
			return resp.StatusCode, nil, rerr
		}
		return resp.StatusCode, raw, nil
	}
	contentType := "text/plain;charset=UTF-8"
	if public {
		contentType = "application/x-www-form-urlencoded; charset=UTF-8"
	}
	status, raw, err := try(contentType)
	if err == nil && status >= 400 && !public && (status == http.StatusBadRequest || status == http.StatusForbidden) {
		// 老版 swmzncqapp 接受的是表单编码；两种都试，避免学校小版本差异。
		status, raw, err = try("application/x-www-form-urlencoded; charset=UTF-8")
	}
	if err != nil {
		return nil, err
	}
	if status >= 300 {
		return nil, &APIError{Code: fmt.Sprintf("%d", status),
			Message: fmt.Sprintf("智慧学工接口 HTTP %d：%s", status, truncate(string(raw), 160))}
	}
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return nil, &APIError{Code: "401", Message: "智慧学工返回的不是 JSON，可能需要重新登录"}
	}
	return raw, nil
}

func smartDormResult(raw []byte) (code, message string) {
	var root struct {
		Code    jsonRawString `json:"code"`
		Message string        `json:"msg"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return "", ""
	}
	return string(root.Code), root.Message
}

// jsonRawString 兼容 code 既可能是数字也可能是字符串。
type jsonRawString string

func (v *jsonRawString) UnmarshalJSON(b []byte) error {
	s := strings.Trim(strings.TrimSpace(string(b)), `"`)
	if s == "null" {
		s = ""
	}
	*v = jsonRawString(s)
	return nil
}

// BindRole 完成官方前端的启动顺序：getUserRoles → setAppRole → getMenuInfo。
//
// 新部署的智慧学工在打开首页后，业务接口（包括 getKqInfo）还要等
// setAppRole 重发带角色的 _WEU 才能用；少了这一步，getKqInfo 会返回 403
// 的金智异常页，看起来很像“登录过期”。
func (s *SmartDormClient) BindRole(ctx context.Context) error {
	const base = "/xsfw/sys/swpubapp/NewMobileAPIController/"
	raw, err := s.post(ctx, base+"getUserRoles.do", `{"APPID":"5405362541914944"}`, true)
	if err != nil {
		return fmt.Errorf("读取智慧学工角色失败：%w", err)
	}
	if code, msg := smartDormResult(raw); code != "" && code != "0" {
		return fmt.Errorf("读取智慧学工角色失败（code=%s %s）", code, msg)
	}
	var rolesRoot struct {
		Data []struct {
			RoleID   string `json:"ROLEID"`
			RoleName string `json:"ROLENAME"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &rolesRoot); err != nil || len(rolesRoot.Data) == 0 {
		return errors.New("当前账号没有查寝角色，请联系学校或宿管老师授权")
	}
	roleID := strings.TrimSpace(rolesRoot.Data[0].RoleID)
	for _, role := range rolesRoot.Data {
		if strings.TrimSpace(role.RoleName) == "学生组" {
			roleID = strings.TrimSpace(role.RoleID)
			break
		}
	}
	if roleID == "" {
		return errors.New("当前账号没有可用的查寝角色")
	}
	raw, err = s.post(ctx, base+"setAppRole.do",
		fmt.Sprintf(`{"APPID":"5405362541914944","APPNAME":"swmzncqapp","ROLEID":%q}`, roleID), true)
	if err != nil {
		return fmt.Errorf("绑定智慧学工查寝角色失败：%w", err)
	}
	if code, msg := smartDormResult(raw); code != "" && code != "0" {
		return fmt.Errorf("绑定智慧学工查寝角色失败（code=%s %s）", code, msg)
	}
	// 与官方前端对齐：菜单请求不参与判断，但可能顺带更新会话 cookie。
	_, _ = s.post(ctx, base+"getMenuInfo.do", `{"APPNAME":"swmzncqapp"}`, true)
	return nil
}

// Info 读取当日查寝状态，返回接口原始 JSON。
func (s *SmartDormClient) Info(ctx context.Context) ([]byte, error) {
	raw, err := s.post(ctx, smartDormEntryPath, `{}`, false)
	if err != nil {
		return nil, err
	}
	if code, msg := smartDormResult(raw); code != "" && code != "0" {
		return raw, fmt.Errorf("智慧学工返回错误（code=%s %s）", code, msg)
	}
	return raw, nil
}

// Submit 提交一次智能查寝签到。返回值是 (业务 code, message)。
// 注意：真实成功仍应以提交后的 getKqInfo.hasQd 为准。
func (s *SmartDormClient) Submit(ctx context.Context, payload map[string]any) (string, string, error) {
	buf, err := json.Marshal(payload)
	if err != nil {
		return "", "", err
	}
	raw, err := s.post(ctx, "/xsfw/sys/swmzncqapp/kqController/addKqInfo.do", string(buf), false)
	if err != nil {
		return "", "", err
	}
	code, msg := smartDormResult(raw)
	return code, msg, nil
}

// SmartDormFetch 在拿到初始 cookie 后选好角色并读取一次 getKqInfo。
// 返回的是 setAppRole 重新下发 _WEU 之后的 cookie，必须保存这一份。
func SmartDormFetch(ctx context.Context, opts ClientOptions, baseURL string, cookies map[string]string) (map[string]string, *SmartDormState, error) {
	c := NewSmartDormClient(opts, baseURL, cookies)
	if err := c.BindRole(ctx); err != nil {
		return nil, nil, err
	}
	raw, err := c.Info(ctx)
	if err != nil {
		return nil, nil, err
	}
	state, err := ParseSmartDormInfo(raw)
	if err != nil {
		return nil, nil, err
	}
	log.Printf("[smart-dorm] getKqInfo ok bytes=%d dorm=%q hasQd=%v inTime=%v points=%d",
		len(raw), state.Dorm, state.HasSigned, state.InTime, len(state.Points))
	return c.Cookies(), state, nil
}

// SmartDormProbe 在换票成功后验证新会话确实可用。
func SmartDormProbe(ctx context.Context, opts ClientOptions, baseURL string, cookies map[string]string) (map[string]string, error) {
	out, _, err := SmartDormFetch(ctx, opts, baseURL, cookies)
	return out, err
}

// SmartDormPoint 是智慧学工下发的查寝打卡点。
type SmartDormPoint struct {
	Name   string
	Code   string
	Long   float64
	Lat    float64
	Radius float64
}

// SmartDormState 是 getKqInfo 返回的当日查寝状态（只取本项目用到的字段）。
type SmartDormState struct {
	InDate      bool
	InTime      bool
	Date        string // KQRQ，形如 2026-12-23
	StartClock  string // CQKSSJ
	EndClock    string // CQJSSJ
	HasSigned   bool
	SignTime    string
	IsLeave     bool
	IsInList    bool
	IsNormal    bool // IS_ZCGS：已正常归宿
	IsLate      bool // IS_WG：晚归
	IsNotInDorm bool // IS_CMDB（部分部署命名）
	NeedPhoto   bool // CONFIG_INFO.DZ_SFXYPZ == "1"
	Dorm        string
	StudentNo   string
	Name        string
	Points      []SmartDormPoint
	RawData     map[string]json.RawMessage
	RawConfig   map[string]json.RawMessage
}

func smartLowerMap(m map[string]json.RawMessage) map[string]json.RawMessage {
	out := make(map[string]json.RawMessage, len(m))
	for k, v := range m {
		out[strings.ToLower(strings.TrimSpace(k))] = v
	}
	return out
}

func smartAnyString(m map[string]json.RawMessage, keys ...string) string {
	for _, k := range keys {
		raw, ok := m[strings.ToLower(k)]
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) == nil && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
		var n json.Number
		if json.Unmarshal(raw, &n) == nil && strings.TrimSpace(n.String()) != "" && string(n) != "null" {
			return strings.TrimSpace(n.String())
		}
	}
	return ""
}

func smartAnyBool(m map[string]json.RawMessage, keys ...string) bool {
	for _, k := range keys {
		raw, ok := m[strings.ToLower(k)]
		if !ok {
			continue
		}
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			return b
		}
		var n json.Number
		if json.Unmarshal(raw, &n) == nil {
			return n.String() != "0" && n.String() != ""
		}
		var s string
		if json.Unmarshal(raw, &s) == nil {
			v := strings.ToLower(strings.TrimSpace(s))
			return v == "true" || v == "1" || v == "yes"
		}
	}
	return false
}

// ParseSmartDormInfo 解析 getKqInfo 的原始响应。
func ParseSmartDormInfo(raw []byte) (*SmartDormState, error) {
	var root struct {
		Code jsonRawString              `json:"code"`
		Msg  string                     `json:"msg"`
		Data map[string]json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, fmt.Errorf("解析智慧学工查寝信息失败：%w", err)
	}
	if string(root.Code) != "" && string(root.Code) != "0" {
		return nil, &APIError{Code: string(root.Code), Message: root.Msg}
	}
	data := smartLowerMap(root.Data)
	cfg := map[string]json.RawMessage{}
	if r, ok := data["config_info"]; ok {
		_ = json.Unmarshal(r, &cfg)
	}
	cfg = smartLowerMap(cfg)
	qd := map[string]json.RawMessage{}
	if r, ok := data["qd_info"]; ok {
		_ = json.Unmarshal(r, &qd)
	}
	qd = smartLowerMap(qd)
	ssl := map[string]json.RawMessage{}
	if r, ok := data["ssl_info"]; ok {
		_ = json.Unmarshal(r, &ssl)
	}
	ssl = smartLowerMap(ssl)
	isInList := true
	if _, has := data["is_cqmd"]; has {
		isInList = smartAnyBool(data, "IS_CQMD")
	}
	state := &SmartDormState{
		InDate:      smartAnyBool(cfg, "IN_DATE"),
		InTime:      smartAnyBool(cfg, "IN_TIME", "IN_CQ_TIME"),
		Date:        smartAnyString(cfg, "KQRQ"),
		StartClock:  smartAnyString(cfg, "CQKSSJ"),
		EndClock:    smartAnyString(cfg, "CQJSSJ"),
		HasSigned:   smartAnyBool(qd, "hasQd", "HASQD", "HAS_QD"),
		SignTime:    smartAnyString(qd, "QDSJ", "QSSJ"),
		IsLeave:     smartAnyBool(data, "IS_QJ"),
		IsInList:    isInList,
		IsNormal:    smartAnyBool(qd, "IS_ZCGS"),
		IsLate:      smartAnyBool(qd, "IS_WG"),
		IsNotInDorm: smartAnyBool(qd, "IS_CMDB"),
		NeedPhoto:   smartAnyString(cfg, "DZ_SFXYPZ") == "1",
		Dorm:        smartAnyString(ssl, "SSLDM_DISPLAY", "SSLMC", "SSLDM"),
		StudentNo:   smartAnyString(ssl, "XSBH"),
		Name:        smartAnyString(ssl, "XM"),
		RawData:     root.Data,
		RawConfig:   cfg,
	}
	if r, ok := data["dd_list"]; ok {
		var list []map[string]json.RawMessage
		if json.Unmarshal(r, &list) == nil {
			for _, item := range list {
				m := smartLowerMap(item)
				var p SmartDormPoint
				p.Name = smartAnyString(m, "QDDD")
				p.Code = smartAnyString(m, "DDDM")
				p.Long, _ = strconv.ParseFloat(smartAnyString(m, "JDZB"), 64)
				p.Lat, _ = strconv.ParseFloat(smartAnyString(m, "WDZB"), 64)
				p.Radius, _ = strconv.ParseFloat(smartAnyString(m, "YXFW"), 64)
				if p.Radius <= 0 {
					p.Radius = 100
				}
				if p.Long != 0 || p.Lat != 0 {
					state.Points = append(state.Points, p)
				}
			}
		}
	}
	return state, nil
}

// NewSmartDormFileToken 生成前端 xg-uploader-pic 同款的 32 位随机 fileToken。
// 这个 token 既是上传文件的临时标识，也是 addKqInfo 里 DZ_QDZP 字段的值。
func NewSmartDormFileToken() (string, error) {
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz"
	buf := make([]byte, 32)
	for i := range buf {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			return "", err
		}
		buf[i] = alphabet[n.Int64()]
	}
	return string(buf), nil
}

// SmartDormUploadPhoto 复刻智能查寝页面的 xg-uploader-pic 上传流程：
// 上传到通用 uploadcomponent，带上 qdzpbd 表单指定的 authBean / tableName /
// fjzd 参数；成功后把生成的 fileToken 作为 addKqInfo 的 DZ_QDZP 提交。
func (s *SmartDormClient) SmartDormUploadPhoto(ctx context.Context, filename string, data []byte, fileToken string) ([]byte, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := [][2]string{
		{"storeId", "image"},
		{"isImage", "1"},
		{"fileToken", fileToken},
		{"fjzd", "DZ_QDZP"},
		{"appName", "swmzncqapp"},
		{"authBean", "filePubAuth"},
		{"authApp", "swpubapp"},
		{"tableName", "T_SS_ZNCQ_QDJL"},
		{"fileName", filename},
	}
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, err
		}
	}
	part, err := w.CreateFormFile("file", filename)
	if err != nil {
		return nil, err
	}
	if _, err := part.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	headers := map[string]string{
		"Accept":       "application/json, text/plain, */*",
		"Content-Type": w.FormDataContentType(),
		"Origin":       s.baseURL,
		"Referer":      s.baseURL + "/xsfw/sys/swmzncqapp/*default/index.do",
	}
	ctx = WithFlow(ctx, FlowScanLogin)
	resp, err := s.c.do(ctx, http.MethodPost,
		s.baseURL+"/xsfw/sys/uploadcomponent/upload/uploadFile.do", headers, bytes.NewReader(buf.Bytes()))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, &APIError{Code: fmt.Sprintf("%d", resp.StatusCode),
			Message: fmt.Sprintf("上传签到照片失败 HTTP %d：%s", resp.StatusCode, truncate(string(raw), 160))}
	}
	if !strings.HasPrefix(strings.TrimSpace(string(raw)), "{") {
		return nil, &APIError{Code: "401", Message: "上传签到照片返回的不是 JSON，可能需要重新登录"}
	}
	if code, msg := smartDormResult(raw); code != "" && code != "0" {
		return nil, fmt.Errorf("上传签到照片失败（code=%s %s）", code, msg)
	}
	return raw, nil
}
