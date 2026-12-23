# 手机安装与 Android APK

青禾提供两种手机安装方式：**PWA**（从浏览器直接安装到主屏幕）和 **Android APK**（Capacitor WebView 外壳，安装后即桌面 App）。两种方式使用同一个青禾站点、同一套账号和原来的 API，登录与次数规则不变。

## 方式一：PWA（无需下载 APK）

1. 使用手机上的 Chrome / Edge 打开你的青禾站点（必须是 HTTPS）。
2. 点浏览器菜单，选择 **安装应用** 或 **添加到主屏幕**。
3. 桌面会出现「青禾」图标；之后从桌面打开为全屏独立窗口。

iOS Safari：点「分享」→「添加到主屏幕」。

PWA 只缓存应用壳和静态资源，`/api/*` 与登录态始终在线请求，不会缓存账号、次数流水或执行记录。首次打开以及登录、执行任务时需要联网。

## 方式二：Android APK

- 版本：**1.7.0**；包名：`com.qinghe.app`
- 系统要求：Android 6.0（API 23）及以上
- 应用名称：**青禾**
- 发布页：<https://github.com/q017071-maker/qinghe/releases/latest>
- 直接下载：<https://github.com/q017071-maker/qinghe/releases/download/v1.7.0-android/qinghe-android-1.7.0.apk>
- 文件大小：3,575,880 字节
- SHA-256：`0dcf4c13b5d048b17a6ab9091629be7b314bc8714c115ffd1bd069e9b0859033`

### 安装步骤

1. 在 Android 手机上打开上面的下载链接，保存 `qinghe-android-1.7.0.apk`。
2. 在文件管理器或浏览器下载列表中打开 APK；如系统提示，允许「此来源安装未知应用」。
3. 安装后桌面会出现「青禾」图标。打开后使用管理员在后台开通的账号登录。
4. 该 APK 是 Capacitor WebView 外壳，运行时加载已配置的青禾站点，需要联网；已有账号、剩余次数、任务记录和后台接口均沿用原网站。

APK 使用独立发布证书签名（非 Google Play 分发，所以系统会提示未知来源），证书 SHA-256 指纹为：

```text
d1f93bc14fd3b2b29782c52628b92cdb244a0fadc1c53c9baf059f3f912612a3
```

## 手机端适配说明

- 登录页、首页、关于页、管理员页已在 393 × 727 手机视口验证，无页面级横向溢出。
- 手机端侧栏改为抽屉式导航，顶部栏保留同步、添加账号等操作；设置页 Tab 在窄屏换行。
- 管理员用户与次数、执行记录、次数流水表格在小屏内横向滚动，不再撑宽整页。
- 安装后在独立窗口运行，并为刘海/底部手势区加入 `safe-area-inset` 留白。
- PWA `manifest.webmanifest`、Service Worker、192/512/maskable 图标和 Apple Touch 图标已内置。

## 从源码自行构建 Android APK

需要 JDK 21、Android SDK Platform 35、Build-Tools 35.0.0，以及 Node.js 20+ / pnpm。

```bash
# 1. 构建最新 PWA 静态资源
pnpm --dir web/frontend install
pnpm --dir web/frontend build

# 2. 安装 Capacitor 外壳构建依赖
pnpm --dir mobile install

# 3. 只在本机环境注入要连接的 HTTPS 站点；不写入源码、不提交到仓库
export QINGHE_SERVER_URL="https://your-qinghe-site.example"

# 4. 同步 PWA、填写 Android 发布签名环境变量后构建
export QINGHE_ANDROID_KEYSTORE="/secure/path/release.jks"
export QINGHE_ANDROID_KEYSTORE_PASSWORD="<密钥库密码>"
export QINGHE_ANDROID_KEY_ALIAS="qinghe"
export QINGHE_ANDROID_KEY_PASSWORD="<密钥密码，可与密钥库密码相同>"
pnpm --dir mobile run sync:android
cd mobile/android && ./gradlew assembleRelease
```

Windows 使用 `gradlew.bat assembleRelease`，并按 PowerShell 语法设置同样的环境变量。没有设置有效的 `QINGHE_SERVER_URL`（必须 `https://`）时 Capacitor 配置会直接报错，避免产出无法连接后端的壳。APK 输出在 `mobile/android/app/build/outputs/apk/release/app-release.apk`；构建产物、签名文件、服务器地址配置均已加入 `.gitignore`，不会进入公开仓库。
