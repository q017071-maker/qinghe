# 青禾 · 今日校园签到与查寝

青禾是基于 [XTmai/Qjrxy](https://github.com/XTmai/Qjrxy) 的修改版，支持今日校园账号的查寝、签到、请假等任务管理，以及一次扫码添加账号并登录。

> 本项目是独立的开源修改版，与「今日校园」官方及原项目作者无隶属或背书关系。
> 请只管理本人有权使用的账号。使用本软件造成的后果由使用者自负。

## 功能

- **监控总览**：今日进度、登录状态、7 日打卡统计、调度器状态。
- **账号管理**：管理今日校园账号，查看设备指纹、查寝照片、签到位置和自动计划。
- **一次扫码添加**：用今日校园扫一次二维码，同时完成设备授权和账号登录。
- **任务执行**：同步、查看签到 / 查寝 / 请假等任务并执行可执行的任务，记录结果和审计日志。
- **调度计划**：按星期或指定日期自动执行，支持位置签到、查寝等类型。
- **系统设置**：照片池、识别服务、访问模式等。
- **多用户与次数控制**：仅管理员可在后台开通普通用户、设置剩余次数、增减/重置次数、封禁/解封、查看全体执行与次数记录；普通用户只能访问自己的数据。核心任务成功提交扣 1 次，失败或待核对自动退回，0 次仍可登录查看但不能执行核心任务。

本仓库只包含源码、构建配置和测试。实际线上地址、服务器信息、运维记录与真实账号数据不随公开源码发布。

## 本地运行与构建

需要 Go 1.26 或更高版本。仓库已经提交了构建好的 `web/dist`，只改后端时不需要 Node。

```bash
# 运行测试
go test ./...

# 编译（Windows）
go build -buildvcs=false -trimpath -ldflags "-s -w" -o qjrxy.exe ./cmd/qingjin

# 本地单用户运行（默认 127.0.0.1:8090）
./qjrxy.exe

# 多用户部署（必须打开账号鉴权）
QINGJIN_MULTI_USER=true ./qjrxy.exe -addr 127.0.0.1:8090 -data ./data
```

单用户模式会自动创建一个本地用户，打开即用。多用户模式的初始管理员只能通过
`QINGJIN_ADMIN_USER`、`QINGJIN_ADMIN_PASS` 在空数据库首次启动时创建；自助注册已关闭，
普通用户只能由管理员在「系统设置 → 管理员 → 用户与次数」中开通。管理员密码必须至少
12 位，且包含大写字母、小写字母、数字、符号中的至少三类；旧库升级后首次登录会强制
管理员先设置这样的强密码。公开部署请只监听回环地址，并放在 HTTPS 反向代理之后。

需要重新构建前端（修改了 `web/frontend/`）时：

```bash
cd web/frontend
pnpm install
pnpm build
cd ../..
go build -buildvcs=false -trimpath -ldflags "-s -w" -o qjrxy.exe ./cmd/qingjin
```

`pnpm dev:remote` 可以把本地前端代理到自己的测试服务器；目标地址通过
`QJRXY_DEV_API_TARGET` 指定，本仓库不内置任何线上服务器地址。
部署、权限和开发的通用说明见 [部署基础说明](deploy/README.md)、[网站使用说明](docs/USAGE.md)。

## 安全与隐私

- 公开仓库不包含真实账号数据、密码、Cookie、`secret.key`、SSH 私钥、个人照片或生产服务器信息。
- `.gitignore` 已排除 `data/`、数据库、密钥、日志、`node_modules/` 和可执行文件等。
- 公网部署必须启用账号鉴权，不要把后端端口直接暴露到公网；应该只监听回环地址，由 Caddy 或 Nginx 做 HTTPS 反向代理。
- 管理员密码只保存在站点数据库中；请不要从源码仓库寻找或提交任何真实凭据。

## 获取源码与许可

本修改版的完整源码位于：**<https://github.com/q017071-maker/qinghe>**

本项目基于 [XTmai/Qjrxy](https://github.com/XTmai/Qjrxy)，沿用
[GNU Affero General Public License v3.0](LICENSE)（`AGPL-3.0-or-later`），
并保留上游说明 [README.upstream.md](README.upstream.md)。
界面、协议实现和原有文档的版权归原作者与贡献者所有；原项目来源与致谢继续保留。
