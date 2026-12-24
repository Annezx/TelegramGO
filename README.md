# TelegramGO

基于 **[MyGo](https://github.com/egoist/mygo) Native UI** 与 **[gotd/td](https://github.com/gotd/td) (MTProto 2.0)** 构建的 **纯 Go、零 CGO** 跨平台 Telegram 桌面客户端，原生支持 **多账号登录与秒级切换**。

## 核心特性

- **纯 Go 原生 GPU 渲染 UI**：使用 MyGo 1.0 Native UI（macOS Metal / Windows D3D11 / Linux OpenGL），无 Electron / WebView 开销，启动快、内存低、单二进制跨平台编译。
- **多账号登录与独立最左侧窄 Rail 栏**：
  - 独立 68px 最左侧窄 Rail 栏常驻展示所有已登录账号头像、激活指示条、在线/休眠状态圆点与未读提示。
  - 支持 `Cmd/Ctrl + 1..9` 快捷键一键切号，点击 `+` 在不中断当前账号的前提下添加新账号。
  - 按 `account_id` 实现 **目录级物理隔离**（各自独立的 `session.enc` AES-256-GCM 加密会话、`cache.json` 本地缓存与 `media/` 目录），退出账号即彻底清理。
- **仅活跃账号保活（Active-Only Keep-Alive）**：
  - 同一时间仅当前活跃账号维持 MTProto 长连接，其余账号处于休眠态，节省电量/带宽并规避同 IP 多连接风控。
  - 切号时**零白屏秒开**本地缓存并保留上次打开的会话与草稿，随后由 `gotd/td` 自动重连补齐增量消息；旧账号带 3 秒防抖宽限再断开，防止快速连续切号抖动。
- **纯 Go MTProto 协议栈（`gotd/td`）**：
  - 支持手机号 + 5/6 位自适应验证码（`ui.OneTimeCodeInput`，默认 6 位并自动匹配 Telegram 下发长度）+ 两步验证（2FA SRP）以及 QR 扫码登录。
  - 内置 SOCKS5 / HTTP 代理与直连配置。
- **开箱即用的多账号演示模式 + 无窗口 UI 单测**：
  - 无需预先申请 Telegram API 凭证即可直接运行多账号离线演示模式体验完整界面；提供基于 `ui.NewTester` 的 headless UI 自动化测试。

## 环境要求

- **Go 1.27.3+**（`go.mod` 已声明工具链要求，启用 `GOTOOLCHAIN=auto` 时 Go 会自动下载匹配版本）
- **Linux 运行图形窗口**：需要 GTK 4（运行 `go test ./...` 无窗口单测无需图形环境）
- **macOS / Windows**：零额外运行时依赖

## 快速开始

### 1. 多账号离线演示模式（默认无凭证时自动启用）

```bash
go run . --mock
```

或使用 MyGo 热重载开发命令：

```bash
go tool mygo dev
```

演示模式预置了 `Alex Chen`（工作号）和 `Lin Personal`（个人号）两个账号：
- 点击最左侧窄 Rail 栏头像或按 `Cmd/Ctrl + 1` / `Cmd/Ctrl + 2` 体验秒切与休眠状态变化。
- 点击 Rail 栏 `+` 体验添加账号流程（任意 6 位验证码可直接登录，输入 `222222` 可体验 2FA 两步验证）。

### 2. 连接真实 Telegram 账号（MTProto）

1. 前往 [my.telegram.org](https://my.telegram.org) 申请 `API ID` 与 `API Hash`。
2. 通过环境变量传入，或启动后在左下角 `⚙ 设置` 中填写并配置代理：

```bash
TELEGRAM_API_ID=123456 TELEGRAM_API_HASH=your_api_hash go run . --real
```

### 3. 运行单元测试与无窗口 UI 测试

```bash
go test -v ./...
```

### 4. 跨平台打包分发

借助 MyGo 的零 CGO 特性，可在任意平台构建目标平台安装包：

```bash
go tool mygo build -platform darwin/universal,windows/amd64,linux/amd64
```

## 项目结构

```text
TelegramGO/
├── main.go                       # 应用入口（--mock / --real / --data 参数与窗口初始化）
├── mygo.json                     # MyGo 应用元数据与打包配置
├── docs/
│   └── architecture.md           # 完整系统架构与分阶段设计文档
└── internal/
    ├── domain/                   # 纯领域模型（Account / Auth / Dialog / Message / Event）
    ├── storage/                  # 全局账号注册表、AES-256-GCM 加密 Session、单账号本地缓存
    ├── backend/
    │   ├── backend.go            # Telegram 协议后端抽象接口
    │   ├── gotd/                 # gotd/td 真实 MTProto 实现（认证/代理/会话/历史/收发/实时推送）
    │   └── mock/                 # 多账号离线演示与测试后端
    ├── app/                      # AccountManager（仅活跃账号保活调度、防抖切号、响应式 RootState）
    └── ui/                       # MyGo Native UI（独立最左侧 Rail 栏、SplitView、消息流、登录与设置弹窗）
```

## 架构文档

详细系统分层、线程并发模型、多账号隔离设计与演进路线图请查阅 [docs/architecture.md](docs/architecture.md)。
