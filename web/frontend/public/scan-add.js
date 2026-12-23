/*
 * 扫码确认页：一次扫码完成「授权当前设备 + 登录账号」。
 *
 * 页面必须由今日校园 App 扫码打开：设备信息来自 MAMPDevice，
 * 换票使用 App 原生 cookie 容器里的今日校园登录态（MAMPHTTP）。
 * 服务端凭随机票据识别这是哪次添加；本页不要求用户手动输入学号。
 */
(function () {
  'use strict';

  var params = new URLSearchParams(location.search);
  var TICKET = params.get('t') || '';
  var API_ORIGIN = 'https://api.campushoy.com';
  var SET_COOKIE_URL = API_ORIGIN + '/connect/oauth2/setCookieByToken';

  var $ = function (id) { return document.getElementById(id); };

  var state = {
    schoolName: '',
    host: '',
    oauth: null,
    device: null,
    ticket: '',
    cookieToken: '',
    castgc: '',
    appUserId: '',
    busy: false,
    lastLanded: '',
    bridgeReady: false
  };

  var diagLines = [];
  function diag(stage, msg) {
    var line = '[' + stage + '] ' + msg;
    diagLines.push(line);
    try {
      fetch('/api/login-scan/diag', {
        method: 'POST', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ stage: 'scan-add/' + stage, text: msg })
      }).catch(function () {});
    } catch (e) {}
  }

  function diagHeaders(res) {
    var h = (res && res.headers) || {};
    var keep = {};
    var limit = { 'set-cookie': 800 };
    ['url', 'location', 'set-cookie', 'content-type', 'code', 'server'].forEach(function (k) {
      for (var key in h) {
        if (Object.prototype.hasOwnProperty.call(h, key) && key.toLowerCase() === k) {
          keep[k] = String(h[key]).slice(0, limit[k] || 300);
        }
      }
    });
    return JSON.stringify(keep);
  }

  function banner(kind, text) {
    var el = $('banner');
    el.textContent = text;
    el.className = 'banner banner-' + kind;
    el.classList.remove('hidden');
  }
  function hideBanner() { $('banner').classList.add('hidden'); }

  function setStep(n, phase, note) {
    var el = $('step' + n);
    if (!el) return;
    el.className = 'step' + (phase ? ' is-' + phase : '');
    if (note !== undefined) $('step' + n + 'Note').textContent = note;
  }

  function setButton(btn, enabled, label) {
    btn.disabled = !enabled;
    if (label) btn.textContent = label;
  }

  function normalizeHost(raw) {
    return String(raw || '').trim().replace(/^https?:\/\//i, '').replace(/\/.*$/, '').toLowerCase();
  }

  // ---------- 原生桥 ----------
  function exec(svc, action, args) {
    return new Promise(function (resolve, reject) {
      if (!window.cordova || !window.cordova.exec) {
        reject(new Error('不在今日校园 App 内，请用今日校园扫一扫打开这张二维码'));
        return;
      }
      var done = false;
      var timer = setTimeout(function () {
        if (!done) { done = true; reject(new Error('原生接口无响应')); }
      }, 20000);
      try {
        window.cordova.exec(
          function (res) { if (!done) { done = true; clearTimeout(timer); resolve(res); } },
          function (err) { if (!done) { done = true; clearTimeout(timer); reject(normalizeErr(err)); } },
          svc, action, args
        );
      } catch (e) {
        if (!done) { done = true; clearTimeout(timer); reject(e); }
      }
    });
  }

  function normalizeErr(err) {
    if (!err) return new Error('未知错误');
    if (typeof err === 'string') return new Error(err);
    return new Error(err.errmsg || err.message || JSON.stringify(err));
  }

  // needAuth:false 才能带上 App 自己的 cookie 容器。
  function nativeGet(url) {
    return exec('MAMPHTTP', 'sendGetRequest', [{
      appKey: '', needAuth: false, url: url, headers: {}, params: {}
    }]);
  }

  function bodyOf(res) {
    var b = res && (res.data !== undefined ? res.data : res);
    if (typeof b === 'string') return b;
    if (b === undefined || b === null) return '';
    return JSON.stringify(b);
  }

  function headerOf(res, name) {
    var h = (res && res.headers) || {};
    var want = String(name).toLowerCase();
    for (var k in h) {
      if (Object.prototype.hasOwnProperty.call(h, k) && k.toLowerCase() === want) return h[k] || '';
    }
    return '';
  }

  function grabModAuthCAS(setCookie) {
    var m = /MOD_AUTH_CAS=([^;]+)/.exec(setCookie || '');
    return m ? m[1].trim() : '';
  }

  function grabCASTGC(setCookie) {
    var m = /CASTGC=([^;]+)/.exec(setCookie || '');
    return m ? m[1].trim() : '';
  }

  function rememberCASTGC(setCookie) {
    var v = grabCASTGC(setCookie);
    if (v) state.castgc = v;
  }

  // ---------- 设备 ----------
  function parseUA(ua) {
    var out = {};
    var m = /cpdaily\/([\d.]+)/i.exec(ua || '');
    if (m) out.appVersion = m[1];
    if (/iPhone/i.test(ua)) { out.systemName = 'ios'; out.deviceModel = 'iPhone'; }
    else if (/iPad/i.test(ua)) { out.systemName = 'ios'; out.deviceModel = 'iPad'; }
    else if (/Android/i.test(ua)) {
      out.systemName = 'android';
      var a = /Android\s([\d.]+)/i.exec(ua);
      if (a) out.systemVersion = a[1];
      var d = /;\s*([^;)]+)\s+Build\//i.exec(ua);
      if (d) out.deviceModel = d[1].trim();
    }
    return out;
  }

  function flatten(root) {
    if (!root) return null;
    if (typeof root === 'string') {
      try { root = JSON.parse(root); } catch (e) { return null; }
    }
    var candidates = [root, root.data, root.deviceInfo, root.value, root.data && root.data.value];
    for (var i = 0; i < candidates.length; i++) {
      var c = candidates[i];
      if (!c || typeof c !== 'object') continue;
      var id = c.device_id || c.deviceId || c.uuid || c.id;
      if (id && String(id).length >= 8) {
        return {
          deviceId: String(id),
          uuid: c.uuid || '',
          deviceModel: c.model || c.deviceModel || '',
          systemVersion: c.version || c.systemVersion || '',
          buildId: c.buildId || c.buildID || '',
          systemName: String(c.platform || c.systemName || '').toLowerCase(),
          wisDeviceId: c.wisDeviceId || c.wisDeviceID || ''
        };
      }
    }
    return null;
  }

  function deviceFrom(res) {
    var ua = parseUA(navigator.userAgent);
    var d = flatten(res);
    if (!d) throw new Error('设备信息格式无法识别');
    return {
      deviceId: d.deviceId,
      deviceModel: d.deviceModel || ua.deviceModel || '',
      systemVersion: d.systemVersion || ua.systemVersion || '',
      buildId: d.buildId || '',
      systemName: d.systemName || ua.systemName || '',
      wisDeviceId: d.wisDeviceId || '',
      appVersion: ua.appVersion || '',
      userAgent: navigator.userAgent
    };
  }

  function loadDevice() {
    return exec('MAMPDevice', 'getDeviceInfo', [])
      .then(deviceFrom)
      .catch(function () {
        // 老版本 App 里插件名可能是 Device。
        return exec('Device', 'getDeviceInfo', []).then(deviceFrom);
      });
  }

  function authorize(cookieToken) {
    var o = state.oauth || {};
    var url = API_ORIGIN + '/connect/oauth2/authorize?response_type=code' +
      '&client_id=' + encodeURIComponent(o.clientId) +
      '&redirect_uri=' + encodeURIComponent(o.redirectUri) +
      '&state=' + encodeURIComponent(o.state || 'scan-add') +
      '&cookie_token=' + encodeURIComponent(cookieToken);
    return nativeGet(url).then(function (res) {
      var landed = headerOf(res, 'url') || headerOf(res, 'location') ||
        String((res && (res.url || res.requestUrl || res.finalUrl)) || '');
      state.lastLanded = landed;
      var setCookie = headerOf(res, 'set-cookie');
      rememberCASTGC(setCookie);
      var ticket = grabModAuthCAS(setCookie);
      var body = bodyOf(res);
      diag('authorize', 'landed=' + (landed || '(空)') +
        ' | directTicket=' + (ticket ? '有' : '无') +
        ' | headers=' + diagHeaders(res) + ' | body=' + body.slice(0, 400));
      if (/error\/500/i.test(body)) {
        throw new Error('授权被拒绝：这台手机上的今日校园账号可能不是「' +
          (state.schoolName || '目标学校') + '」的学生，请确认后重试');
      }
      if (ticket) return { ticket: ticket, landed: landed };
      if (/\/connect\/pc\/qrcode\//i.test(landed)) {
        throw new Error('该校未接受扫码授权（可能不支持扫码登录）');
      }
      return { ticket: '', landed: landed };
    });
  }

  // 模拟原网页 cookie 容器的换票入口：按「最通用 → 最具体」依次尝试。
  function harvestTicket() {
    var host = state.host;
    var attempts = [
      { label: 'iap换票入口', url: 'https://' + host + '/iap/login?service=' +
          encodeURIComponent('https://' + host + '/portal/login') },
      { label: '查寝接口', url: 'https://' + host + '/wec-counselor-attendance-apps/student/attendance/getStuAttendacesInOneDay' },
      { label: '签到接口', url: 'https://' + host + '/wec-counselor-sign-apps/stu/sign/getStuSignInfosInOneDay' },
      { label: '收集接口', url: 'https://' + host + '/wec-counselor-collector-apps/stu/collector/queryCollectorProcessingList' },
      { label: '门户页', url: 'https://' + host + '/portal/index.html' }
    ];
    var i = 0;
    function tryOne() {
      if (i >= attempts.length) {
        var landed = state.lastLanded || '(未知)';
        var landedHost = '';
        try { landedHost = new URL(landed).host; } catch (e) {}
        var hint = landedHost && landedHost !== host
          ? '授权落到了 ' + landedHost + '（不是学校的域名 ' + host + '）'
          : '所有换票入口都没有下发登录票据';
        throw new Error('学校未下发登录票据：' + hint + '。请回电脑端刷新二维码后重试');
      }
      var a = attempts[i++];
      return nativeGet(a.url).then(function (res) {
        var setCookie = headerOf(res, 'set-cookie');
        rememberCASTGC(setCookie);
        var ticket = grabModAuthCAS(setCookie);
        diag('harvest', a.label + ' | ' + diagHeaders(res) + ' | body=' + bodyOf(res).slice(0, 260));
        if (ticket) return ticket;
        return tryOne();
      }).catch(function (e) {
        diag('harvest', a.label + ' | 异常: ' + ((e && e.message) || String(e)));
        return tryOne();
      });
    }
    return tryOne();
  }

  function fetchCookieToken() {
    return nativeGet(SET_COOKIE_URL).then(function (res) {
      var raw = bodyOf(res);
      var parsed;
      try { parsed = JSON.parse(raw); } catch (e) { parsed = null; }
      if (!parsed || parsed.code !== 0 || !parsed.datas || !parsed.datas.cookieToken) {
        throw new Error('未取到今日校园账号凭证：' + (parsed && (parsed.errMsg || parsed.code) || raw.slice(0, 80)));
      }
      state.appUserId = parsed.datas.userId || '';
      return parsed.datas.cookieToken;
    });
  }

  // ---------- 交互 ----------
  function onDeviceClick() {
    if (state.busy) return;
    if (!state.bridgeReady) {
      banner('warn', '正在连接今日校园 App，请稍候…');
      return;
    }
    state.busy = true;
    hideBanner();
    setButton($('deviceBtn'), false, '正在获取设备信息…');
    setStep(1, 'running', '正在获取设备信息…');
    loadDevice().then(function (dev) {
      state.device = dev;
      var plat = dev.systemName === 'ios' ? 'iOS' : 'Android';
      setStep(1, 'done', '设备授权成功');
      $('deviceDetail').textContent = (dev.deviceModel || '当前设备') + ' · ' + plat +
        (dev.systemVersion ? ' ' + dev.systemVersion : '');
      setButton($('deviceBtn'), false, '✓ 设备授权成功');
      $('deviceBtn').classList.add('is-done');
      setStep(2, '', '设备已授权，点击「登录账号」继续');
      setButton($('loginBtn'), true, '登录账号');
    }).catch(function (e) {
      setStep(1, 'fail', (e && e.message) || '获取设备信息失败');
      setButton($('deviceBtn'), true, '重新授权当前设备');
      banner('fail', (e && e.message) || '获取设备信息失败，请确认你是在今日校园 App 内打开本页');
    }).then(function () { state.busy = false; });
  }

  function submit(ticket) {
    setStep(2, 'running', '正在提交登录信息…');
    return fetch('/api/scan-add/submit', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        ticket: TICKET,
        modAuthCas: ticket,
        tgc: state.castgc,
        cookieToken: state.cookieToken || '',
        appUserId: state.appUserId,
        host: state.host,
        school: state.schoolName,
        device: state.device || {}
      })
    }).then(function (r) { return r.json(); }).then(function (j) {
      if (!j || j.ok !== true) {
        throw new Error((j && j.error && j.error.message) || '提交失败');
      }
      setStep(2, 'done', '登录信息已提交，正在电脑端完成登录');
      setButton($('loginBtn'), false, '✓ 已提交');
      $('loginBtn').classList.add('is-done');
      $('doneCard').classList.remove('hidden');
      banner('ok', '登录信息已提交，请回到电脑端查看。账号会自动添加，学号也会自动识别。');
    });
  }

  function onLoginClick() {
    if (state.busy || !state.device) return;
    if (!state.bridgeReady) {
      banner('warn', '正在连接今日校园 App，请稍候…');
      return;
    }
    state.busy = true;
    hideBanner();
    setButton($('loginBtn'), false, '正在登录…');
    setStep(2, 'running', '正在读取今日校园登录态…');
    var cookieToken = '';
    fetchCookieToken().then(function (ct) {
      cookieToken = ct;
      state.cookieToken = ct;
      if (state.appUserId) diag('login', '已取得账号凭证，userId=' + state.appUserId.slice(0, 8) + '…');
      // 安卓今日校园 9.9.28 的 MAMPHTTP 不再把 Set-Cookie 回给 JS。
      // 把官方 cookieToken 交给服务端，由服务端完成 OAuth 重定向与学校换票。
      setStep(2, 'running', '正在确认登录并获取学校登录态…');
      return submit('');
    }).catch(function (e) {
      var msg = (e && e.message) || String(e);
      diag('flow', 'err=' + msg + ' device=' + JSON.stringify(state.device || {}) +
        ' oauth=' + JSON.stringify(state.oauth || {}));
      setStep(2, 'fail', msg);
      setButton($('loginBtn'), true, '重新登录账号');
      banner('fail', msg);
    }).then(function () { state.busy = false; });
  }

  function boot() {
    if (!TICKET) {
      banner('fail', '链接不完整：缺少票据。请在电脑端重新生成二维码。');
      setButton($('deviceBtn'), false, '授权当前设备');
      setButton($('loginBtn'), false, '登录账号');
      return;
    }
    fetch('/api/scan-add/info?t=' + encodeURIComponent(TICKET))
      .then(function (r) { return r.json(); })
      .then(function (j) {
        if (!j || j.ok !== true) throw new Error((j && j.error && j.error.message) || '票据无效或已过期');
        var d = j.data || {};
        state.schoolName = d.schoolName || '';
        state.host = normalizeHost(d.host);
        state.oauth = { clientId: d.clientId || '', redirectUri: d.redirectUri || '', state: d.state || '' };
        $('schoolName').textContent = state.schoolName || '—';
        $('targetCard').classList.remove('hidden');
        if (!state.host || !state.oauth.clientId || !state.oauth.redirectUri) {
          throw new Error('该校未返回扫码登录参数，请回电脑端换一所学校或在账号里用密码登录');
        }
        // 今日校园 App 内的 Cordova 插件脚本。
        var ios = /iPhone|iPad|iPod/i.test(navigator.userAgent);
        var script = document.createElement('script');
        script.src = ios
          ? 'https://static.campushoy.com/innerjs/cordova_ios.js'
          : 'https://static.campushoy.com/innerjs/cordova_android.js';
        script.onload = function () {
          setTimeout(function () {
            state.bridgeReady = true;
            setButton($('deviceBtn'), true, '授权当前设备');
            $('bridgeNote').textContent = '请先授权当前设备，再登录账号。两项操作都在本页完成。';
          }, 600);
        };
        script.onerror = function () {
          banner('fail', '无法加载今日校园原生接口，请确认是在今日校园 App 内打开本页');
          $('bridgeNote').textContent = '原生接口加载失败，请在今日校园 App 内重新扫码。';
        };
        document.head.appendChild(script);
      })
      .catch(function (e) {
        banner('fail', (e && e.message) || '票据无效或已过期，请回电脑端刷新二维码');
        setButton($('deviceBtn'), false, '授权当前设备');
        setButton($('loginBtn'), false, '登录账号');
      });
  }

  $('deviceBtn').addEventListener('click', onDeviceClick);
  $('loginBtn').addEventListener('click', onLoginClick);
  boot();
})();
