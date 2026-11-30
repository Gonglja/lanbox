# lanbox 明文 HTTP 等价监听设计

日期：2026-11-30
状态：待实现
范围：服务端新增可选的第二个明文 HTTP 监听端口，与既有 HTTPS 端口**功能等价**（发布、收发、预览、SSE、管理、更新全部可用）。不改存储格式、不改 API 契约、不引入第三方依赖。客户端（CLI / agent / web client）只做少量地址展示适配。

## 1. 目标

1. 一个进程同时监听 HTTPS 与明文 HTTP，两者共用同一套 handler，行为等价。
2. 明文端口**默认关闭**，必须显式配置才暴露，避免升级后意外多开一个明文入口。
3. 地址类输出（启动日志、状态页、扫码连接页、mDNS 发现、CLI discover）如实反映两条通道，用户自己选。
4. 明文端口的会话与 HTTPS 会话**互不污染**：HTTPS 侧无法被明文侧注入 Cookie。
5. 明文端口绑不上时降级为警告，不影响主 HTTPS 服务。

## 2. 非目标

- 不提供「纯 HTTP 模式」（不关 HTTPS）。
- 不做 HTTP→HTTPS 的 301 跳转（等价服务，不跳转）。
- 不支持一个端口上按首字节探测协议（cmux 式复用）。
- 不反向代理到本地 HTTPS（多一跳、SSE 与 Cookie 语义复杂）。
- 不改公网/反代场景的信任链方案（已有 `tls.cert_file`/`tls.key_file`）。

## 3. 配置

新增字段：

```json
{
  "listen": ":10725",
  "http_listen": ":10726"
}
```

- `Config.HTTPListen string`，JSON key `http_listen`，默认 `""`。
- 语义：空 = 不开明文端口；`:10726` / `127.0.0.1:10726` 等形式与 `listen` 一致。
- 校验（`config.Validate`）：
  - 必须是合法 `host:port`（与 `listen` 同一套校验）；
  - **端口不得与 `listen` 相同**（同地址同端口必然抢占，直接报错 `http_listen 与 listen 不能使用同一端口`）；地址不同但端口相同时也报错（简单、可预期）。
  - 允许 `:0`（系统分配端口，测试与容器场景用）。
- 接入既有管线：
  - `editableKeys` 增加 `http_listen`（网页可读写）；
  - `Config.Origins` 默认 `default`，文件/环境变量（`LANBOX_HTTP_LISTEN`）/网页覆盖按现有机制标注；
  - `overrides` 增加该字段的网页覆盖解析；
  - `live.restartFields` 增加 `http_listen`，改动后提示需要重启，并进入现有重启差异检测；
  - 网页设置页「网络」组增加一个输入框（留空即关闭），沿用 listen 的占位与校验提示。
- 与 `mdns`/`update` 不同，它不是嵌套结构，`presentKeys` 无需改动。

## 4. 双监听

`internal/app/app.go`：

1. `Start()` 先按现状建 HTTPS listener（`ServeTLS`）。
2. `cfg.HTTPListen != ""` 时再 `net.Listen("tcp", cfg.HTTPListen)`：
   - 成功：记录实际端口（`:0` 时用于地址生成），启动第二个 `http.Server`。
   - 失败：`log.Printf("warn: 明文 HTTP 端口 %s 绑定失败：%v（HTTPS 继续服务）")`，把错误存到 `a.httpListenErr` 供状态页/`/api/connect` 展示；**不返回错误**。
3. 两个 server 共用 `a.srv`（`httpapi.Server` 已实现 `http.Handler`）：
   - HTTPS：`TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}`，`ServeTLS(ln, cert, key)`。
   - HTTP：无 `TLSConfig`，`Serve(ln)`。
   - 两者 `ReadHeaderTimeout: 20s`、`IdleTimeout: 120s` 一致。
4. 关闭：`Shutdown` 依次关闭两个 `http.Server`，再关 listener；`Stop()` 幂等性保持。
5. 异常：
   - HTTPS 侧非 `ErrServerClosed`/`net.ErrClosed` → 记 error、`running=false`、写 `serveErr`（现状）。
   - HTTP 侧同类错误 → 只记 error + 置 `httpListenErr`，**不写 `serveErr`、不停止 HTTPS**。

`internal/httpapi/server.go` 不需要感知端口，只由 app 决定何时以何种协议挂上去。

## 5. scheme 感知

明文 listener 外面包一层 `http.Handler`：

```go
// 仅 HTTP listener 使用
func withPlainScheme(h http.Handler) http.Handler {
    return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
        h.ServeHTTP(w, r.WithContext(httpapi.WithScheme(r.Context(), "http")))
    })
}
```

- `httpapi.Scheme(ctx)`：默认 `"https"`；HTTP 包装层置 `"http"`。
- 若请求来自代理（`X-Forwarded-Proto`）**不参与判断**：本设计的明文端口是直连语义，避免被伪造头影响 Cookie 安全属性。

用 scheme 影响的两处：Cookie（§6）与地址生成（§7）。

## 6. Cookie 与会话隔离

现状：`sessionCookie = "sid"`，`Secure: true`。

改为：

| 通道 | Cookie 名 | 属性 |
|---|---|---|
| HTTPS | `__Host-sid` | `Secure`、`HttpOnly`、`Path=/`、`SameSite=Lax`、无 `Domain` |
| HTTP | `sid` | `HttpOnly`、`Path=/`、`SameSite=Lax`、`Secure=false` |

- 读取：`authMiddleware` 按当前 scheme 只取对应名字，**不回退到另一个名字**。
- 写入/清除：登录、`/__app/login`、退出、会话过期清理都按 scheme 选名。
- 效果：
  - 明文端口被中间人塞 `sid` 也无法影响 HTTPS 会话（浏览器拒绝非安全来源写 `__Host-` 前缀 Cookie，且 HTTPS 侧根本不读 `sid`）。
  - 代价：同一账号在两条通道各自登录一次（服务端会话表仍是同一张，只是浏览器带不同的 sid 名）。
- 升级影响：Cookie 改名使所有现存会话失效，用户重登一次；README 的已知变更里说明。
- 服务端会话（`auth.Session`）与限速逻辑不变，不区分通道。

## 7. 地址生成（都列出）

扩展 `app.Info`（`buildInfo`）而不新增包级类型：

```go
type Info struct {
    // ...现有字段（Addrs 保持 = HTTPS 地址集，语义不变）
    HTTPAddrs     []string // 明文地址集，未启用时为空
    HTTPListenErr string   // 明文端口绑定失败的原因，正常时为空
}
```

规则：

- HTTPS 地址集保持现状（`127.0.0.1` 最前，网卡 IP，跳过链路本地）。
- 启用明文端口时，用同一批 host 生成 `http://<host>:<httpPort>`，端口取 `http_listen` 实际端口；端口 80 时省略。
- 启动日志（`cmd/lanbox/main.go`）：https 行保持原样，下面加一行 `http://…（明文，慎用）`。
- 状态页：`/api/status`（管理员）增加 `http_addrs` 与 `http_listen_error` 两个字段，前端在「监听地址」下补一行明文地址；`http_listen_error` 非空时用 warn 样式显示。
- 扫码连接页（`internal/httpapi/connect.go`）：
  - `requestURL(r)` 改为按当前请求 scheme 还原，不再硬编码 `https://`；
  - 启用明文时，同一批地址各生成两条 `ConnectURL`，label 追加「（明文）」，`Kind` 复用现有取值；
  - `Preferred` 仍取第一个（HTTPS）；
  - 「当前访问地址」按请求实际 scheme 生成，「仅本机」回环项同理。
- 二维码：扫码页默认生成首选（HTTPS）地址的二维码，明文条目也能单独出码（同一组件）。

## 8. mDNS

- TXT 保留 `v`、`tls`、`auth`、`fp`、`name`；启用明文端口时增加 `http` = 明文端口十进制字符串（不带 host）。
- `tls=1` 含义不变（HTTPS 仍存在）。
- `internal/mdns.Records` / browse 解析：把 `http` 解析为 `HTTPPort int`。
- `lanbox-cli discover`：同一台服务器打印两行（`https://host:port`、`http://host:port`），HTTP 那行标注「明文」；标题与现有输出格式保持一致。
- Windows agent 发现列表：展示两台协议条目或一行内附注明文地址，选择明文地址时跳过证书指纹固定（`fp` 仅对 HTTPS 生效）。
- 证书指纹：明文端口不涉及。

## 9. 客户端

- `lanbox-cli`：`-s http://host:port` 原本就支持（`client.New` 已接受两种前缀）；`-ca`/`-insecure` 在 http 下无效果，不报错。补 `discover` 输出（§8）。
- `lanbox-agent`：手填 `http://` 已支持；发现列表按 §8 适配。
- `client/` 纯 web 客户端：不修改，协议由用户填写的服务器地址决定。
- API 契约、DTO 不变。

## 10. 安全与提示

- 明文端口上管理类操作（改配置、重启、在线更新、用户管理）**完全放开**，与 HTTPS 等价。
- Web UI：`location.protocol === "http:"` 时，登录页与侧栏状态页各显示一行提示「当前为明文连接，勿在不可信网络使用」。纯前端改动，不新增接口。
- 登录限速、失败锁定、Bearer、CORS、loopback 登录校验全部沿用同一套 handler，行为不变。
- 不加 HSTS 头（项目现无该头，明文端口上也不应加）。

## 11. 测试

- `internal/config`：
  - 默认 `http_listen` 为空；
  - `http_listen` 与 `listen` 同端口 → 校验错误；
  - 环境变量/网页覆盖能改，`Origins` 正确；
  - 改动进入 `restartFields`（`live` 包现有表测试）。
- `internal/app`：
  - 同时监听两个端口；HTTP 请求拿到 200，HTTPS 请求也 200；
  - HTTPS 登录响应的 `Set-Cookie` 名为 `__Host-sid` 且含 `Secure`；
  - HTTP 登录响应的 `Set-Cookie` 名为 `sid` 且不含 `Secure`；
  - 隔离断言：HTTP 登录后，带 `sid` 访问 HTTPS 接口仍为匿名；HTTPS 登录后，带 `__Host-sid` 访问 HTTP 接口仍为匿名；
  - `http_listen` 端口被占用时 `Start()` 成功、`httpListenErr` 非空、HTTPS 仍可访问。
- `internal/httpapi`：
  - `/api/connect` 在启用明文时返回两种 scheme，`Preferred` 为 https；
  - 现有断言 `sid` 的用例按 scheme 更新。
- `internal/mdns`：TXT 含 `http` 端口，解析为 `HTTPPort`。

## 12. 文档与迁移

- README：功能列表加「可选明文 HTTP 端口（默认关闭，与 HTTPS 等价）」；快速开始与配置说明补 `http_listen`；说明 Cookie 改名导致升级后需重登一次。
- `docs/` 部署示例（systemd / fpk）标注可选端口。
- 不需要数据迁移；重启即生效。

## 13. 风险与取舍

| 取舍 | 说明 |
|---|---|
| 明文默认关闭 | 升级不改变暴露面；代价是用户要手动填一个字段。 |
| HTTP 侧独立会话 | 换来抗 Cookie 注入；代价是两侧各登录一次。 |
| HTTP 绑定失败只警告 | 保住主服务；代价是需要看日志/状态页才知道明文没起来。 |
| 所有地址双列 | 输出更长；换来不猜用户意图。 |
