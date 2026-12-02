# Web 端移动浏览器适配 Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 让 `web/` 在 360–430px 的手机浏览器里按 1:1 显示、触控目标可用、输入框不触发 iOS 聚焦缩放、刘海/小白条不压内容，且桌面端零变化。

**Architecture:** 一条全局网格轨道修正解决「页面被缩到 0.82」的根因；其余改动全部落在 `web/style.css` 现有的 `@media (max-width: 720px)` / `(max-width: 480px)` 块内，通过覆盖 `--control-sm/--control-md` 令牌做触控放大。唯一的功能改动是在顶栏加一个只在移动端显示的搜索按钮（复用现有抽屉与 `#search`）。不改交互结构、不加 PWA、不动后端。

**Tech Stack:** 原生 CSS（自定义属性 + 媒体查询）、原生 ES module JS、内嵌前端（`embed.go` 把 `web/` 编进二进制）。验证用 Chrome DevTools 设备模拟 + 控制台断言，无需新增依赖。

---

## 前置：本地验证环境

整个计划用同一套方式验证，先做一次：

- [ ] **启动一个临时实例（不要用你自己的数据目录）**

```bash
cd /d/04.Project/lanbox
go build -o /tmp/lanbox-audit ./cmd/lanbox
LANBOX_ADMIN_PASSWORD=auditpass123 \
LANBOX_DATA_DIR=/tmp/lanbox-audit-data \
LANBOX_LISTEN=127.0.0.1:17026 \
LANBOX_HTTP_LISTEN=127.0.0.1:17027 \
LANBOX_MDNS_ENABLED=false /tmp/lanbox-audit
```

Windows 上数据目录不要用 `/tmp`（会 Access denied），用 `D:/tmp/lanbox-audit-data` 这类项目外的绝对路径。

- [ ] **灌入样本**（一个长中文 + markdown、一个 4 附件 + 长文件名、一个超长无空格串、两张图）

把本文件末尾「样本脚本」一节保存为 `D:/tmp/seed.py`，然后：

```bash
python D:/tmp/seed.py
```

Expected: 四行 `201`。

- [ ] **打开 Chrome DevTools → 设备模拟**

Unified 模式：`Ctrl+Shift+M`；选 iPhone 14 (390×844)、iPhone SE (375×667)、iPhone 14 Pro Max (430×932)。每次改完 CSS 一定 **硬刷新**（`Ctrl+Shift+R`），因为首页返回 `Cache-Control: no-cache` 但模拟器仍可能复用渲染状态。

---

## Task 1: 全局网格轨道修正（根因）

**Files:**
- Modify: `web/style.css`（在 `/* ---------- 应用骨架 ---------- */` 之前插入一整段）

- [ ] **Step 1: 复现问题（改之前）**

在 390px 模拟器里打开任意一条带附件的消息，控制台粘贴：

```js
({ innerWidth, docW: document.documentElement.scrollWidth, memoW: Math.round(document.querySelector('.memo').getBoundingClientRect().width) })
```

Expected（Bug 存在）: `{innerWidth: 474, docW: 474, memoW: 462}`

- [ ] **Step 2: 插入轨道修正**

在 `web/style.css` 里找到这一行（约 751 行）：

```css
/* ---------- 应用骨架 ---------- */
```

在它**上面**插入：

```css
/* 移动端：nowrap 内容（附件名、大小、操作按钮）会把 grid 的隐式 auto 轨道撑破，
   浏览器随即扩宽布局视口并整页缩放。显式给轨道 0 下限即可避免。 */
.column,
.memos,
.files {
  grid-template-columns: minmax(0, 1fr);
}
.column > *,
.memos > *,
.files > * {
  min-width: 0;
}

/* 兜底：万一再有 nowrap 内容撑破页面，不要整页横滚。
   用 clip 而不是 hidden —— hidden 会把 html 变成滚动容器，破坏 .main-head 的 sticky。 */
html {
  overflow-x: clip;
}
```

- [ ] **Step 3: 验证根因已修**

硬刷新后在同一页面执行：

```js
({ innerWidth, docW: document.documentElement.scrollWidth, memoW: Math.round(document.querySelector('.memo').getBoundingClientRect().width) })
```

Expected: `{innerWidth: 390, docW: 390, memoW: 366}`

- [ ] **Step 4: 验证 sticky 没被 overflow-x 破坏**

```js
(() => {
  const h = document.querySelector('.main-head');
  const before = Math.round(h.getBoundingClientRect().top);
  window.scrollTo(0, 800);
  const after = Math.round(h.getBoundingClientRect().top);
  return { before, after };
})()
```

Expected: `{before: 0, after: 0}`。若 `after` 是负数（头部跟着滚走），删掉 `html { overflow-x: clip; }` 这一段，只保留轨道修正，再跑一次本步骤。

- [ ] **Step 5: 提交**

```bash
git add web/style.css
git commit -m "fix(web): 修移动端布局视口被附件行撑破导致整页缩放"
```

---

## Task 2: 安全区令牌

**Files:**
- Modify: `web/style.css:37`（`:root` 令牌块，`--shadow-2` 之后）

- [ ] **Step 1: 加入四个令牌**

找到（约 37 行）：

```css
  --shadow-2: 0 9px 48px rgba(0, 0, 0, 0.08), 0 6px 24px rgba(0, 0, 0, 0.08);
```

在它后面插入：

```css
  /* 安全区：刘海 / 小白条 / 横屏圆角。必须定义在 :root，
     放在媒体查询里的话桌面读到的会是空值。 */
  --safe-t: env(safe-area-inset-top, 0px);
  --safe-b: env(safe-area-inset-bottom, 0px);
  --safe-l: env(safe-area-inset-left, 0px);
  --safe-r: env(safe-area-inset-right, 0px);
```

- [ ] **Step 2: 验证令牌可读**

```js
getComputedStyle(document.documentElement).getPropertyValue('--safe-t').trim()
```

Expected: `"0px"`（无刘海设备上就是 0）

- [ ] **Step 3: 提交**

```bash
git add web/style.css
git commit -m "feat(web): 新增安全区 CSS 令牌"
```

---

## Task 3: 安全区套到侧栏 / 抽屉 / 灯箱 / 登录页 / 内容区

**Files:**
- Modify: `web/style.css`（4 处 padding 声明 + 720/480 两个媒体查询）

- [ ] **Step 1: 侧栏（基础规则，约 767 行）**

把：

```css
  padding: var(--space-4) var(--space-3) max(var(--space-4), env(safe-area-inset-bottom));
```

改成：

```css
  padding: max(var(--space-4), var(--safe-t)) max(var(--space-3), var(--safe-r))
    max(var(--space-4), var(--safe-b)) max(var(--space-3), var(--safe-l));
```

- [ ] **Step 2: 管理抽屉头（约 1931 行）**

把：

```css
.drawer-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--space-2);
  height: 64px;
  padding: 0 max(var(--space-5), calc((100% - var(--admin-width)) / 2));
```

改成：

```css
.drawer-head {
  flex: none;
  display: flex;
  align-items: center;
  gap: var(--space-2);
  height: auto;
  min-height: 64px;
  padding-top: var(--safe-t);
  padding-bottom: 0;
  padding-inline-start: max(var(--space-5), calc((100% - var(--admin-width)) / 2), var(--safe-l));
  padding-inline-end: max(var(--space-5), calc((100% - var(--admin-width)) / 2), var(--safe-r));
```

- [ ] **Step 3: 管理抽屉体（约 1963 行）**

把：

```css
  padding: var(--space-4) max(var(--space-5), calc((100% - var(--admin-width)) / 2))
    max(var(--space-8), env(safe-area-inset-bottom));
```

改成：

```css
  padding-top: var(--space-4);
  padding-bottom: max(var(--space-8), var(--safe-b));
  padding-inline-start: max(var(--space-5), calc((100% - var(--admin-width)) / 2), var(--safe-l));
  padding-inline-end: max(var(--space-5), calc((100% - var(--admin-width)) / 2), var(--safe-r));
```

- [ ] **Step 4: 灯箱（约 1694 行）**

把 `.lb` 里的：

```css
  padding: var(--space-4);
```

改成：

```css
  padding: max(var(--space-4), var(--safe-t)) max(var(--space-4), var(--safe-r))
    max(var(--space-4), var(--safe-b)) max(var(--space-4), var(--safe-l));
```

- [ ] **Step 5: 登录页（约 646 行）**

把：

```css
  padding: max(var(--space-6), env(safe-area-inset-top)) var(--space-4)
    max(var(--space-6), env(safe-area-inset-bottom));
```

改成：

```css
  padding: max(var(--space-6), var(--safe-t)) max(var(--space-4), var(--safe-r))
    max(var(--space-6), var(--safe-b)) max(var(--space-4), var(--safe-l));
```

- [ ] **Step 6: 内容区与提示（媒体查询内）**

720 块里把：

```css
  .main-body {
    padding: var(--space-3) var(--space-3) max(var(--space-8), env(safe-area-inset-bottom));
  }
```

改成：

```css
  .main-body {
    padding: var(--space-3) max(var(--space-3), var(--safe-r))
      max(var(--space-8), var(--safe-b)) max(var(--space-3), var(--safe-l));
  }
```

480 块里把 `.toasts` 的左右：

```css
    right: var(--space-3);
    left: var(--space-3);
```

改成：

```css
    right: max(var(--space-3), var(--safe-r));
    left: max(var(--space-3), var(--safe-l));
```

- [ ] **Step 7: 验证**

390px 下执行，确认没有任何横向溢出、抽屉与内容区左右各有 ≥12px 内边距：

```js
(() => {
  const pad = (s) => { const e = document.querySelector(s); const c = getComputedStyle(e); return { l: c.paddingLeft, r: c.paddingRight, b: c.paddingBottom }; };
  return { docW: document.documentElement.scrollWidth, innerWidth, body: pad('.main-body'), sidebar: pad('.sidebar') };
})()
```

Expected: `innerWidth === docW === 390`，`body.l === "12px"`。

- [ ] **Step 8: 提交**

```bash
git add web/style.css
git commit -m "feat(web): 安全区套用到侧栏、抽屉、灯箱与内容区"
```

---

## Task 4: 移动端触控尺寸与顶栏高度

**Files:**
- Modify: `web/style.css`（`@media (max-width: 720px)` 块内，约 2412 行起）

- [ ] **Step 1: 记录基线**

390px 下执行，记下输出（改完要对比）：

```js
(() => {
  const g = (s) => { const e = document.querySelector(s); const b = e.getBoundingClientRect(); return [Math.round(b.width), Math.round(b.height)]; };
  return { btn: g('#btn-sidebar-open'), send: g('#btn-send'), navRow: g('#filter-all'), head: g('.main-head') };
})()
```

Expected（改前）: `{btn: [32,32], send: [52,32], navRow: [265,30], head: [390,52]}`

- [ ] **Step 2: 在 720 块内追加规则**

在 `@media (max-width: 720px) { ... }` 的最前面（`.app { display: block; }` 之前）插入：

```css
  /* 触控：iOS 44 / Android 48 的底线，桌面不受影响 */
  :root {
    --control-sm: 34px;
    --control-md: 40px;
    --icon-md: 20px;
  }
```

在同块的 `.main-head` 规则里把：

```css
  .main-head {
    padding: 0 var(--space-3);
    height: 52px;
  }
```

改成：

```css
  .main-head {
    height: auto;
    min-height: 56px;
    padding: var(--safe-t) var(--space-3) 0;
  }
```

在同块末尾（`@media (max-width: 720px)` 的收尾大括号之前）追加：

```css
  .nav-row {
    height: 44px;
  }
  .menu-row {
    min-height: 44px;
  }
  .segmented > button {
    height: 36px;
  }
  .segmented-block > button {
    height: 40px;
  }
  .files li {
    padding: 8px 8px 8px 10px;
  }
  .files .fact .btn {
    width: 36px;
    height: 36px;
  }
  .memo-foot .btn {
    height: 36px;
  }
  .lb-btn {
    height: 40px;
    padding: 0 14px;
  }
  .check {
    min-height: 44px;
  }
  input[type='checkbox'],
  .settings-input input[type='checkbox'] {
    width: 20px;
    height: 20px;
  }
  .dialog-actions .btn {
    min-height: 44px;
  }
  .composer-bar {
    flex-wrap: wrap;
    row-gap: var(--space-2);
  }
  .zip-btn {
    height: 36px;
  }
  .field-toggle {
    width: 36px;
    height: 36px;
  }
  .field-control input {
    padding-right: 48px;
  }
```

说明：
- 复选框必须同时写 `.settings-input input[type='checkbox']` —— 它在约 2144 行已有较高特异性的 `16px` 规则，只写通用选择器压不住。
- `.zip-btn` 与 `.field-toggle` 不继承 `--control-md`（都写了固定 26/28px），要单独覆盖；放大密码眼睛后 `.field-control input` 的右内边距要从 40px 加到 48px，否则文字钻到按钮下面。

- [ ] **Step 3: 验证**

```js
(() => {
  const g = (s) => { const e = document.querySelector(s); const b = e.getBoundingClientRect(); return [Math.round(b.width), Math.round(b.height)]; };
  return { btn: g('#btn-sidebar-open'), send: g('#btn-send'), navRow: g('#filter-all'), zip: g('.zip-btn'), head: g('.main-head') };
})()
```

Expected: `{btn: [40,40], send: [52,40], navRow: [265,44], zip: [121,36], head: [390,56]}`（`.zip-btn` 只在该条消息有多附件时存在，没有就跳过这项）

再确认 composer 在 320px（iPhone SE）下不横向溢出：

```js
// 320px 模拟器
({ innerWidth, docW: document.documentElement.scrollWidth, bar: Math.round(document.querySelector('.composer-bar').getBoundingClientRect().width), card: Math.round(document.querySelector('.composer').getBoundingClientRect().width) })
```

Expected: `innerWidth === docW === 320`，`bar <= card`。

- [ ] **Step 4: 提交**

```bash
git add web/style.css
git commit -m "feat(web): 移动端触控目标放大到 36-44px"
```

---

## Task 5: 移动端输入框 16px（消除 iOS 聚焦缩放）

**Files:**
- Modify: `web/style.css`（`@media (max-width: 720px)` 块内）

- [ ] **Step 1: 记录基线**

390px 下打开侧栏，执行：

```js
const fs = (sel) => [...document.querySelectorAll(sel)].map((e) => ({ id: e.id || e.className, fs: getComputedStyle(e).fontSize }));
({ inputs: fs('input, select, textarea'), search: getComputedStyle(document.querySelector('#search')).fontSize })
```

Expected（改前）: `search` 为 `"13px"`，管理页/状态页的 `input`、`select` 为 `"14px"`。

- [ ] **Step 2: 追加规则**

在 720 块内（Task 4 Step 2 追加的规则之后）继续追加：

```css
  input,
  select,
  textarea {
    font-size: 16px;
  }
  /* .search input 是 13px 且特异性更高，必须单独覆盖 */
  .search input {
    font-size: 16px;
  }
```

- [ ] **Step 3: 验证**

```js
const fs = (sel) => [...document.querySelectorAll(sel)].map((e) => ({ id: e.id || e.className, fs: getComputedStyle(e).fontSize }));
({ inputs: fs('input, select, textarea'), search: getComputedStyle(document.querySelector('#search')).fontSize })
```

Expected: `search` 为 `"16px"`，`inputs` 每一项都是 `"16px"`。

- [ ] **Step 4: 提交**

```bash
git add web/style.css
git commit -m "fix(web): 移动端输入框统一 16px，避免 iOS 聚焦缩放页面"
```

---

## Task 6: 移动端次要字号

**Files:**
- Modify: `web/style.css`（`@media (max-width: 720px)` 块内）

- [ ] **Step 1: 追加规则**

在 720 块内继续追加：

```css
  .memo-ip,
  .files .fmeta,
  .pill,
  .account-role {
    font-size: 12px;
  }
```

- [ ] **Step 2: 验证**

```js
[...document.querySelectorAll('.memo-ip, .pill, .account-role')].map((e) => getComputedStyle(e).fontSize)
```

Expected: 全部 `"12px"`。

- [ ] **Step 3: 提交**

```bash
git add web/style.css
git commit -m "fix(web): 移动端次要信息字号由 11.5px 提到 12px"
```

---

## Task 7: 顶栏移动端搜索按钮

**Files:**
- Modify: `web/index.html`（`.main-head` 内，`#view-title` 之后）
- Modify: `web/main.js`（移动端侧栏绑定区，约 720-727 行）
- Test: 手动（无前端测试框架）

- [ ] **Step 1: 加按钮**

`web/index.html` 里找到：

```html
      <h1 id="view-title" class="view-title" hidden></h1>
      <span class="spacer"></span>
```

在 `<span class="spacer"></span>` **之前**插入：

```html
      <button id="btn-head-search" class="btn btn-icon only-mobile" type="button"
        aria-label="搜索" title="搜索">
        <span class="icon" data-icon="search"></span>
      </button>
```

（`.only-mobile` 已在 720 块里 `display: inline-flex`，桌面仍是 `display: none`，无需额外 CSS。）

- [ ] **Step 2: 绑定点击**

`web/main.js` 里找到：

```js
  $('btn-sidebar-open').addEventListener('click', openSidebar);
  $('btn-sidebar-close').addEventListener('click', closeSidebar);
  $('sidebar-scrim').addEventListener('click', closeSidebar);
```

在 `$('sidebar-scrim')...` 之后插入：

```js
  // 移动端顶栏搜索：打开抽屉并聚焦搜索框。
  // 抽屉过渡是 0.2s，等动画结束再聚焦，否则 iOS 会把焦点滚回旧位置。
  $('btn-head-search').addEventListener('click', () => {
    if (!$('app-view').classList.contains('sidebar-open')) openSidebar();
    setTimeout(() => $('search').focus(), 220);
  });
```

- [ ] **Step 3: 构建并验证**

```bash
go build ./... && go vet ./...
go build -o /tmp/lanbox-audit ./cmd/lanbox
```

重启临时实例后：

1. 390px：顶栏出现放大镜按钮；点击后抽屉滑出、搜索框获得焦点（移动端键盘弹出可忽略）。
2. 1280px：顶栏**没有**放大镜按钮（`getComputedStyle(document.querySelector('#btn-head-search')).display === 'none'`）。
3. 输入关键字后关闭抽屉，列表已按关键字过滤且顶栏标题显示搜索态。

- [ ] **Step 4: 提交**

```bash
git add web/index.html web/main.js
git commit -m "feat(web): 移动端顶栏增加搜索入口"
```

---

## Task 8: 全量断言与桌面回归

**Files:**
- 无改动；只跑验证

- [ ] **Step 1: 移动端全量断言**

对 390×844 / 375×667 / 430×932 三档，各自硬刷新后执行同一段：

```js
(() => {
  const vw = innerWidth;
  const rnd = (n) => Math.round(n);
  const small = [];
  const smallInputs = [];
  const outOfView = [];
  for (const el of document.querySelectorAll('button, a.btn, a.lb-btn, a.zip-btn, input, select, textarea, summary')) {
    const b = el.getBoundingClientRect();
    if (!b.width || !b.height) continue;
    if (el.closest('#sidebar') && b.right <= 0) continue;       // 收起的抽屉
    if (b.height < 36 || b.width < 36) small.push({ sel: el.tagName.toLowerCase() + (el.id ? '#' + el.id : '.' + (el.className || '').split(' ')[0]), w: rnd(b.width), h: rnd(b.height) });
    if (b.right > vw + 1 || b.left < -1) outOfView.push(el.id || el.className);
  }
  for (const el of document.querySelectorAll('input, select, textarea')) {
    const fs = parseFloat(getComputedStyle(el).fontSize);
    if (fs < 16) smallInputs.push({ id: el.id || el.className, fs });
  }
  return { innerWidth: vw, docW: document.documentElement.scrollWidth, small, smallInputs, outOfView };
})()
```

Expected: `innerWidth === docW === 视口宽`，`small` 为空（灯箱 `.lb-btn` 除外也不应为空——它是 40），`smallInputs` 为空，`outOfView` 为空。

对以下 8 个界面各跑一次：登录页、时间线、抽屉展开、账号菜单、管理-用户、管理-设置、状态页、灯箱、删除确认框。

- [ ] **Step 2: 桌面回归**

1280×800 下执行同一段断言，并额外确认桌面几何与改动前一致：

```js
(() => {
  const r = (s) => { const b = document.querySelector(s).getBoundingClientRect(); return [Math.round(b.width), Math.round(b.height)]; };
  return {
    head: r('.main-head'),
    sidebar: r('.sidebar'),
    btn: r('#btn-sidebar-open'),
    composerBtn: r('#btn-pick-files'),
    memo: r('.memo'),
    searchFontSize: getComputedStyle(document.querySelector('#search')).fontSize,
    headSearchDisplay: getComputedStyle(document.querySelector('#btn-head-search')).display,
  };
})()
```

Expected（桌面必须维持原值）: `head: [1280,56]`、`btn: [32,32]`、`composerBtn: [32,32]`、`searchFontSize: "13px"`、`headSearchDisplay: "none"`。

- [ ] **Step 3: 全链路自检**

```bash
go build ./... && go vet ./... && go test ./...
```

Expected: 全部通过（本次改动不涉及 Go 逻辑，测试应与你动手前一致）。

手工点一遍：登录 → 发一条带附件的消息 → 打开附件灯箱 → 删除该消息 → 打开状态页 → 打开管理-设置并保存一次（不改值）。

- [ ] **Step 4: 确认新规则没有落到桌面**

```bash
git diff -- web/style.css | grep '^+' | grep -v '^+++'
```

Expected: 除了 Task 1 的轨道修正段和 `:root` 安全区令牌之外，其余每一行都应落在 `@media (max-width: 720px)` 或 `@media (max-width: 480px)` 的上下文里（用 `git diff -U6` 看上下文确认）。同时确认没有 `!important`。

- [ ] **Step 5: 提交（如有微调）**

```bash
git add -A web/
git commit -m "chore(web): 移动端适配的收尾微调"
```

---

## 样本脚本（前置环境用，不入库）

存到项目外（如 `D:/tmp/seed.py`）直接 `python seed.py` 运行；依赖标准库。

```python
import urllib.request, json, uuid, os, zlib, struct

BASE = 'http://127.0.0.1:17027'
req = urllib.request.Request(BASE + '/api/login',
    data=json.dumps({'username': 'admin', 'password': 'auditpass123'}).encode(),
    headers={'Content-Type': 'application/json'})
COOKIE = urllib.request.urlopen(req).headers.get('Set-Cookie', '').split(';')[0]
H = {'Cookie': COOKIE}

def png(path, w, h, rgb):
    raw = b''
    for y in range(h):
        raw += b'\x00'
        for x in range(w):
            raw += bytes(((rgb[0] + x * 40 // w) % 256, rgb[1], (rgb[2] + y * 60 // h) % 256))
    def chunk(t, d):
        return struct.pack('>I', len(d)) + t + d + struct.pack('>I', zlib.crc32(t + d) & 0xffffffff)
    ihdr = struct.pack('>IIBBBBB', w, h, 8, 2, 0, 0, 0)
    open(path, 'wb').write(b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', ihdr) + chunk(b'IDAT', zlib.compress(raw)) + chunk(b'IEND', b''))

png('D:/tmp/a.png', 900, 600, (40, 90, 200))
png('D:/tmp/b.png', 600, 900, (200, 90, 40))

def post(text, files=()):
    b = '----b' + uuid.uuid4().hex
    out = ('--' + b + '\r\nContent-Disposition: form-data; name="text"\r\n\r\n').encode() + text.encode() + b'\r\n'
    for name, path, ct in files:
        out += ('--' + b + '\r\nContent-Disposition: form-data; name="files:%s"; filename="%s"\r\nContent-Type: %s\r\n\r\n'
                % (name, os.path.basename(path), ct)).encode() + open(path, 'rb').read() + b'\r\n'
    out += ('--' + b + '--\r\n').encode()
    req = urllib.request.Request(BASE + '/api/items', data=out,
        headers={**H, 'Content-Type': 'multipart/form-data; boundary=' + b}, method='POST')
    print(urllib.request.urlopen(req).status)

post('''## 移动端体检样本

这是一段**很长**的中文文字，用来测试窄屏换行与行高。Mixed English and a long url https://example.com/some/really/long/path/that/should/wrap/nicely?with=query&and=more

- 列表项一
- 列表项二，稍微长一点

```go
func main() { fmt.Println("code block") }
```

> 引用块内容
''', [('手机截图-很长的文件名-用于测试截断效果-2026-12-02.png', 'D:/tmp/a.png', 'image/png'),
      ('竖图.png', 'D:/tmp/b.png', 'image/png')])

post('多个附件与超长文件名的换行测试', [
    ('设计稿最终版-final-v12-真的最后一版-修改后-2026-12-02.zip', 'D:/tmp/a.png', 'application/zip'),
    ('会议录音-2026-12-02-下午三点.mp4', 'D:/tmp/b.png', 'video/mp4'),
    ('a.txt', 'D:/tmp/a.png', 'text/plain'),
    ('截图 2026-12-02 123456.png', 'D:/tmp/a.png', 'image/png'),
])

post('超长无空格串：' + 'a' * 180)
post('短消息')
```

---

## 完成标准

- 390 / 375 / 430 三档、8 个界面：`innerWidth === docW === 视口宽`，无横向滚动。
- 所有交互元素命中区 ≥ 36×36（含 `.zip-btn`、`.lb-btn`、`.field-toggle`）；输入框字号 ≥ 16px（含 `.search input`）。
- 1280 桌面：`#btn-sidebar-open` 仍 32×32、`#search` 仍 13px、`#btn-head-search` 为 `display:none`、`.main-head` 仍 56 高。
- `go build ./... && go vet ./... && go test ./...` 全绿。
- `git log` 上每个 Task 一条独立 commit。
