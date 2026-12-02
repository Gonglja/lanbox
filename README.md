# lanbox

一个跑在 Linux 小主机上的**文件与消息共享服务**：任一端打开网页发布文字和文件，另一端打开同一个网页取走，反之亦然。两端权限对等，都能发布、查看、下载、标记已取走、删除。

- 单个静态二进制，**服务端与 CLI 零第三方依赖**（`go.sum` 里的依赖只用于 Windows 客户端），无需 Docker、数据库、Node
- HTTPS 单端口，未配置证书时自动生成自签证书
- **可选明文 HTTP 端口**（`http_listen`，默认关闭）：与 HTTPS 端口功能等价，共享同一套接口与数据；明文端口用独立会话 Cookie（HTTPS 用 `__Host-sid`，明文用 `sid`），两侧各登录一次
- 每条内容标注**发布者与来源 IP**
- 附件流式落盘（内存占用与文件大小无关），支持 Range 断点下载
- 附件保留上传时的相对路径（目录上传/下载），`GET /api/items/<ID>/zip` 可一键打包（不压缩、不支持断点续传）
- 图片与视频在时间线内直接预览：缩略图/首帧 + 全屏查看（视频可播放，支持 Range）
- 消息正文支持 Markdown（标题、列表、表格、代码块、引用、链接等），发布区可切换预览；原始 HTML 一律当文本
- 实时刷新（SSE），另一端发布后 1 秒内出现
- 时间线按本地日期分组（今天 / 昨天 / 日期），相对时间随停留自动刷新
- 侧栏「状态」页显示服务版本、运行时长、内容与附件统计；管理员另有用户数、磁盘剩余、监听地址、存储路径、mDNS 状态与在线更新入口（每 5 秒自动刷新）
- 桌面端侧栏可收成 68px 图标栏；管理页占满主内容区、左侧栏保留（宽屏设置两列）
- 侧栏底部账号行弹出菜单（memos 风格）：外观（二级菜单，四档主题）/ 管理 / 退出登录；`Esc`、点外部、方向键均可用
- 独立账号 + 会话过期 + 登录限速
- 另有**纯 web 客户端**（`client/`，可打成单文件 HTML）：任意浏览器填「服务器地址 + 账号」即可收发，视觉与服务端网页一致，零安装、零构建
- **手机扫码即连**：服务端 Web UI 侧栏「扫码连接」与状态页都能出连接二维码（服务端自写 QR 编码器，零依赖），手机相机扫一下就能打开
- **局域网发现**：客户端可探测 `.local` 名称（走系统 mDNS 解析），连上一台后还能让服务端列出网内所有实例
- **在线更新**：服务端与 Windows 客户端都能查新版本、一键升级（SHA256 + 魔数双重校验、旧版本留作 `.old`）并按需回滚；静默检查默认关闭、可在设置里开启，升级永远需要人点
- **飞牛 fnOS 应用包**：`make fpk` 直接产出 `.fpk`，在 fnOS 应用中心「手动安装」后像原生应用一样启停、查看日志（见下文）

## 快速开始

```bash
# 1. 编译本机架构（需要 Go 1.25+，仅标准库）
make build          # 等价于 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=..." -o lanbox ./cmd/lanbox

# 2. 直接运行（默认监听 :10725，数据在 ./data；10725 无需 root）
./lanbox

# 3. 首次启动会打印 admin 的随机密码，请立即保存
#    然后浏览器打开 https://<小主机IP>:10725
```

### 明文 HTTP 端口（可选）

默认只开 HTTPS。要在信任的内网里免掉证书信任，可在 `config.json` 或网页「设置 → 网络与证书」填：

```json
{ "http_listen": ":10726" }
```

- 留空即关闭；不能与 `listen` 同端口；改后需重启（也可用环境变量 `LANBOX_HTTP_LISTEN`）。
- 发布、下载、预览、SSE、管理操作在明文端口上同样开放，界面上会提示「当前为明文连接」。
- 明文端口用独立的会话 Cookie 名，和 HTTPS 会话互相隔离；升级到含此功能的版本后需重新登录一次。
- mDNS 会在 TXT 里附 `http=<端口>`，`lanbox-cli discover` 与 Windows 客户端会同时列出两条地址。

## 命令行客户端 lanbox-cli

`make dist` 同时产出 `lanbox-cli-<os>-<arch>`（与服务端相同的 4 个平台）。放进 PATH 后：

```bash
# 登录（服务地址与密码；自签证书用 -ca 或 -insecure）
LANBOX_PASSWORD='...' lanbox-cli login -s https://192.168.1.9 -u admin
# 密码来源优先级：LANBOX_PASSWORD 环境变量 > 管道 stdin > 终端无回显提示

# 发布文字 / 文件 / 整个目录
echo "给同事的一句话" | lanbox-cli put -
lanbox-cli put 报告.pdf -m "同事收"
lanbox-cli put -r ./素材 -m "素材目录"      # 目录必须显式 -r

# 查看与取回
lanbox-cli ls -n 20
lanbox-cli status                 # 服务/身份/内容与附件统计；管理员另有磁盘、用户数、存储路径、mDNS
lanbox-cli files <ID>
lanbox-cli get <ID> -o ./收件               # 按相对路径还原目录（单附件无目录时直接落到 basename）
lanbox-cli get <ID> --zip ./all.zip         # 整条内容打包（已存在需 --force）
lanbox-cli get <ID> --resume -o .           # 单文件断点续传（目标已存在时仍需 --force）

# 在线更新（升级与回滚需要管理员；非交互环境要加 --yes）
lanbox-cli update                # 看当前/最新版本与上次检查时间
lanbox-cli update --check        # 立即检查
lanbox-cli update --apply --yes  # 升级并重启服务
lanbox-cli update --rollback --yes

# 其他
lanbox-cli taken <ID>            # 标记已取走（--undo 撤销）
lanbox-cli rm <ID>
lanbox-cli rm-file <ID> <FID>
lanbox-cli logout
```

- 退出码：`0` 成功、`1` 一般错误、`2` 用法错误、`3` 网络/证书错误、`4` 认证或会话问题。
- 会话保存在 `~/.config/lanbox/session.json`（0600，可用 `XDG_CONFIG_HOME` 改位置；Windows 上是 `%AppData%\lanbox\session.json`）。**会话不保存 TLS 选项**，所以每条命令都要重复 `-ca`/`-insecure`；也可以把 `data/tls/cert.pem` 导入系统信任库，之后就不必再传。
- 全局选项可写在子命令前后：`lanbox-cli -s https://host ls` 等价于 `lanbox-cli ls -s https://host`（省略端口时默认用 10725）。

## Windows 客户端 lanbox-agent

桌面端常驻程序：托盘图标 + 独立窗口，**剪贴板自动上传**，不用每次开浏览器。

- **mDNS 发现**：「发现局域网服务器」列出实例与证书指纹，选中即按 TXT `fp=` 固定证书；手填地址时可先「获取证书指纹」再勾选信任
- **剪贴板自动上传**：文本（`CF_UNICODETEXT`）、资源管理器复制的文件/文件夹（`CF_HDROP`）、截图（`CF_DIB`→PNG），三类各有独立开关
- **手动发送**：窗口内输入消息、选文件、选文件夹，或把文件/文件夹直接拖进窗口
- **Markdown 与 Web UI 一致**：消息输入按 Markdown 写，工具条「眼睛」按钮在编辑框下方展开只读预览（同一个 `renderMarkdown`，本机上传记录的正文也按 Markdown 渲染；超过 8 KB 的正文在记录里只预览开头）
- **可暂停/可关闭**：暂停状态持久化；关闭监听时完全不读取剪贴板
- **断线自动重连**：空闲时每 30 秒探活一次 `/api/me`，连续 2 次网络失败才判断线，之后按 2s→5s→10s→20s→30s→60s 退避重连；会话过期用保存的密码自动重登（每分钟最多一次，避开服务端登录限速）；没保存密码、证书指纹不符或连续 3 次认证失败则停手等手动登录。重连中顶部提示条显示倒计时，状态点与托盘图标同步变黄/变红
- **主题与 Web UI 一致**：顶栏调色板图标可选「跟随系统 / 亮色 / 暗色 / 纸张」，同一套设计令牌与 `lanbox.theme` 键
- **固定窗口**：456×720，标题栏只有最小化与关闭（不可拖动缩放）
- **托盘常驻**：关闭窗口默认最小化到托盘（剪贴板继续工作），托盘菜单可打开窗口 / 暂停 / 立即上传剪贴板 / 检查更新 / 退出；图标与服务端统一为品牌图标 + 状态角标（绿=监听中、黄=暂停/重连、红=未登录/断开）
- **在线更新**：托盘与设置页「关于与更新」都能查新版本并升级；升级后自动拉起新实例（旧进程退出、设置与会话保留），出问题可在托盘里一键回滚
- **会话与 CLI 共用**：`%AppData%\lanbox\session.json` 双向兼容，CLI 登录过就直接复用；首次从 CLI 会话恢复时会固定当时的证书指纹（TOFU）

配置在 `%AppData%\lanbox\agent.json`（客户端设置页可改），日志在 `%AppData%\lanbox\agent.log`（2MB × 2 轮转，记录了每次跳过剪贴板的原因）。密码用 Windows DPAPI（当前用户作用域）加密保存，可在设置里关掉「记住密码」。

| 配置项 | 默认 | 说明 |
|---|---|---|
| `clipboard.enabled` | `true` | 总开关 |
| `clipboard.paused` | `false` | 暂停（重启保持） |
| `clipboard.text` / `.files` / `.images` | `true` / `true` / `false` | 三类独立开关 |
| `clipboard.dedupe_seconds` | `30` | 去重窗口，0 = 不去重 |
| `clipboard.max_text_bytes` | `1048576` | 文本上限 |
| `clipboard.max_image_mb` | `5` | 图片上限 |
| `clipboard.max_total_mb` / `.max_files` | `2048` / `500` | 单条附件总量/数量上限 |
| `clipboard.text_prefix` | 空 | 自动上传时附加的说明前缀（留空=原样上传） |
| `app.autostart` | `false` | 开机自启（`HKCU\...\Run`） |
| `app.close_to_tray` | `true` | 关闭窗口=隐藏到托盘 |
| `app.history_size` | `50` | 窗口内保留的本机记录条数（内存，重启清空） |
| `app.remember_password` | `true` | DPAPI 保存密码，会话过期自动重登 |

剪贴板决策顺序（前一条命中即停止）：总开关/暂停/未登录 → 带 `Clipboard Viewer Ignore` 格式（密码管理器）→ 300ms 去抖 → 有文件就按文件传（不再把文件名当文本）→ 去重窗口 → 文本/图片上限 → 文件存在性与数量/总量上限（文件夹递归、不跟随符号链接）。

上传失败：网络错误退避重试 3 次（2s/10s/30s）；`401/403` 自动用保存的密码重登一次；`413`/`507`/证书错误不重试，直接显示服务端原因。成功记录可「撤回」（同时删除服务端内容）。

构建：

```bash
make agent     # 本机（Windows）产出 ./lanbox-agent.exe
make windows   # 产出 dist/lanbox-agent-windows-{amd64,arm64}.exe
```

依赖 `github.com/wailsapp/wails/v2@v2.10.2`（Windows 上无 CGO）与 `fyne.io/systray`，需要 WebView2 运行时（Win11 自带，Win10 一般随 Edge 安装）。首次 `go mod download` 若访问 proxy.golang.org 超时，可临时用 `GOPROXY=https://goproxy.cn,direct`。

限制：仅 Windows 10 1803+ / Windows 11；本机历史只存在内存；图片自动上传默认关闭（截图噪声大）。

## 纯 web 客户端

不想装 agent、也不想开 CLI 的设备（手机、借来的电脑、平板）用这个：一个静态页面，
填「服务器地址 + 账号密码」就能收发。界面与服务端网页完全一致（同一份 `style.css`、
Markdown 渲染、图片/视频预览、四档主题），只是去掉了管理面板与状态页。

```bash
make client        # 产出 dist/lanbox-client.html（单文件，约 180KB）
```

- **单文件分发**：`lanbox-client.html` 直接双击（`file://`）就可用，也可以丢到任意静态托管
  （NAS、GitHub Pages、内网 nginx）——页面里没有任何外部资源引用
- **开发期**：在仓库根目录 `python3 -m http.server`，打开 `/client/` 即可（直接复用 `web/` 的模块）
- 首次连接自签证书的服务器：先在新标签页直接打开 `https://<服务器地址>`，选择「继续访问」，
  再回到客户端登录（浏览器不会为跨域请求单独放行未信任的证书）
- 地址栏可省略协议与默认端口：`192.168.1.9` 会补成 `https://192.168.1.9:10725`
- 服务器地址、令牌、用户名存在 `localStorage`（`lanbox.client.*`），下次打开自动续连
- **服务器簿**：连过的服务器记在 `lanbox.client.servers`（最多 12 条，最近使用优先），连接页下方点一下就填地址
- 顶栏徽标点开是「服务器与局域网」面板：「发现其他实例」（服务端真 mDNS 浏览）、「断开并切换」；二维码只在服务端 Web UI 展示，客户端不重复画

### 怎么加一台服务器

| 方式 | 说明 |
|---|---|
| **扫码添加** | 服务端 Web UI 侧栏「扫码连接」（或「状态」页的「手机扫码连接」卡片）里有二维码。客户端扫码（Android Chrome 等支持 `BarcodeDetector`；桌面 Chrome 与 iOS Safari 没有，会退回粘贴地址），扫到后自动探测 `/api/healthz` 并记进服务器簿 |
| **发现局域网** | 浏览器拿不到原始组播，只能请系统解析器解析 `.local`：客户端会探测 `https://lanbox.local:10725` 以及服务器簿里出现过的 `.local` 名与端口。macOS/iOS/Android/Linux 原生支持，Windows 视版本 |
| **发现其他实例** | 已连上一台时点顶栏徽标 →「发现其他实例」，由**服务端**做真正的 mDNS 浏览（同 `lanbox-cli discover`），列出全网的实例、地址与证书指纹 |
| **手动** | 地址栏直接填 `host` / `host:10725`，协议可省略 |

### 跨域与令牌

客户端与服务端**不同源**（甚至 `file://`），因此服务端为 `/api/*` 开放了 CORS，并新增了
Bearer 令牌通道：

- 登录响应**只在跨域请求时**在响应体里返回 `token`；同源网页继续用 `HttpOnly; Secure; SameSite=Lax`
  的 `sid` cookie，响应体与以前完全一致
- 跨域请求必须带 `Authorization: Bearer <token>`；`<img>` / `<video>` / `<a download>` / `EventSource`
  设不了请求头，改用 `?token=`，而服务端**只对 GET/HEAD** 接受查询串令牌（写操作仍必须带请求头）
- CORS 不设 `Access-Control-Allow-Credentials`：跨站页面永远拿不到 `sid` cookie，本地能力完全取决于
  它能否拿到显式令牌；`POST /api/login` 与带 `Authorization` 的请求跳过 Origin 同源校验，
  其余不安全方法的中 CSRF 校验保持原样
- 退出登录即作废会话；令牌不会写进访问日志（只记路径，不记查询串），`Referrer-Policy: no-referrer` 已在全局生效
- 想收紧的话，可以在反向代理上对不在白名单里的 `Origin` 直接返回 403（同源网页不受影响）

## Android App（服务端 + 客户端一体）

一个 APK 里既有服务端也有客户端：手机既当共享盘，也能自己收发。**打开 App 首页就是 lanbox 页面**，
控制台收在右下角齿轮里。

- 打开 App 自动拉起服务（前台 Service + 常驻通知），首页 WebView 直连 `https://127.0.0.1:10725`
- WebView 只对回环地址放行，且必须与本机证书指纹一致；登录用一次性回环令牌免密换会话，用户全程不见密码
- 其它设备（PC / 平板 / 另一台手机）用浏览器访问 `https://<手机IP>:10725`，首次需信任自签证书
- 右下角齿轮进「设置」：服务开关、访问地址（可复制）、开机自启、电池优化白名单、运行日志、清空数据

**构建**（前置：JDK 17–21、Android SDK platform 35、NDK 27；不需要 gomobile）

```bash
make android-keystore   # 只需一次：生成 android/lanbox-release.jks + keystore.properties（务必备份）
make android            # 编 liblanbox.so → 打 release APK → dist/lanbox-android.apk
make android-env        # 只检查前置，缺什么报什么
```

`make android` 会先跑 `android-env`，再用 NDK 的 clang 编 `mobile/jni`（`-buildmode=c-shared`），
最后交给 Gradle（Gradle 8.13 + AGP 8.7.3 + Kotlin 2.0.21，`minSdk 26` / `targetSdk 35`，仅 `arm64-v8a`）。
没有 `android/keystore.properties` 时退回 debug 签名，产物叫 `lanbox-android-debug.apk`（**无法覆盖安装正式版**）。

**安装**：`adb install dist/lanbox-android.apk`；小米等 ROM 需在开发者选项里打开「USB 安装」。

| 项 | 取值 | 说明 |
|---|---|---|
| 端口 | **固定 10725** | 443 需要 root，普通应用绑不上；所以手机端不会用 443 |
| 数据目录 | `Android/data/top.glj0.lanbox/files/lanbox` | 应用私有，卸载即清；网页可改的配置写在这里 |
| 固定字段 | `listen` / `data_dir` / `tls.*` / `min_free_disk_mb=512` / `max_file_size_mb=512` | 网页改这些会返回「字段由 App 固定」 |
| mDNS 名 | `lanbox-<androidId 后 4 位>` | 同一局域网多台手机不撞名 |
| 保活 | 前台 Service（`dataSync`）+ WakeLock + WifiLock + MulticastLock | 息屏后仍可被访问；建议加电池白名单 |
| 下载 | WebView 里的附件由 App 自己下到 `Android/data/.../files/Download` | 系统 DownloadManager 不认自签证书 |

已知限制：

- 仅 `arm64-v8a`（2016 年后的手机基本都是）
- 不做自动清理：靠 `min_free_disk_mb=512` + `max_file_size_mb=512` 两道限制兜底
- 开机自启在 Android 15+ 可能被系统拒绝（`dataSync` 类型的后台启动限制）；被拒时打开 App 会自动恢复服务
- 手机自签证书，其它设备首次访问需要手动信任；想省事可以在手机上换用受信任证书（把 pem 放进数据目录并改配置）

## 飞牛 fnOS 应用（fpk）

`make fpk` 会把 Linux 版服务端打成飞牛 fnOS 原生的 `.fpk` 安装包（无需 Docker，纯静态二进制）：

```bash
make fpk        # dist/lanbox-fpk-x86.fpk（x86_64）与 dist/lanbox-fpk-arm.fpk（ARM64）
make dist       # 其它产物之外一并产出上面两个 fpk
```

安装：fnOS「应用中心 → 手动安装」选对应架构的 `.fpk`（`uname -m` 是 `aarch64` 就选 `-arm`）。
包由仓库自带的纯 Go 打包器 `tools/buildfpk` 生成（`deploy/fpk/` 是模板），**未签名**，适合本地/内网安装。
要上架应用中心，先准备已替换版本号/放入二进制的暂存目录，再交给官方 `fnpack` 签名打包：

```bash
go run ./tools/buildfpk -stage dist/fpk-x86 -bin dist/lanbox-linux-amd64 -platform x86 -version 1.2.3
fnpack build --directory dist/fpk-x86 --key developer.key --cert developer.crt
```

| 项 | 取值 |
|---|---|
| 桌面入口 | 点应用图标用新标签页打开 `https://<NAS>:10725/`（`type: url`；自签证书不能嵌 iframe） |
| 端口 | 固定 `10725`（manifest `service_port`；被占用时应用中心会拒绝启动） |
| 配置 | `/vol*/@appconf/lanbox/config.json`（首次启动自动生成，网页「管理」里改的也写在这里） |
| 数据 | `/vol*/@appdata/lanbox/data/`（内容、附件、账号、证书都在这里，备份它即可） |
| 日志 | `/vol*/@appdata/lanbox/info.log` |
| 运行用户 | 专用包用户 `lanbox`（`config/privilege`，非 root） |

**登录密码**：安装向导会让你直接设置 `admin` 的密码（至少 8 位），没有固定默认密码。
如果跳过了向导、或从旧包升级上来，lanbox 会在首启时随机生成一个，并写到：

```bash
# 首启密码（0600；登录成功后建议删掉）
sudo cat /vol*/@appconf/lanbox/initial-admin-password.txt

# 安装/首启日志（应用中心里的「日志」也是这个文件）
sudo tail -n 40 /vol*/@appdata/lanbox/info.log
```

两个文件都不存在通常说明应用还没启动成功：先在应用中心把 lanbox 启动起来；
如果应用已在运行但仍无密码（例如之前已经初始化过），直接重置：

```bash
# 会停服务、重置 admin 密码并打印新密码；之后到应用中心点「启动」
sudo bash /var/apps/lanbox/cmd/main reset-password
```

- 自签证书：浏览器第一次打开点「高级 → 继续前往」；想免警告可把 `/vol*/@appdata/lanbox/data/tls/cert.pem` 导入信任库，或在配置里换成受信任证书
- 升级：用新版本 `.fpk` 在应用中心覆盖安装，`@appdata` 与 `@appconf` 不动；网页里的「在线更新」默认关闭，建议走应用中心
- 卸载：应用中心卸载；数据是否保留由 fnOS 的卸载选项决定
- `cmd/main` 负责 start / stop / status / reset-password，路径全部用 `TRIM_APPDEST` / `TRIM_PKGETC` / `TRIM_PKGVAR` 定位，不硬编码卷号
- 安装时会让用户设置 `admin` 密码；旧包/跳导向导时随机生成，并保存到 `@appconf/lanbox/initial-admin-password.txt`

## 交叉编译

```bash
make dist     # 产出 dist/ 下 14 个静态二进制（Linux + Windows，服务端 + CLI + 客户端）+ 2 个 fpk + 单文件网页 + LICENSE + SHA256SUMS
```

| 产物 | 适用 |
|---|---|
| `dist/lanbox-linux-amd64` | x86_64（大多数软路由、N100 小主机、虚拟机） |
| `dist/lanbox-linux-arm64` | ARM64（树莓派 3/4/5 64 位系统、RK3399 等） |
| `dist/lanbox-linux-armv7` | ARMv7 32 位（树莓派 2/3 32 位系统、N1、老路由器） |
| `dist/lanbox-linux-386` | x86 32 位（老 Atom 机器） |
| `dist/lanbox-windows-amd64.exe` | Windows x64（Win10/11、Server 2016+） |
| `dist/lanbox-agent-windows-amd64.exe` | Windows 客户端（托盘 + 剪贴板上传，x64） |
| `dist/lanbox-windows-arm64.exe` | Windows on ARM |
| `dist/lanbox-agent-windows-arm64.exe` | Windows 客户端（ARM64） |
| `dist/lanbox-client.html` | 纯 web 客户端（单文件，任意浏览器打开） |
| `dist/lanbox-fpk-x86.fpk` | 飞牛 fnOS 应用包（x86_64，应用中心手动安装） |
| `dist/lanbox-fpk-arm.fpk` | 飞牛 fnOS 应用包（ARM64） |
| `dist/lanbox-android.apk` | Android App（服务端 + 客户端一体，仅 arm64，见上节） |
| `dist/LICENSE` | 许可证正文（MIT）；分发产物时请一并带上 |
| `dist/SHA256SUMS` | 上面全部产物的校验和 |

`lanbox-cli-*` 是配套的命令行客户端，平台与本表一致（Windows 版同样带 `.exe`）。

查目标机架构：`uname -m` → `x86_64` / `aarch64` / `armv7l` / `i686`；Windows 看「系统信息 → 系统类型」。

其它常用目标：

| 命令 | 作用 |
|---|---|
| `make build` | 只编本机架构到 `./lanbox` 与 `./lanbox-cli`（Windows 上自动带 `.exe`） |
| `make agent` | 只编 Windows 客户端 `./lanbox-agent.exe` |
| `make client` | 只打包纯 web 客户端 `dist/lanbox-client.html` |
| `make android` | 打 Android APK 到 `dist/lanbox-android.apk` |
| `make android-keystore` | 生成侧载签名（只需一次） |
| `make windows` | 只编 Windows 的 6 个产物（amd64/arm64 × 服务端/CLI/客户端） |
| `make test` | 跑全部测试 |
| `make check` | 提交前自检：gofmt + go vet + test |
| `make run` | 前台运行（读 `./config.json`） |
| `make install` | 安装到 `/usr/local/bin`（`PREFIX=` 可改） |
| `make clean` | 清掉 `dist/` 与 `./lanbox`、`./lanbox-cli` |
| `make help` | 列出全部目标 |

`make dist` 会把当前 git 提交号注入版本：`./lanbox -version` 可查看。

Windows 版说明：

- **无控制台窗口，常驻托盘**：双击 `lanbox.exe` 没有黑窗，右下角出现托盘图标（品牌图标 + 状态角标：
  绿=运行中、黄=升级/重启中、红=已停止）。菜单可「打开网页 / 复制访问地址 / 查看状态 /
  打开数据目录 / 打开日志 / 开机自启 / 检查更新 / 升级 / 回滚 / 退出」。
- **首次启动**：自动打开浏览器到 `https://127.0.0.1:10725`，admin 密码写入
  `%AppData%\lanbox\initial-admin-password.txt`（托盘「复制初始密码」可再次复制）；
  登录成功后建议删除该文件。
- **日志**：`%AppData%\lanbox\server.log`（2MB × 2 轮转），托盘「打开日志」直接用记事本打开。
- **重复双击**：探测到本机同端口已有 lanbox 在跑时只打开浏览器，不再起第二个进程；
  仍可用不同 `-config`（不同端口）运行多个实例。
- **开机自启**：托盘勾选项写 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
  （值名 `lanbox`，保留启动时的 `-config` 参数），默认关闭。
- **单次命令**：`-version` / `-reset-admin-password` / `-rollback` 在 Windows 上默认用消息框显示结果
  （GUI 子系统没有控制台可打印）；有 stdout（重定向或 `go run`）时仍照常打印。
- **调试**：`go run ./cmd/lanbox` 仍是控制台程序，日志直接打在终端；编译出的 exe 日志只进文件。
- 数据目录默认仍是 `./data`。
- **只想拿 exe 就用构建脚本**（不依赖 make / POSIX shell）：

  ```powershell
  powershell -ExecutionPolicy Bypass -File build-windows.ps1
  # 指定版本与架构
  powershell -ExecutionPolicy Bypass -File build-windows.ps1 -Version v1.0.0 -Arch amd64
  ```

  产物与 `make windows` 一致：`dist\lanbox-windows-{amd64,arm64}.exe`、`dist\lanbox-cli-windows-{amd64,arm64}.exe`，并生成 `dist\SHA256SUMS`、拷入 `dist\LICENSE`。
- 改 `listen` 后的「立即重启」可用：Windows 没有 `exec(2)`，实现是**启动新进程再退出旧进程**（PID 会变）。
- `data/tls`、会话文件的 0600/0700 收紧只在类 Unix 平台生效；Windows 用文件系统 ACL，Go 的权限位不适用。
- mDNS 通告与 `lanbox-cli discover` 在 Windows 上可用（会逐网卡加入组播组并固定出口，避免被虚拟网卡抢走）。
- 仓库带 `.gitattributes`：`*.go` / `Makefile` 强制 LF 检出（`*.ps1`、`*.bat` 保持 CRLF）。
  没有它时 Windows 上 `core.autocrlf=true` 会把整棵树检成 CRLF，`make check` 的 gofmt 会误报每个文件。
- `Makefile` 的 recipe 行只用 ASCII：GBK 控制台（cp936）下 sh 会把中文字符尾字节
  当成下个字符吃掉，`make check` 曾因此报 `unexpected EOF while looking for matching '"'`。



浏览器首次访问自签证书会警告，选择"继续访问"；需要长期免警告见下方"信任自签证书"。

## 发版（GitHub Actions）

打 tag 即自动编译并发布，产物挂在 GitHub Release 上（`.github/workflows/release.yml`）：

```bash
# 建议 tag 用 semver，Android 的 versionName / versionCode 会跟着走
git tag v1.2.3
git push github v1.2.3        # 推到 GitHub 才会有 CI；镜像仓库另推 origin
```

CI 分两条 workflow：

- `.github/workflows/ci.yml`：每次 push / PR 跑 `gofmt` + `go vet` + `go test` + 本平台编译
  （ubuntu 与 windows 两档，Windows 档额外验 `desktop,production` 标签的 agent 能否编出）。
- `.github/workflows/release.yml`：tag 触发，跑 `go vet` + `go test` 后 `make dist`
  （Linux/Windows/CLI/agent/纯 web 客户端）→ `make android`（NDK 编 `liblanbox.so` +
  Gradle `assembleRelease`），最后把 `dist/*` 全量传到该 tag 的 GitHub Release 上。
  发版流程不再重复跑 gofmt（那一步由 ci.yml 把关）。

- 版本号注入：`lanbox -version` 用 tag 名（去掉 `v`），APK 的 `versionName` 同源，
  `versionCode = major*10000 + minor*100 + patch`（非 semver 的 tag 退化为 1）。
- tag 里带 `-rc1` / `-beta` 之类后缀会发布成 **prerelease**。
- 手动重跑：Actions → release → Run workflow，**ref 必须选 Tags 下的 tag**。
- 构建产物同时作为 workflow artifact 保留 14 天，方便排查失败。
- Android 侧不依赖第三方 action：workflow 自己下 `cmdline-tools`，用 `sdkmanager` 装
  `platforms;android-35` + `build-tools;35.0.0` + `ndk;27.0.12077973`（与 Makefile 默认一致）。
- 失败时会把关键错误行以 `::error::` annotation 贴到运行页（完整日志要登录才能看）。

## 在线更新

服务端与 Windows 客户端都内置更新器（`internal/updater`，纯标准库）。**静默检查默认关闭，可在设置里开启；即使开启也只提示，升级动作必须由人触发**：

| 入口 | 行为 |
|---|---|
| 网页「状态」页 → 在线更新 | 非管理员看不到；管理员可「检查更新 / 升级到 vX 并重启 / 回滚到上一版本」 |
| `lanbox-cli update [--check] [--apply] [--rollback]` | 命令行等价入口，升级/回滚需管理员，非交互环境要 `--yes` |
| Windows 客户端托盘 | 「检查更新」；有新版时变成「升级到 vX」；有备份时多一项「回滚到上一版本」 |
| Windows 客户端设置 → 关于与更新 | 版本、更新说明、检查/升级/回滚按钮，以及静默检查开关 |

### 怎么判断「有没有新版」

默认走 GitHub Release 的静态路径，**不调 API**（未认证有 60 次/小时的限流）：

```
{base}/releases/latest/download/SHA256SUMS
  → 302 {base}/releases/download/v1.2.4/SHA256SUMS   ← 从最终 URL 解析版本
{base}/releases/download/v1.2.4/lanbox-linux-arm64   ← 下载对应平台的产物
```

`base` 默认 `https://github.com/Gonglja/lanbox`。产物名与 `make dist` 完全一致
（`lanbox-linux-amd64`、`lanbox-linux-armv7`、`lanbox-windows-amd64.exe`、`lanbox-agent-windows-amd64.exe` …）。

### 换更新源 / 用清单

- `update.url` 写成基地址（如 `https://gitea.example.com/alex/lanbox`）→ 走同样的 `/releases/latest/download/` 路径。
- `update.url` 以 `.json` 结尾 → 读自定义清单，适配任意静态站 / 镜像：

```json
{
  "version": "1.2.4",
  "published": "2026-11-27T10:00:00Z",
  "notes": "- 修复了……",
  "assets": [
    { "name": "lanbox-linux-amd64", "url": "https://…/lanbox-linux-amd64", "size": 12345678, "sha256": "…64位hex…" }
  ]
}
```

- 私有仓库：`LANBOX_UPDATE_TOKEN` 会作为 `Authorization: Bearer` 带上（只读环境变量，不落盘）。

### 安全边界

- 下载后会校验 **SHA256**（来自同一 Release 的 `SHA256SUMS`）与**文件魔数**（ELF / PE），校验不过拒绝替换。
- 清单缺失或缺少本平台条目 → 拒绝升级，**不会降级成「不校验」**。
- 只替换可执行文件：`config.json`、`data/`、会话文件、`agent.json` 一律不动。
- 备份与回滚：旧程序改名为 `<exe>.old`，出问题时：
  - 服务端：`./lanbox -rollback`（**不需要服务能启动**，专治升级后起不来）或网页/CLI 的回滚按钮；
  - Windows 客户端：托盘或设置页的「回滚到上一版本」。
  - 回滚后当前（有问题的）程序留在 `<exe>.failed` 供排查。

### 平台差异

- Windows：运行中的 exe 可以改名（同目录 `MoveFile`），所以是「改名 → 写新文件 → 启动新进程 → 退出」。
  agent 单实例互斥用隐藏参数 `-wait-pid <pid>` 交接，新进程会先等旧进程退出再抢锁。
  `Program Files` 下需要管理员权限，程序会在下载阶段就报「目录不可写」，不会留下半残状态。
- Linux：`rename` + `syscall.Exec` 原地重启（PID 不变），systemd 的 `Restart=always` 继续兜底。
- Android：不支持在线更新（宿主没有进程自重启语义），相关接口返回 `501`。

APK 签名：配了下面这组 secrets 就用正式签名（`android/keystore.properties` 由 CI 现场生成，
仓库里不放密钥）；没配则退化成 debug 签名（能装，但无法覆盖安装正式版，会打 `::warning::`）。

| Secret | 说明 |
|---|---|
| `ANDROID_KEYSTORE_B64` | `lanbox-release.jks` 的 base64（`base64 -w0 android/lanbox-release.jks`） |
| `ANDROID_KEYSTORE_PASSWORD` | storePassword |
| `ANDROID_KEY_ALIAS` | 可选，默认 `lanbox` |
| `ANDROID_KEY_PASSWORD` | 可选，默认同 storePassword |

```bash
# 生成 base64（Linux/macOS；Windows 用 PowerShell）
base64 -w0 android/lanbox-release.jks > keystore.b64
# Windows PowerShell
# [Convert]::ToBase64String([IO.File]::ReadAllBytes("android\lanbox-release.jks")) > keystore.b64
```

## 配置

启动时读取 `-config` 指定的文件（默认 `config.json`），**所有字段可省略**：

```json
{
  "listen": ":10725",
  "data_dir": "./data",
  "tls": { "cert_file": "", "key_file": "" },
  "max_file_size_mb": 1024,
  "max_item_size_mb": 2048,
  "max_files_per_item": 500,
  "min_free_disk_mb": 1024,
  "max_text_bytes": 65536,
  "session_ttl_hours": 168,
  "mdns": { "enabled": true, "hostname": "lanbox", "instance": "" },
  "update": { "check": "off", "url": "" }
}
```

| 字段 | 默认 | 说明 |
|---|---|---|
| `listen` | `:10725` | 监听地址。只对某一网卡开放可写 `192.168.1.9:10725`。10725 不是特权端口，普通用户即可绑定；回到 443 等低端口时非 root 运行需 `setcap cap_net_bind_service=+ep ./lanbox`（systemd 用 `AmbientCapabilities`）；网页「设置」里改此项后需重启生效 |
| `data_dir` | `./data` | 数据目录（内容、用户库、证书） |
| `tls.cert_file` / `tls.key_file` | 空 | 同时填写则使用你自己的证书；留空则自动生成自签证书 |
| `max_file_size_mb` | 1024 | 单文件上限；实际生效的是 `min(单文件上限, 单条剩余额度)`，超过单条额度返回 `item_too_large`(413) |
| `max_item_size_mb` | 2048 | 单条内容附件总大小上限，超出返回 413 |
| `max_files_per_item` | 500 | 单条内容附件数量上限（1..10000，目录上传会用到） |
| `min_free_disk_mb` | 1024 | 剩余磁盘保护线，低于此值拒绝上传（507） |
| `max_text_bytes` | 65536 | 单条文字上限 |
| `session_ttl_hours` | 168 | 会话有效期（滑动续期） |
| `mdns.enabled` | `true` | 是否在局域网内以 mDNS 通告 |
| `mdns.hostname` | `lanbox` | 通告为 `https://<hostname>.local:<端口>` |
| `mdns.instance` | 空（同 hostname） | 服务实例名（`_lanbox._tcp` 的 PTR 名称） |
| `update.check` | `off` | 后台检查更新频率：`off`（默认关闭）/ `startup`（只启动时查一次）/ `daily`（启动 + 每天）；只提示，不会自动升级 |
| `update.url` | 空 | 更新源。留空用 GitHub Release；以 `.json` 结尾则读取该清单；其它值当作 Release 基地址（自建 Gitea / 镜像） |

也可用环境变量覆盖：`LANBOX_LISTEN`、`LANBOX_DATA_DIR`、`LANBOX_TLS_CERT_FILE`、`LANBOX_TLS_KEY_FILE`、`LANBOX_MAX_FILE_SIZE_MB`、`LANBOX_MAX_ITEM_SIZE_MB`、`LANBOX_MIN_FREE_DISK_MB`、`LANBOX_MAX_FILES_PER_ITEM`、`LANBOX_MAX_TEXT_BYTES`、`LANBOX_SESSION_TTL_HOURS`、`LANBOX_MDNS_ENABLED`、`LANBOX_MDNS_HOSTNAME`、`LANBOX_MDNS_INSTANCE`、`LANBOX_UPDATE_CHECK`、`LANBOX_UPDATE_URL`。

私有仓库拉 Release 还需要 `LANBOX_UPDATE_TOKEN`（作为 Bearer 令牌，只从环境变量读，不写盘、不回传网页）。

### 网页配置与覆盖文件

管理员可在网页「管理 → 设置」里改**全部**配置项。保存后的值写入 `<data_dir>/webconfig.json`（稀疏覆盖，权限 `0600`），
优先级为：`默认值 → config.json → 环境变量 → webconfig.json`。

- 删除 `webconfig.json` 即回到 `config.json` + 环境变量
- 网页上每项都标注来源（默认 / 配置文件 / 环境变量 / 网页设置）
- `max_*`、`session_ttl_hours`、`mdns.*` 立即生效
- `listen`、`data_dir`、`tls.*` 需重启；网页会提示并提供「立即重启」（`syscall.Exec`，PID 不变，所有人需重新登录）
- 覆盖文件固定在"文件/环境变量解析出的 `data_dir`"下：改过 `data_dir` 后，旧目录里的 `webconfig.json` 仍是真源
- **救援**：把 `listen` 改成不可用的值（或端口被占用）时，服务启动会检测到并自动忽略该覆盖、回退到文件配置，日志有 `warn: 网页设置的 listen=... 绑定失败`；也可直接编辑/删除 `<data_dir>/webconfig.json`
- 运行时健康检查：`GET /api/healthz`（无需登录，返回 `ok/name/version/uptime_s`）
- 连接信息：`GET /api/connect`（需登录，返回 `name/version/urls/preferred`，地址按
  mDNS 名 → 当前访问地址 → 各网卡地址 → 回环地址排序）；`GET /api/connect/qr.svg?url=…`
  返回该地址的二维码 SVG（只接受列表里的地址）
- 局域网实例：`GET /api/discover`（需登录，服务端做 mDNS 浏览，结果缓存 3 秒；
  返回 `name/host/port/urls/proto/fingerprint/current`）
- 运行统计：`GET /api/stats`（需登录，返回内容条数/未取走/已取走、附件数与总字节；
  管理员额外含 `users`、`disk.free_bytes`、`items_dir`、`listen`、`mdns`，非管理员响应里没有 `admin` 键）；
  网页侧栏「状态」页显示的就是这份数据

## 局域网发现（mDNS）

服务启动后会在局域网内通告（无需任何额外依赖，端口 UDP 5353）：

- 服务类型：`_lanbox._tcp`（实例名 = `mdns.instance`，留空时用主机名；端口 = 监听端口）
- 主机名：`<mdns.hostname>.local`
- TXT：`v=1`、`name=<实例名>`、`tls=1`、`auth=1`、`fp=<叶证书 SHA-256>`

因此可以直接访问 `https://lanbox.local`（自签证书仍需首次信任）。手机、macOS、Linux 均可解析 `.local`。

CLI：

```bash
lanbox-cli discover                  # 列出局域网实例（实例/地址/版本/主机名/证书指纹）
lanbox-cli discover -json            # 机器可读
LANBOX_PASSWORD=... lanbox-cli login # 不给 -s 时自动发现（唯一实例）
```

自动发现时会按 TXT 里的证书指纹**固定 TLS**（比 `-insecure` 安全），指纹随会话文件保存，后续命令无需再发现；
`-ca` 与 `-insecure` 优先级更高。多个实例时会列出候选并要求用 `-s` 指定。

网页与客户端：

- 网页「状态」页 →「手机扫码连接」：二维码 + 地址下拉（mDNS 名 / 当前访问地址 / 各网卡地址），
  手机相机扫码即可打开；侧栏「扫码连接」是同一份内容的常驻入口，不必先切到状态页。
  二维码由 `internal/qr` 在服务端生成 SVG（字节模式、纠错等级 M、
  版本 1–10），**没有引入任何第三方库**
- 纯 web 客户端：「扫码添加」「发现局域网」「发现其他实例」三种方式，详见上文「怎么加一台服务器」
- 浏览器不能直接发 mDNS 组播，所以客户端首次发现靠系统解析 `.local`；真浏览由服务端代劳

排查：

- `avahi-browse -rt _lanbox._tcp`（Linux）或 `dns-sd -B _lanbox._tcp`（macOS）应能看到实例
- 看不到：确认两台机器在同一网段、未禁用组播、防火墙未拦 UDP 5353
- 与 avahi/systemd-resolved 共存：使用 `SO_REUSEADDR` + `SO_REUSEPORT`，冲突时回落 `SO_REUSEADDR`；绑定失败只降级为"不通告"，不影响主服务，设置页会显示原因

## 账号

- 首次启动自动创建 `admin`，随机 16 位密码打印到 stdout（systemd 下见 `journalctl -u lanbox`）
- 忘记密码：`./lanbox -reset-admin-password`（会打印新的随机密码）
- 管理员可在网页「管理」里新增/删除用户、重置密码
- 所有用户权限对等（都能发布/下载/删除）；管理员只是多了「管理」面板

## 数据与备份

```
data/
├── items/<内容ID>/meta.json    # 元数据
├── items/<内容ID>/files/…       # 附件
├── users.json                  # 账号（PBKDF2 哈希）
└── tls/{cert.pem,key.pem}      # 自签证书
```

备份整个 `data/` 即可；删除某条内容 = 删除对应目录（服务运行时请通过网页删除）。

## 以 systemd 常驻

```bash
sudo useradd --system --home /opt/lanbox --shell /usr/sbin/nologin lanbox
sudo mkdir -p /opt/lanbox /etc/lanbox /var/lib/lanbox
sudo cp lanbox /opt/lanbox/
sudo cp deploy/lanbox.service /etc/systemd/system/
sudo chown -R lanbox:lanbox /opt/lanbox /var/lib/lanbox

sudo tee /etc/lanbox/config.json >/dev/null <<'EOF'
{
  "listen": ":10725",
  "data_dir": "/var/lib/lanbox"
}
EOF

sudo systemctl daemon-reload
sudo systemctl enable --now lanbox
sudo journalctl -u lanbox -n 30      # 这里能看到首启生成的 admin 密码
```

## 信任自签证书

浏览器：访问一次 → "高级" → "继续前往"。

Linux 客户端：
```bash
sudo cp data/tls/cert.pem /usr/local/share/ca-certificates/lanbox.crt
sudo update-ca-certificates
```

Windows：把 `cert.pem` 重命名为 `cert.crt` 后"导入到受信任的根证书颁发机构"。

## 安全提示

- 只应暴露在你控制的网络内，并保持系统与证书更新
- 真实证书：`tls.cert_file` / `tls.key_file` 指向你的证书即可
- 会话令牌仅存内存，重启服务后需重新登录
- 上传的 HTML 等未知类型一律以 `attachment` + `application/octet-stream` 下载，不会在浏览器中执行；
  只有图片/视频/音频白名单允许 `GET /api/items/<ID>/files/<FID>?inline=1` 内联预览，
  且 SVG 走内联时额外带 `Content-Security-Policy: … sandbox`，其他类型带 `?inline=1` 也仍按附件返回
- Markdown 渲染只生成 DOM 节点、不经过 `innerHTML`，禁止原始 HTML；外部图片只渲染为链接（不自动加载）
- 来源 IP 取 TCP 直连地址，不信任 `X-Forwarded-For`（避免伪造来源标注）
- `/api/*` 的 CORS 允许任意源，但不允许携带凭据；跨域调用一律靠 Bearer 令牌，同源网页的
  CSRF 校验不变（详见「纯 web 客户端 → 跨域与令牌」）

## 开发

```bash
go test ./...      # 全部测试
go vet ./...       # 静态检查
go build ./...     # 编译检查
```

前端是 `web/` 下手写的 ES 模块（含自研的极简 Markdown 渲染器与图片/视频预览），由 `//go:embed all:web` 直接打进二进制，**没有构建步骤**：改完刷新页面即可（`go build` 不依赖 Node）。界面风格与主题令牌的说明见 `docs/superpowers/specs/2026-11-26-web-memos-theme-design.md`。

纯 web 客户端在 `client/`：`index.html` + 连接层 `app.js` + 少量样式，主体直接
`import '../web/main.js'` 复用服务端界面（服务端从不设置 `__LANBOX_BASE__`/`__LANBOX_TOKEN__`，
所以两边共用同一份代码）。单文件由 `tools/buildclient` 打包：内联 CSS/经典脚本，
把 ES 模块按依赖顺序转成 blob URL 再加载，无 npm、无 bundler。

```bash
make client                        # 打包成 dist/lanbox-client.html
go test ./tools/buildclient/       # 打包器测试
go test ./internal/qr/             # 二维码编码器（对 python-qrcode / qrcodegen 的黄金数据）
node --check client/app.js         # 语法校验（web/*.js 同样适用）
```

二维码编码器在 `internal/qr`（字节模式、纠错等级 M、版本 1–10、SVG 输出）。正确性靠两份
交叉参照数据：`testdata/golden.json` 由 Python `qrcode` 在强制掩码下生成（逐模块比对），
`testdata/golden_auto.json` 由 Nayuki `qrcodegen`（规范级罚分实现）生成（校验自动选掩码）。
重新生成见 `internal/qr/testdata/README.md`。

`client/index.html` 是 `web/index.html` 的副本，只多了服务器地址欄与「已连接」徒标；
服务端离线或只是暂时连不上时不会清掉落盘令牌（只有 401 或主动退出才会）。

手动验收清单（前端无 E2E，改前端后逐项过一遍）：

1. 未登录访问首页 → 显示登录表单；错误密码 → 提示"用户名或密码错误"
2. 登录后右上角显示"实时已连接"
3. 只发文字 → 立刻出现在顶部，显示用户名、来源 IP、时间
4. 选多个文件发送 → 进度条走完，卡片出现对应附件行
5. 拖入文件、Ctrl+V 粘贴截图 → 进入待发送列表
6. 下载附件 → 内容与上传一致；浏览器支持断点续传（Range 206）
7. 标记已取走 → 卡片变灰并出现标签；"未取走"筛选下消失
8. 删除单个附件 / 删除整条 → 二次确认后消失
9. 两个窗口同时在线 → 一边发布，另一边 1 秒内出现；删除同样实时消失
10. 管理员可新增用户、重置密码、删除用户；非管理员看不到「管理」，且 `GET /api/users` 返回 403
11. 修改自己的密码 → 当前会话立即失效，需重新登录
12. 拖入含子目录的文件夹 → 待上传列表显示相对路径，发送后卡片按路径排序并显示目录
13. 「选择文件夹」与拖拽行为一致；Firefox 不支持 webkitdirectory，此入口在 Firefox 下会退化为选单个文件
14. 多附件或含目录的内容出现「下载全部 (.zip)」→ 下载后 `unzip -t` 通过，条目名保留路径
15. `lanbox-cli put -r 目录` → 网页展示带路径；`lanbox-cli get <ID> -o 目录` 后 `sha256sum` 与源一致
16. `avahi-browse -rt _lanbox._tcp` 能看到实例与 TXT；`https://<hostname>.local:<端口>` 可打开登录页
17. 网页「设置」改 `mdns.hostname` 保存 → 无需重启，旧名发 goodbye、新名出现；关闭 `mdns.enabled` 后记录消失
18. 网页「设置」改 `max_text_bytes` → 立即生效（发一条超过旧上限的文字应成功/失败相应变化）
19. 网页「设置」改 `listen` → 提示需重启 →「立即重启」→ 在新端口可访问、页面自动回到登录页
20. 把 `listen` 改成被占用端口 → 重启后自动回退到文件配置，日志有 `warn`，原端口仍可访问
21. `lanbox-cli discover` 列表正确；`lanbox-cli login`（不给 `-s`）自动发现并按指纹固定证书，随后 `ls` 正常
22. 删除 `data/webconfig.json` 后重启 → 回到 `config.json` / 环境变量配置
23. 点侧栏底部账号行 → 弹出菜单；「外观」展开二级菜单，在 跟随系统 / 亮色 / 暗色 / 纸张 间切换 → 即时生效、刷新后保持、无闪屏，手机地址栏颜色跟随
24. 手机宽度（≤720px）→ 侧栏收起为抽屉，汉堡按钮可开合，无横向滚动；账号菜单的「外观」改为行内展开、不溢出屏幕
25. 跨天的内容按 今天 / 昨天 / 日期 分组；超过一天的时间只显示时分，停留数分钟相对时间自动变新
26. 管理 → 设置向下滚动 →「保存设置」始终吸在页面底部可见
27. 点标题旁的收合按钮 → 侧栏只剩图标（带 tooltip 与数量角标），刷新后保持；点图标里的搜索 → 侧栏展开并聚焦搜索框；图标模式下点头像仍能弹出账号菜单
28. 管理页占满主内容区、**左侧栏保留可见可用**（不再是右侧抽屉）；宽屏下设置卡片两列；`Escape` 关闭后焦点回到账号行；点侧栏「全部 / 未取走」或输入搜索会自动退出管理页
29. 默认视图顶栏不显示「时间线」文字；搜索 / 未取走筛选时才出现标题；侧栏收合按钮是小号单箭头
30. 发一张图片 → 卡片出现缩略图，点开全屏预览，`Esc` / 点背景关闭；附件下载次数不变
31. 发一个 mp4 → 卡片显示首帧与播放角标，点开可播放（Network 里能看到 206 Range）
32. 发 `.txt` / `.html` → 不出现预览格，仍是附件下载；直接访问 `…?inline=1` 也返回 `attachment`
33. 发一条 `# 标题` + 列表 + 表格 + 代码块 → 时间线正确渲染；发布区「眼睛」按钮可切换实时预览
34. 正文里写 `<script>alert(1)</script>` 或 `[x](javascript:alert(1))` → 原样显示为文本/纯文本链接，不执行
35. 纯 web 客户端：`make client` 后双击 `dist/lanbox-client.html` → 显示连接页；填服务器地址与账号 → 进入时间线（主题、Markdown、图片/视频预览与服务端一致）
36. 客户端里发布文字/文件 → 服务端网页 1 秒内出现（SSE 走 `?token=`）；反过来也实时出现
37. 客户端里点附件下载与「下载全部 (.zip)」→ 文件正确保存；点顶栏徽标 → 断开并回到连接页，token 从 `localStorage` 消失
38. 客户端不显示「状态」与「管理」入口；把地址写成 `192.168.1.9:10725`（省略协议）同样能连上
39. 服务端网页侧栏「扫码连接」在任意页面都能打开二维码对话框；状态页「手机扫码连接」卡片同样有二维码；用手机相机扫，能打开同一服务端的登录页（自签证书需选择继续访问）
40. 状态页（或扫码对话框）地址下拉切换（mDNS 名 / 网卡地址）→ 二维码与 `…/api/connect/qr.svg` 内容同步变化
41. 客户端点「发现局域网」→ 命中 `lanbox.local` 并自动填入地址（找不到时给出提示，不报错）
42. 客户端连上后点顶栏徽标 →「服务器与局域网」面板只有发现/断开，不出二维码；「发现其他实例」能列出网内其它 lanbox（含「（本机）」标注）；客户端状态页也没有「手机扫码连接」卡片
43. 在不支持 `BarcodeDetector` 的浏览器（桌面 Chrome / iOS Safari）点「扫码添加」→ 直接给粘贴地址输入框，粘贴 `https://<地址>` 后能连上

## 不做的事（有意为之）

分片上传/断点续传、回收站与自动过期、频道与标签、全文索引、富文本编辑器、多语言。

在线更新只做「整包替换 + 回滚」：不做增量/差分更新、不做签名证书（GPG/Ed25519）验证、不做无人值守自动升级、Android 与 `lanbox-cli` 自身不支持自更新。

保留空目录、符号链接与文件权限；zip 断点续传；单附件 >4GB 的 zip（默认配置不会触发）

## 许可证

MIT License，见 [LICENSE](LICENSE)。`make dist` / `build-windows.ps1` 会把 `LICENSE` 一并拷进 `dist/`，分发二进制时请连同该文件一起给出。

Windows 客户端依赖 [Wails](https://wails.io) 与 [fyne.io/systray](https://github.com/fyne-io/systray)（均为 MIT）；服务端与 CLI 无第三方依赖。
