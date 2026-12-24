# 基于 MyGo Native UI + gotd/td 的纯 Go Telegram 桌面客户端技术方案

## 1. 技术选型与核心优势

本方案采用 **纯 Go、零 CGO** 技术栈构建跨平台 Telegram 桌面客户端，兼顾原生 GPU 渲染性能、极低内存占用与全平台交叉编译能力：

| 层次 | 选型 | 选型理由 |
| --- | --- | --- |
| **桌面框架与 UI** | `github.com/egoist/mygo` (`v1.0.0-beta.15+`) — Native UI (`ui` / `style`) | 纯 Go 声明式信号驱动 UI，直接在 GPU 渲染（macOS Metal / Windows D3D11 / Linux OpenGL），无 WebView/Electron 开销，单二进制分发，内置虚拟列表、分栏、验证码输入、音视频等组件 |
| **Telegram 协议栈** | `github.com/gotd/td` (MTProto 2.0) | Go 生态最成熟的纯 Go MTProto 客户端库，无需 CGO / `libtdjson`，原生支持 `updates` 同步状态机、QR/手机号登录、分片上传下载与中间件 |
| **本地持久化** | SQLite（MyGo 官方 SQLite 插件或 `modernc.org/sqlite`） | 离线消息缓存、会话列表、Peer `AccessHash` 映射、MTProto `pts/qts` 同步位点与草稿存储，全纯 Go 无 CGO |
| **加密与凭据** | AES-GCM（基于本地密钥 / 系统钥匙串） | 保护 MTProto `AuthKey` 与本地 Session 文件 |
| **开发与测试** | `go tool mygo dev` + `ui.NewTester` | 热重载开发 + 无窗口 headless UI 单元测试（验证信号追踪、重绘预算与交互） |

> [!IMPORTANT]
> **环境前置要求**：MyGo 1.0 需要 **Go 1.27+**（当前开发环境若低于 1.27，需升级 Go 工具链或启用 Go Toolchain 自动切换）。Linux 运行 Native UI 需 GTK 4（及可选 Vulkan/OpenGL 驱动），macOS 与 Windows 零额外运行时依赖。

---

## 2. 系统分层架构

系统划分为六层，严格隔离 **Telegram 网络协议** 与 **MyGo 主线程 UI 渲染**，通过接口抽象支持“真实 MTProto”与“本地 Mock 引擎”无缝切换：

```mermaid
flowchart TD
    subgraph UI["表现层 - MyGo Native UI (主线程)"]
        Rail["独立最左侧窄 Rail 栏 (账号 Avatar / 选中指示 / + 添加账号)"]
        AuthView["登录视图 (首次登录 / 新增账号弹窗: 手机号 / OTP / 2FA / QR)"]
        MainView["主界面 (SplitView: 侧栏会话列表 + 消息流 + 信息抽屉)"]
        Overlays["全局浮层 (Cmd+K 快捷切换 / 图片灯箱 / 设置弹窗 / Toast)"]
    end

    subgraph State["响应式状态与线程桥接层"]
        RootStore["RootState (ActiveAccountID / Accounts 列表 / 连接状态)"]
        AccStore["AccountState (当前活跃账号 Dialogs / Messages / ActivePeer)"]
        Bridge["UIDispatcher (ctx.Post / win.Update 线程安全派发)"]
    end

    subgraph Orchestration["多账号管理与服务层"]
        AccMgr["AccountManager (账号注册表 / 仅活跃账号保活调度 / 切号切换)"]
        Runtime["Active AccountRuntime (ChatSvc / MsgSvc / MediaSvc / AuthSvc)"]
    end

    subgraph Engine["Telegram 协议抽象层 (仅活跃账号建连)"]
        GotdEngine["GotdClient (活跃账号独立 MTProto 长连接 + 切号按需重连补齐)"]
        MockEngine["MockClient (多账号离线演示与测试实现)"]
    end

    subgraph Storage["本地存储层 (按 account_id 物理隔离)"]
        Registry["全局 accounts.json (账号索引 / 全局代理与偏好)"]
        SQLite["accounts/<id>/cache.db (SQLite: 会话/消息/Peer/UpdateState)"]
        SessionStore["accounts/<id>/session.enc (独立加密 AuthKey)"]
        FileCache["accounts/<id>/media/ (独立磁盘媒体缓存)"]
    end

    subgraph Desktop["MyGo 桌面系统集成层"]
        SysAPI["系统通知 / 托盘快速切号 / 活跃账号未读角标 / 原生文件对话框 / tg:// DeepLink"]
    end

    UI <--> RootStore
    UI <--> AccStore
    Bridge --> RootStore
    Bridge --> AccStore
    AccMgr --> Runtime
    Runtime --> Bridge
    UI -- 切换/新增账号与用户操作 --> AccMgr
    Runtime --> Engine
    AccMgr --> Registry
    Runtime --> SQLite
    Runtime --> SessionStore
    Runtime --> FileCache
    Runtime --> Desktop
    GotdEngine --> SessionStore
```

---

## 3. 推荐项目目录结构

```text
mygo-telegram/
├── main.go                       # 应用入口：初始化 AccountManager、桌面能力，启动 mygo.App.Run()
├── mygo.json                     # MyGo 应用元数据（名称、Bundle ID、图标、DeepLink、打包配置）
├── go.mod                        # 依赖声明（含 go tool mygo）
├── resources/
│   ├── icon.png                  # 1024x1024 应用图标
│   └── icons/                    # 内嵌 SVG 图标资源（发送、附件、已读双勾、置顶、静音等）
├── internal/
│   ├── domain/                   # 纯领域模型（不依赖 gotd 也不依赖 mygo）
│   │   ├── account.go            # AccountID, AccountProfile, KeepAliveMode, ProxyOverride
│   │   ├── auth.go               # AuthState, LoginStep (Phone/Code/Password/QR/Ready)
│   │   ├── dialog.go             # Dialog, PeerKey, Folder, Draft
│   │   ├── message.go            # Message, TextEntity, MediaAttachment, SendStatus
│   │   └── event.go              # 协议层向上推送的统一事件类型（携带 AccountID）
│   ├── backend/                  # Telegram 协议后端接口与实现
│   │   ├── backend.go            # Backend 接口定义（解耦 UI 与 gotd/td）
│   │   ├── gotd/                 # gotd/td 真实 MTProto 实现
│   │   │   ├── client.go         # 客户端初始化、重连、floodwait/ratelimit 中间件、代理配置
│   │   │   ├── auth.go           # 手机号 + OTP + 2FA SRP + QR 扫码登录流程
│   │   │   ├── updates.go        # updates.Manager 封装、PTS/QTS 持久化、实时事件分发
│   │   │   ├── dialogs.go        # 会话列表拉取、置顶/归档/已读同步
│   │   │   ├── messages.go       # 历史消息分页、发送/编辑/删除/回复/转发、实体转换
│   │   │   ├── media.go          # 分片并发下载/上传、进度回调、DC 切换
│   │   │   └── peers.go          # Peer AccessHash 缓存桥接
│   │   └── mock/                 # 本地 Mock 后端（预置多账号数据，无真实账号即可体验切换）
│   │       └── mock.go
│   ├── storage/                  # 本地持久化与缓存
│   │   ├── registry.go           # 全局账号注册表与全局设置（accounts.json / settings.json）
│   │   ├── sqlite.go             # 单账号数据库初始化与 Schema 迁移（accounts/<id>/cache.db）
│   │   ├── repo_dialogs.go       # 会话与未读数读写
│   │   ├── repo_messages.go      # 消息索引、全文检索（FTS5）、分页查询
│   │   ├── repo_peers.go         # User/Chat/Channel 及 AccessHash 持久化
│   │   ├── repo_state.go         # gotd updates.StateStorage 实现
│   │   ├── session.go            # 加密 Session 存储（accounts/<id>/session.enc）
│   │   └── media_cache.go        # 单账号磁盘媒体缓存 + 内存解码图片 LRU
│   ├── app/                      # 应用编排层（Coordinator / Controller）
│   │   ├── account_manager.go    # 多账号生命周期管理、切换、新增登录、独立登出与后台保活
│   │   ├── runtime.go            # 单账号运行实例（封装 Backend + Storage + AccountState）
│   │   ├── state.go              # RootState 与 AccountState 响应式模型（Signals/Stores/Selectors）
│   │   └── desktop.go            # 多账号汇总角标、带账号标签的通知点击切号、托盘与文件对话框
│   └── ui/                       # MyGo Native UI 视图与组件
│       ├── root.go               # 根视图路由（首次登录页 vs 多账号主工作区）
│       ├── theme.go              # 亮色/暗色主题配色与复用 style.Of 样式表
│       ├── rail/                 # 最左侧账号切换栏（头像、未读角标、右键管理、+ 添加账号）
│       ├── auth/                 # 登录视图（支持首次登录与新增账号模式，含取消返回）
│       ├── sidebar/              # 左侧会话栏（搜索、分组标签、虚拟会话列表）
│       ├── chat/                 # 中间聊天区（顶部栏、虚拟消息流、气泡、富文本、输入框）
│       ├── info/                 # 右侧详情抽屉（群成员、共享媒体、通知设置）
│       ├── overlays/             # Cmd+K 命令面板、图片预览灯箱、设置与账号/代理管理弹窗
│       └── root_test.go          # 基于 ui.NewTester 的无窗口交互、切号与性能测试
```

---

## 4. 核心技术模块详解

### 4.1 MyGo 响应式状态与多线程并发桥接

MyGo 1.0 Native UI 采用 **“视图只运行一次 + 细粒度信号订阅”** 模型，且所有 `ui.Signal` / `ui.Store` 的写入必须在 **UI 主线程** 完成；而 `gotd/td` 的长连接读写、媒体下载、SQLite I/O 均在后台 goroutine 执行。

**关键设计原则：**

1. **单向事件派发（`ctx.Post` / `win.Update`）**：
   - `gotd/td` 收到新消息、已读回执、正在输入状态或下载进度时，通过 `Dispatcher.Post(func() { ... })` 回到主线程修改 Signal/Store。
   - MyGo 会在下一帧渲染前自动合并同一批 `Post` 产生的状态变更，因此即便断线重连瞬间涌入上百条离线消息，也只会触发极少次重绘，避免卡顿。
2. **避免大列表全量唤醒**：
   - 选中会话高亮使用 `ui.NewSelector(activePeerID)`：切换会话时仅唤醒“原选中项”和“新选中项”两行，而非整个会话列表。
   - 会话列表项与消息项结合 `ui.List`（虚拟化，仅挂载视口内可见行）+ `ui.Store` / 局部 Signal（如单条消息的 `SendStatus`、单张图片的 `DownloadProgress`），修改单条消息状态时仅重绘对应气泡。
3. **禁止在 View 体内泄漏 Memo**：
   - 跨视图共享的原始状态放在 `app.State` 的 `Signal` / `Store` 中；派生过滤结果（如按搜索词过滤会话）作为视图内局部 `ui.NewMemoFunc`，随组件销毁自动释放。

```mermaid
sequenceDiagram
    participant TG as Telegram DC (MTProto)
    participant Gotd as gotd/td Goroutine
    participant DB as SQLite 缓存
    participant Post as ui.Context.Post (主线程队列)
    participant Store as AppStore (Signal/Store)
    participant GPU as MyGo GPU 渲染器

    TG->>Gotd: UpdateNewMessage / UpdateNewChannelMessage
    Gotd->>DB: 写入消息 + 更新 PTS 位点
    Gotd->>Post: Post(应用消息增量并重排会话)
    Post->>Store: 更新 Dialogs 与 ActiveMessages
    Store-->>GPU: 仅通知受影响行的绑定重绘
```

---

### 4.2 Telegram MTProto 协议层（`gotd/td`）设计

为保证客户端稳定可用且不触发官方风控，协议层需要重点处理以下五件事：

1. **认证状态机（`AuthService`）**：
   - 同时支持 **手机号登录**（`auth.SendCode` → 5 位验证码 → 可选 2FA SRP 密码）与 **二维码扫码登录**（`qrlogin.NewQR` 自动监听 `UpdateLoginToken` 并定时刷新 Token）。
   - App 凭据（`API ID` / `API Hash`）支持通过环境变量、构建注入或首次启动配置页输入。
   - 验证码输入直接采用 MyGo 内置的 `ui.OneTimeCodeInput`，体验接近原生客户端。
2. **可靠实时同步（`updates.Manager`）**：
   - 使用 `gotd/td/telegram/updates` 托管 `pts` / `qts` / `date` / `seq` 及每个超级群/频道的 `channel_pts`。
   - 将状态持久化到 SQLite 的 `update_state` 表；电脑休眠唤醒或断网恢复时自动拉取 `GetDifference` / `GetChannelDifference`，确保消息不丢、不乱序。
3. **Peer 与 AccessHash 缓存**：
   - Telegram 多数 API（拉取历史、发消息、下载媒体）要求携带目标的 `AccessHash`。
   - 每次收到 `Dialogs`、`Messages` 或 `Updates` 中的 `Users` / `Chats` 数组时，自动批量 Upsert 到 SQLite `peers` 表，供 `InputPeer` 构造器随时查表，避免重启后因缺少 `AccessHash` 报错。
4. **限流、重试与网络代理**：
   - 接入 `floodwait.NewWaiter()` 中间件自动处理 `FLOOD_WAIT_X`；对发送消息等高频操作加客户端侧限流保护。
   - 内置代理配置（直连 / SOCKS5 / HTTP / MTProto Proxy），基于 `dcs.Plain` / `proxy.SOCKS5` 实现，支持在登录页和设置页随时切换并自动重连。
5. **乐观发送（Optimistic UI）**：
   - 用户点击发送后，立即生成负数的本地临时 `LocalID` 与 `RandomID`，以 `Sending` 状态插入当前消息流并写入本地草稿/队列；待 MTProto 返回正式 `MessageID` 后原子替换为 `Sent`，失败则标记 `Failed` 支持一键重试。

---

### 4.3 多账号登录与无感切换架构

由于 `gotd/td` 实例轻量且无全局单例限制，架构从底层原生支持 **不限数量的多账号登录与秒级切换**，并已确认采用 **独立最左侧窄 Rail 栏 + 仅活跃账号保活** 策略：

1. **目录级数据物理隔离**：
   - 全局只维护轻量的 `accounts.json`（记录已登录账号 ID、顺序、昵称、用户名、上次激活账号与代理覆盖策略）。
   - 每个账号独占子目录 `data/accounts/<account_id>/`，内含各自的 `session.enc`（独立 MTProto `AuthKey`）、`cache.db`（独立 SQLite 数据库）与 `media/`（独立磁盘媒体缓存）。
   - 好处：彻底杜绝不同账号间 `AccessHash` 冲突或隐私消息串号；独立登出某个账号时调用 `auth.LogOut` 并直接删除其子目录即可零残留清理。
2. **仅活跃账号保活（Active-Only Keep-Alive）调度**：
   - 同一时间仅当前活跃账号维持 MTProto 长连接，其余已登录账号处于休眠态（不占网络与后台连接数，彻底规避同 IP 多连接风控、降低内存与电量开销）。
   - **切号平滑衔接**：点击切换到目标账号时：
     1. **本地缓存零白屏秒开**：立即读取目标账号的 `cache.db`，瞬间恢复其会话列表、上次打开的会话、未发送草稿与消息记录。
     2. **优雅断旧连新**：给旧账号短暂宽限（如 3 秒防误触防抖）后取消其 `context` 释放连接；同时拉起目标账号的 `gotd/td` 客户端并执行 `updates.Manager` 差量同步（`GetDifference` / `GetChannelDifference`），顶部显示轻量“同步中…”状态，补齐离线期间的新消息与未读数。
     3. 新增账号登录时（点击 Rail 栏 `+`）弹出独立登录流程，登录成功后自动将旧账号切入休眠并激活新账号；若取消登录则保持原账号不断线。
3. **无闪烁秒切与独立上下文保留**：
   - 顶层 `RootState` 维护 `ActiveAccountID *ui.Signal[AccountID]` 与 `Accounts *ui.Signal[[]AccountSummary]`，配合 `ui.NewSelector(ActiveAccountID)` 实现 O(1) 头像选中高亮。
   - 切换账号仅切换主工作区绑定的 `*AccountState`（`ui.DynamicOn(activeAccountID.Get, ...)`），记住每个账号上次停留在哪个会话、草稿文本与滚动位置。
   - 快捷键 `Cmd/Ctrl + 1..9` 一键切号；右键 Rail 栏账号头像支持“独立代理设置 / 退出此账号”。

---

### 4.4 本地存储与离线缓存（单账号 SQLite Schema）

每个账号拥有独立的 `accounts/<account_id>/cache.db`。启动时与切号时先从 SQLite 秒开渲染缓存会话与历史消息，后台再同步增量更新，达到接近官方桌面端的切换速度：

| 表名 | 核心字段 | 用途 |
| --- | --- | --- |
| `peers` | `peer_type`, `peer_id` (PK), `access_hash`, `title`, `username`, `phone`, `avatar_file_id`, `updated_at` | 缓存用户/群组/频道基础信息与 `AccessHash` |
| `dialogs` | `peer_type`, `peer_id` (PK), `folder_id`, `top_msg_id`, `unread_count`, `unread_mentions`, `read_inbox_max_id`, `read_outbox_max_id`, `pinned_order`, `muted_until`, `draft_text`, `last_msg_date` | 会话列表排序、未读角标、置顶与草稿 |
| `messages` | `peer_type`, `peer_id`, `msg_id` (PK), `from_id`, `date`, `edit_date`, `reply_to_msg_id`, `text`, `entities_json`, `media_type`, `media_meta_json`, `local_status`, `random_id` | 消息正文、富文本实体、媒体元数据与本地发送状态 |
| `messages_fts` | FTS5 虚拟表（关联 `messages.text`） | 本地毫秒级消息全文搜索 |
| `update_state` | `key` (`global` 或 `channel:<id>`), `pts`, `qts`, `date`, `seq` | 持久化 MTProto 同步位点，支持休眠/断线后差量补齐 |
| `media_files` | `file_unique_id` (PK), `local_path`, `mime_type`, `size`, `dc_id`, `last_accessed_at` | 磁盘缓存索引，支持按容量上限自动 LRU 清理 |
| `account_settings` | `key` (PK), `value_json` | 账号级通知开关、自定义代理覆盖、会话折叠偏好 |

---

### 4.5 高性能原生 UI 布局与交互设计

充分利用 MyGo 1.0 原生组件体系，采用 **独立最左侧窄 Rail 栏（固定约 64px 宽）+ SplitView 双/三栏工作区**：

```mermaid
flowchart LR
    subgraph Window["MyGo 主窗口 (支持自定义标题栏 + Vibrancy)"]
        subgraph Rail["独立最左侧窄 Rail 栏 (64px 常驻)"]
            AccList["账号 Avatar 列表 (左侧激活指示条 + 悬停 Tooltip + 右键菜单)"]
            AddAcc["+ 添加账号按钮"]
            BottomBtns["底部: 主题切换 / 全局与代理设置"]
        end

        subgraph Left["左栏: 会话列表 (SplitView Pane 1, 可拖拽调宽)"]
            Search["SearchField + 同步状态指示 + 未读筛选"]
            FolderTabs["Tabs / SegmentedControl (全部 / 私聊 / 群组 / 频道)"]
            DialogList["虚拟化 ui.List (Avatar + 标题 + 摘要 + 时间 + Badge)"]
        end

        subgraph Center["中栏: 聊天区 (SplitView Pane 2)"]
            ChatHeader["顶部栏 (对方头像/在线状态/成员数 + 搜索/信息按钮)"]
            MsgList["虚拟化 ui.List (可变高度气泡 / 日期分割线 / 底部跟随 / 向上翻页保位)"]
            ReplyBar["可选: 回复/编辑引用条"]
            Composer["多行 TextInput (Enter 发送 / Shift+Enter 换行) + 附件/拖拽上传"]
        end

        subgraph Right["右栏: 详情抽屉 (按需展开)"]
            PeerInfo["资料卡 / 群成员列表 / 共享媒体 GridView"]
        end
    end
```

**关键 UI 细节映射：**
- **最左侧窄 Rail 栏**：常驻 64px 宽度，纵向展示每个已登录账号的 `ui.Avatar`（当前激活账号左侧带高亮指示条、其余休眠账号以柔和态展示并保留上次已知未读数提示），悬停 `ui.Tooltip` 显示昵称与 `@username`，底部放置 `+ 添加账号` 与设置入口。
- **消息流滚动行为**：利用 MyGo `ScrollView` / `List` 的底部跟随（Following the end）和位置保持（Keeping the place）机制——新消息到来且用户在底部时自动平滑滚底；向上滚动触顶加载更早历史消息时保持当前视觉位置不跳动。
- **富文本消息实体（`MessageEntity`）**：将 Telegram 的 `Bold` / `Italic` / `Code` / `Pre` / `TextURL` / `Mention` / `Quote` / `Spoiler` 转换为统一富文本片段（`ui.Text` 富文本或内嵌代码块组件），支持链接点击打开与代码一键复制。
- **媒体与预览**：
  - 头像使用 `ui.Avatar`（未下载完时自动显示姓名首字母彩色占位，下载完成后无闪烁切换）。
  - 图片/GIF/视频分别使用 `ui.Image` 与 `ui.Video`；点击图片弹出全屏/窗口内灯箱 `ui.Dialog`；`.tgs` 动态贴纸后续可接入 MyGo 官方 `Lottie` 插件。
  - 文件消息显示文件名、体积、下载 `ui.ProgressBar`，完成后可点击用系统默认程序打开或“在访达/文件管理器中显示”。
- **快捷交互**：
  - `Cmd/Ctrl + 1..9` 快速切换 Rail 栏中的已登录账号；`Cmd/Ctrl + K` 呼出 `ui/command` 命令面板，支持模糊切换会话或快速切号。
  - 消息右键触发原生 `ui.ContextMenu`（回复、复制文本、转发、编辑、删除、置顶）。
  - 窗口支持直接拖入本地文件，弹出确认发送卡片并附带说明文字。

---

### 4.6 桌面原生能力集成

利用 MyGo 提供的跨平台桌面 API（均在 `App.WhenReady` 之后调用）：

- **系统通知与未读角标**：窗口非激活时，当前活跃账号收到非静音会话新消息即触发系统通知（点击通知激活窗口并跳转对应会话）；macOS Dock / Windows 任务栏角标实时同步当前活跃账号的未读总数。
- **系统托盘（Tray）**：支持关闭窗口最小化到托盘保持当前活跃账号的 MTProto 长连接，右键托盘菜单支持快速切换活跃账号、打开窗口或退出。
- **URL Scheme（Deep Link）**：注册 `tg://resolve?domain=...` 等深度链接，从浏览器点击 Telegram 链接可直接唤起本客户端，在当前活跃账号中打开对应群组或频道。
- **原生文件对话框与剪贴板**：发送附件和保存下载文件调用 `mygo.Dialog.Open` / `mygo.Dialog.Save`；支持直接 `Cmd/Ctrl+V` 粘贴剪贴板截图发送。

---

### 4.7 测试策略与 Mock 演示模式

由于 Telegram 登录需要真实手机号与 `API ID/Hash`，开发期应把 **可测试性** 作为一等公民：

1. **内置 `--mock` 多账号演示模式**：实现 `internal/backend/mock`，预置 2–3 个示例账号（如工作号、个人号）及各自独立的私聊/群组会话，模拟切号时的缓存秒开与差量补齐过程，无需真实账号即可完整体验 Rail 栏秒切、主题、快捷键和虚拟列表性能。
2. **无窗口 UI 单元测试（`ui.NewTester`）**：
   - 针对登录流程、Rail 栏多账号添加/切换/休眠/登出、会话切换、消息发送、未读清零、搜索过滤编写标准 `go test` 用例。
   - 断言 `Tester.Untracked()` 为空、`Tester.DisposedMemos()` 为空，以及 `Tester.Remakes()` 和 `Stats` 处于预算范围内，防止误写导致整树重建的性能回退。

---

## 5. 分阶段实施路线图

建议按 4 个清晰里程碑迭代推进，每个里程碑都产出可编译、可运行的二进制：

| 阶段 | 目标 | 核心交付内容 |
| --- | --- | --- |
| **Milestone 1：骨架、多账号 UI 与 Mock 闭环** | 跑通 MyGo Native UI 架构与多账号端到端交互 | 项目脚手架、领域模型、`AccountManager`（单活调度）、`Backend` 接口、多账号 `MockClient`、亮暗主题、独立最左侧窄 Rail 栏 + 双栏 `SplitView`、虚拟化会话列表与消息流、发送/搜索/切号快捷键、`ui.NewTester` 单测 |
| **Milestone 2：MTProto 多账号登录与基础通信** | 接入真实 Telegram 账号 | `gotd/td` 客户端集成、全局与账号级代理设置、手机号+OTP+2FA/QR 登录（含新增账号与独立登出）、按账号隔离的加密 Session 持久化、切号单活建连与 `updates.Manager` 差量补齐、真实会话列表与文本收发 |
| **Milestone 3：离线缓存与富媒体** | 达到日常可用水准 | 单账号独立 SQLite 全量缓存（切号零白屏秒开 + 会话/消息/Peer/UpdateState）、消息富文本实体渲染、回复/编辑/删除/已读回执、头像与图片/文件异步下载上传、拖拽发送、图片灯箱 |
| **Milestone 4：桌面打磨与打包分发** | 完善原生桌面体验与跨平台发布 | 系统通知与未读角标、托盘保活与快速切号、`Cmd+K` 命令面板、`tg://` Deep Link、群组信息抽屉、跨平台打包（macOS `.app`/`.dmg`、Windows `.exe`、Linux `.deb`/`.rpm`） |

---

## 6. 风险点与应对建议

1. **Go 1.27+ 工具链版本**：MyGo v1.0 明确要求 Go 1.27+，实施前需确认本地及 CI 环境的 Go 版本满足要求。
2. **Telegram 官方 `API ID` / `API Hash`**：需在 [my.telegram.org](https://my.telegram.org) 申请测试/自用凭证；切勿硬编码提交到公开仓库，应通过配置文件或环境变量读取。
3. **快速连续切号的防抖与资源回收**：仅活跃账号保活模式下，若用户用 `Cmd+1/2/3` 连续快速切换，频繁建立/断开 TCP/MTProto 连接易引发延迟或 `FLOOD_WAIT`；因此切号断开旧连接需加入短暂宽限（如 3 秒防抖）并确保旧 goroutine 与 SQLite 连接干净释放。
4. **MTProto 实体偏移量（UTF-16）**：Telegram `MessageEntity` 的 `Offset` 和 `Length` 按 **UTF-16 码元** 计算（而非 Go 字符串的 UTF-8 字节数），在中文和 Emoji 混排场景下必须显式做 UTF-16 ↔ rune/byte 换算，否则会出现高亮错位或截断乱码。
5. **大数据量媒体内存控制**：聊天高清图与头像需对已解码位图做尺寸缩放与共享内存 LRU 上限控制，切号时可按需回收非活跃账号的大图解码缓存，避免长时间运行后 GPU 纹理与内存持续增长。
