# Windows 服务端托盘图标设计

日期：2026-12-02
状态：已确认（待实现）

## 1. 背景与目标

Windows 服务端 `lanbox.exe` 目前是控制台程序：双击会挂一个黑窗口，日志和首次 admin 密码都只打印在
stdout 里，关掉窗口服务就没了。而 Windows 客户端 `lanbox-agent` 已经有完整的托盘体验
（`cmd/lanbox-agent/tray.go`，`fyne.io/systray`）。

目标：让 Windows 上的**服务端**和客户端一样常驻托盘 —— 无控制台窗口、右下角图标、菜单里完成
打开网页 / 复制地址 / 看状态 / 升级 / 退出。

### 目标

- 服务端在 Windows 上编译为 GUI 子系统程序（`-H windowsgui`），双击无黑窗
- 托盘常驻，图标体现服务状态（品牌图标 + 状态角标）
- 菜单覆盖：打开网页、复制访问地址、状态、打开数据目录/日志、开机自启、检查更新/升级/回滚、退出
- 无控制台后日志与首次密码仍然可达
- 重复双击不报错、不再起第二个实例，而是唤起浏览器
- 客户端的托盘图标同步换成同一套品牌图标

### 非目标

- 不做 macOS / Linux 桌面版托盘（Linux 服务端必须保持零第三方依赖）
- 不提供 `-console` / `AttachConsole` 调试参数（调试用 `go run ./cmd/lanbox`）
- 不做 Windows 服务（SCM）注册，仍然是登录用户会话里的常驻进程
- 不做命名互斥体单实例锁（允许不同端口/不同 config 起多个实例，见 §6.1）
- 不改托盘文案的语言（界面仍为中文，与客户端一致）

## 2. 关键决策

| 议题 | 结论 |
|---|---|
| 作用对象 | 只改服务端 `cmd/lanbox`；CLI 不做托盘 |
| 控制台窗口 | 隐藏（`-H windowsgui`），日志写文件 |
| 菜单粒度 | 完整版：状态 / 网页 / 地址 / 目录 / 日志 / 自启 / 更新 / 回滚 / 退出 |
| 开机自启 | 托盘菜单勾选项，写 `HKCU\...\Run`，默认关闭 |
| 首次密码 | 写 `%AppData%\lanbox\initial-admin-password.txt` + 自动开浏览器 + 托盘「复制初始密码」 |
| 重复双击 | 探测 `127.0.0.1:<port>/api/healthz`，确认是本机 lanbox 就开浏览器并退出 |
| 日志 | `%AppData%\lanbox\server.log`，2MB × 2 轮转 |
| 更新/重启 | 复用 `internal/updater` 与现有自重启流程；重启期间托盘短暂消失 |
| 托盘图标 | 品牌图标（无状态角标）；状态显示在右键菜单第一行与 tooltip |
| 状态信息 | 版本、运行时长、内容/未取走/附件条数、监听地址；由 `app.Info` 提供 |

## 3. 架构与代码落点

### 3.1 新增包

**`internal/trayicon`** —— 纯 Go、跨平台、可单测。

```go
type Status int // None / OK / Busy / Error

// Render 返回指定尺寸的品牌图标；status 非 None 时在右下角叠加状态点。
func Render(size int, status Status) image.Image

// ICO 把多个尺寸打包成一个 ICO（sizes 为空时用 16/20/24/32）。
func ICO(status Status, sizes ...int) []byte
```

- 画法从 `tools/buildfpk/main.go` 的 `renderIcon` / `insideRounded` / `blend` 迁入；
  `tools/buildfpk` 改为调用 `trayicon.Render(size, trayicon.None)`，删掉本地实现
- 颜色常量：绿 `#22c55e`、黄 `#eab308`、红 `#ef4444`（与现客户端一致）

**`internal/winclip`** —— 已有剪贴板读取实现，本次只补一个导出函数：

```go
// WriteText 把纯文本放进剪贴板（CF_UNICODETEXT）。
func WriteText(s string) error
```

- 与 `Read()` 共用同一套 `OpenClipboard` / `GlobalAlloc` 辅助函数（`api_windows.go`）
- 非 Windows 的 `stub_other.go` 里返回 `errors.New("仅支持 Windows")`

**`internal/logfile`** —— 带大小轮转的 `io.Writer`。

```go
// Open 打开 path 追加写；写满 max 字节后把 path 轮转为 path.1（旧的 .1 删除）。
func Open(path string, max int64) (*Writer, error)
func (w *Writer) Write(p []byte) (int, error)
func (w *Writer) Close() error
```

- 逻辑来自 `cmd/lanbox-agent/win_windows.go` 的 `rotateWriter`，语义保持不变
  （单文件 2MB，`.1` 只留一份，打开时按现有文件大小续算）
- 客户端改为使用该包，删除 `win_windows.go` 里的重复实现

### 3.2 服务端新增文件

| 文件 | 构建约束 | 内容 |
|---|---|---|
| `cmd/lanbox/tray_windows.go` | `windows` | 托盘实现：菜单、状态轮询、shell 调用 |
| `cmd/lanbox/tray_other.go` | `!windows` | 空实现，保持非 Windows 行为不变 |
| `cmd/lanbox/win_windows.go` | `windows` | 单实例探测、打开浏览器、注册表自启、错误消息框 |
| `cmd/lanbox/win_other.go` | `!windows` | 同名函数的空实现（探测恒为「未发现」、`reportInfo` 走 stdout 等） |
| `cmd/lanbox/log_windows.go` | `windows` | logger 指向 `%AppData%\lanbox\server.log`；首次密码与 `-reset-admin-password` 写文件 |
| `cmd/lanbox/log_other.go` | `!windows` | 保持现状：stdout + 现有 `printPasswordBox` |

跨平台共享的接口（在 `main.go` 里调用，实现按平台分文件）：

```go
// 日志：返回 logger、日志文件路径（非 Windows 为空）与关闭函数。
func setupServerLog() (*log.Logger, string, func())

// 首次密码 / 重置密码：console 打印（非 Windows）或写文件 + 消息框（Windows），
// 返回密码文件路径（非 Windows 为空）。
func reportPassword(title, pw string) (passwordFile string, err error)

// 单次命令结果：Windows 弹消息框，其它平台打到 stdout。
func reportInfo(title, msg string)

// 密码文件位置（非 Windows 为空）。
func initialPasswordPath() (string, error)

// 单实例：若本机同端口已有 lanbox 在跑，打开浏览器并返回 true。
func alreadyRunning(cfgPath string) bool

// 托盘：启动并返回退出信号通道与关闭函数。
func startTray(a *app.App, passwordFile string) (quit <-chan struct{}, closeFn func())

// 致命错误提示：Windows 弹消息框，其它平台打到 stderr。
func reportFatal(msg string)
```

### 3.3 修改点

**`cmd/lanbox/main.go`**

1. `run()` 开头：`if alreadyRunning(*cfgPath) { return nil }`
2. logger 改为 `setupServerLog()`
3. `a.Start()` 失败：`reportFatal(...)` 后返回错误（退出码 1）
4. 密码：`if pw := a.AdminPassword(); pw != "" { passwordFile, _ = reportPassword("已创建管理员账号 admin", pw); openBrowser(...) }`
5. `a.Start()` 之后启动托盘，`select` 增加 `case <-quit:`
6. 三处退出路径（信号 / 重启 / 托盘退出）统一：先 `trayClose()`，再 `a.Shutdown()`
7. 收到信号与托盘退出时关闭日志文件

**`internal/app/app.go`**

- `Info` 增加字段（不影响 JSON 使用方，`Info` 只在本进程内传递）：

  ```go
  Stats     store.Stats // 与 Info 其它字段共用 3 秒缓存快照里的计数
  StartedAt time.Time
  DataDir   string
  LogPath   string // 来自 Options.LogPath，宿主不填则为空
  ```

  说明：`Info` 现有 3 秒缓存，`Stats()` 本身是内存统计（`len(s.index)`）加一次目录遍历，
  放进 `buildInfo` 不会造成明显开销。`LogPath` 通过 `Options` 传入（`cmd/lanbox` 在构造
  `app.New` 之前就已确定日志路径），不改动 `App` 的可变状态。

- 新增更新包装（`a.update == nil` 时返回 `updater.ErrNotSupported`）：

  ```go
  func (a *App) UpdateState() (updater.State, bool)
  func (a *App) CheckUpdate(ctx context.Context) (updater.State, error)
  func (a *App) ApplyUpdate(ctx context.Context, version string) (updater.State, error)
  func (a *App) RollbackUpdate() (updater.State, error)
  ```

  不直接暴露 `*updater.Manager`，避免宿主拿到 `Apply` 之外的能力（如替换自身路径）。

**`cmd/lanbox/probe.go`**（无构建标签，便于在 Linux CI 上单测）

```go
// probeLanbox 请求 baseURL/api/healthz，确认对方是 lanbox 实例。
func probeLanbox(baseURL string, timeout time.Duration) bool
```

- 跳过证书校验（自签场景），只接受 `{"ok":true,"name":"lanbox"}`
- `alreadyRunning(cfgPath)` 在 Windows 上负责 `config.Load` 取端口并调用它，然后开浏览器

**`cmd/lanbox-agent/tray.go`**

- 删除 `makeTrayIcon`，改用 `trayicon.ICO(status)`；`update()` 里的三种颜色映射保持不变
  （`iconGreen/iconYellow/iconRed` 换成 `trayicon.OK/Busy/Error`）
- 行为不变：仍是「关闭窗口最小化到托盘」，菜单项不变

## 4. 托盘交互

### 4.1 菜单结构

```
lanbox v1.2.3 · 运行 2 小时          [禁用状态项]
内容 12 · 未取走 3 · 附件 40         [禁用状态项]
──────────────────────
打开网页
复制访问地址 ▸  https://127.0.0.1:10725
                https://192.168.1.9:10725
                http://192.168.1.9:10726（明文）
                https://lanbox.local:10725（mDNS）
打开数据目录
打开日志
开机自启 ☑
──────────────────────
检查更新 / 升级到 v1.2.4 / 正在升级 42%
回滚到上一版本                       [仅有 .old 时显示]
──────────────────────
退出
```

- 「复制访问地址」子项按 `Info.Addrs` → `Info.HTTPAddrs` → mDNS 拼接，
  点击后调 `winclip.WriteText` 写剪贴板
- 「打开网页」优先 `https://127.0.0.1:<port>`；「打开数据目录」用 `explorer.exe`；
  「打开日志」用 `notepad.exe <path>`（不依赖文件关联）
- 状态项与 tooltip 每 5 秒刷新一次（`Info()` 自带 3 秒缓存，开销可忽略）
- tooltip：`lanbox v1.2.3 · 运行中`，异常时追加一行错误原因

### 4.2 状态与图标

| 状态 | 角标 | 触发条件 |
|---|---|---|
| OK | 绿 | 服务运行中（`a.Running()` 为真） |
| Busy | 黄 | 升级进行中（`State.Updating`）/ 升级完成等待重启 |
| Error | 红 | 服务未运行或监听异常 |

图标尺寸 16 / 20 / 24 / 32 打进同一个 ICO，由 Windows 按 DPI 选择。

### 4.3 更新与重启

- 托盘轮询 `a.UpdateState()` 每 1 秒（只在 `EnableUpdate` 为真时）
- 「检查更新」→ 后台 goroutine 调 `CheckUpdate`，完成后按钮文案变为「升级到 vX」
- 「升级到 vX」→ `ApplyUpdate(ctx, latest)`；管理器下载、校验、替换后调用 `OnRestart`
  → main 的 `restartCh` → 托盘关闭 → `Shutdown()` → `restartProcess()`
- 「回滚」→ `RollbackUpdate()`，成功后同样走重启
- 失败（网络、校验、权限）时在 tooltip 与状态项里显示原因，日志同时记录；
  菜单恢复为「检查更新」

### 4.4 退出

「退出」→ 关闭托盘图标 → `a.Shutdown()` → 关闭日志 → 退出码 0。
`Ctrl+C` / `SIGTERM`（从终端启动时）保持现状，同样先关托盘。

### 4.5 无桌面会话时降级

托盘依赖交互式桌面（非 Session 0）。若在计划任务 / 无桌面会话中启动，`systray.Run`
可能拿不到窗口站：此类情况下记录一条 warn 后继续服务（相当于无托盘的服务端），
不得因此阻止 `a.Start()`。判断方式：托盘启动放到 `Start` 之后，且托盘 goroutine
独立失败不影响主流程。

## 5. 图标

- 底图：近黑圆角方块 + 两条白色圆头横线（与 `web/favicon.svg` 一致，4× 超采样抗锯齿）
- 角标：右下角直径约 40% 边长的圆点，外圈 1px 深色描边 + 1px 浅色外环，
  保证在浅色/深色任务栏与 Windows 高对比度下都可辨认
- 16px 尺寸下角标仍清晰（16px 用略大的角标占比），不会糊成一团
- 客户端与服务端共用同一渲染函数，避免两个程序图标不一致

## 6. 启动流程

### 6.1 单实例探测（重复双击）

```
config.Load(cfgPath) → 取生效 listen 的端口
  ↓（端口为 0 或解析失败则跳过探测）
GET https://127.0.0.1:<port>/api/healthz   （700ms 超时，跳过证书校验）
  ↓ JSON 解析成功且 name == "lanbox"
打开默认浏览器到 https://127.0.0.1:<port> → exit 0
```

- 使用 `config.Load`（含网页覆盖与环境变量），与真正启动的配置一致
- 探测失败、超时、返回非 lanbox：继续正常启动。若端口随后被非 lanbox 程序占用，
  走 §6.3 的错误路径
- 不做互斥体：用户仍可用不同 `-config`（不同端口）跑多个实例

### 6.2 首次启动

1. 创建 admin 账号（现有逻辑不变）
2. 密码写入 `%AppData%\lanbox\initial-admin-password.txt`，内容含用户名、密码、重置命令
3. 服务启动成功后打开默认浏览器到 `https://127.0.0.1:<port>`
4. 托盘菜单「复制初始密码」：文件存在时显示，点击复制密码本体
5. 后续重启：文件已存在则不重写、不重复开浏览器（只有 `AdminPassword()` 非空才触发）

### 6.3 启动失败

端口被占、证书损坏、data 目录不可写等：`reportFatal` 在 Windows 上弹一次
`MessageBox`（`MB_ICONERROR`），标题 `lanbox 启动失败`，内容为错误原因 + 日志路径；
同时错误已写入日志。然后退出码 1。非 Windows 维持 stderr 输出。

### 6.4 单次命令（`-version` / `-reset-admin-password` / `-rollback`）

GUI 子系统下 cmd 不会接管控制台，双击时 stdout 会静默丢失。实现上先看 stdout 是否可用
（控制台构建、管道、重定向都算），可用就照常打印，不可用才换消息框：

| 命令 | Windows 行为 | 非 Windows |
|---|---|---|
| `-version` | `MessageBox`（信息图标，标题 `lanbox`） | 保持 `fmt.Printf` |
| `-reset-admin-password` | 写密码文件（同 §6.2）+ `MessageBox` 显示新密码 | 保持 `printPasswordBox` |
| `-rollback` | 成功/失败都用 `MessageBox` 显示结果 | 保持 `fmt.Printf` |

实现方式：`printPasswordBox` / 命令结果输出统一走两个平台相关函数：

```go
func reportInfo(title, msg string)        // Windows: MessageBox；其它: stdout
func reportPassword(title, pw string) (string, error) // 返回密码文件路径
```

## 7. 构建

- `Makefile`：
  - 新增 `WIN_GUI := -H windowsgui`
  - `windows` 目标里**服务端**链接参数用 `"$(WIN_GUI) $(LDFLAGS)"`；CLI 与 agent 不变
  - `dist` 目标里 Windows 服务端同理（`$$os` 为 windows 时追加）
  - 宿主为 Windows 的 `make build`：`ifeq ($(HOST_OS),windows)` 时服务端加 `WIN_GUI`
- `build-windows.ps1`：服务端 target 的 `LdFlags` 改为 `"$ldflags -H=windowsgui"`；
  CLI/agent 不变
- `.github/workflows/ci.yml` Windows 档新增一条服务端 GUI 链接验证：

  ```powershell
  go build -ldflags "-H windowsgui" -o NUL ./cmd/lanbox
  ```

- 不新增第三方依赖：`fyne.io/systray` 与 `golang.org/x/sys` 已在 `go.mod`

## 8. 测试

### 自动化

- `internal/trayicon`：
  - ICO 目录项数量与尺寸集合正确、偏移与字节数自洽
  - `Render(32, OK)` 右下角存在绿色像素；`Render(32, None)` 同位置不是绿色
  - 三档状态颜色互不相同
- `internal/logfile`：
  - 写到阈值触发轮转，旧内容落到 `.1`
  - 关闭后重新打开继续追加、大小续算
  - 写入超过阈值的大块数据不会死循环
- 单实例探测（`cmd/lanbox/probe_test.go`，跨平台）：
  - 用 `httptest.NewTLSServer` 返回 `{"ok":true,"name":"lanbox"}` → 命中
  - 返回 `name:"other"` / 404 / 连接超时 → 不命中
- `internal/app`：
  - `Info` 的 `Stats` / `StartedAt` / `DataDir` 有值
  - `EnableUpdate=false` 时 `UpdateState` 返回 `supported=false`，其余三个包装返回
    `updater.ErrNotSupported` 而不是 panic
- 编译矩阵：`make check`、`GOOS=windows go build -ldflags "-H windowsgui" ./cmd/lanbox`、
  `GOOS=linux go build ./cmd/lanbox`（确认 Linux 侧没有引入 windows 依赖）

### 手动验收（Windows）

1. 双击 exe：无黑窗、托盘出现、浏览器打开登录页、`server.log` 有内容
2. 再双击：只打开浏览器，任务管理器里仍只有一个进程
3. 逐项点菜单：打开网页、复制四种地址并粘贴核对、打开数据目录、打开日志
4. 网页改 `listen` 后「立即重启」：托盘先消失再出现，服务恢复
5. 托盘「检查更新 → 升级」：进度变化、重启后版本号更新；「回滚」能换回
6. 勾选开机自启 → 注销重登 → 托盘自动出现；取消后注册表项消失
7. 100% 与 150% 缩放下图标角标可分辨
8. 先用其它程序占住 10725：启动应弹错误消息框，而不是静默退出

## 9. 文档

- `README.md` Windows 章节：改为「无控制台 + 托盘常驻」，补充日志/初始密码路径、
  托盘菜单一览、开机自启、单实例行为、`go run ./cmd/lanbox` 调试口
- `README.md` Windows 客户端章节：说明图标已统一为品牌图标（菜单与行为未变）
- `TODO.md`：勾掉本次 brainstorming checklist

## 10. 风险与取舍

- **托盘实现无法在 Linux CI 上单元测试**：只能靠 Windows 编译验证 + 手动验收；
  纯逻辑（图标、轮转、探测）拆到可测试的包来降低风险
- **GUI 子系统后日志与错误不可见**：靠文件日志 + 首次密码文件 + 启动失败消息框兜底
- **升级/重启期间托盘图标会消失**：进程模型决定，无法避免；先 `systray.Quit()` 减少幽灵图标
- **`%AppData%` 下的初始密码文件长期存在**：与 fnOS 包行为一致，登录后用户可自行删除；
  README 会说明
- **托盘依赖交互式桌面会话**：计划任务 / Session 0 下托盘不可用，按 §4.5 降级为无托盘服务
- **客户端图标变更影响已发布外观**：已确认接受
