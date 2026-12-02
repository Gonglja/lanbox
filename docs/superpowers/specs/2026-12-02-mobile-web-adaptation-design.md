# Web 端移动浏览器适配（方案 B：根因 + 触控密度）设计

- 日期：2026-12-02
- 范围：`web/`（内嵌前端），不动后端、不动客户端、不做 PWA
- 决策记录：用户明确只要「网页在手机浏览器里显示得更好」，不要「添加到主屏幕」

## 1. 问题与证据

用真实实例（临时数据目录 + 样本数据）在 headless Chromium 下按 iPhone UA 量测，视口 360 / 390 / 430。

### 1.1 主问题：移动端布局视口被内容撑破，整页被缩小

| 视口 | `window.innerWidth` | `.column` 宽 | `.memo` 宽 |
| --- | --- | --- | --- |
| 390 | **474** | 366 | **462** |
| 360 | **475** | 366 | **462** |

`.column` 是 366 宽，但它的子项 `.memos` / `.composer` 被渲染成 462 宽，Chrome 移动端把布局视口扩到 474 —— 用户看到的是「整页缩放到 0.82，字小、右边留白、要横向拖」。

根因链（逐个删节点验证）：

```
.files li 是 flex + nowrap：文件名 min-content = 完整文件名宽度，
fmeta（大小/下载数，nowrap）与 2 个 26px 操作按钮也是 nowrap
  → ul.files 的 min-content ≈ 436px
  → main.memos（display:grid，隐式 auto 轨道）min-content = 436
  → div.column（display:grid，隐式 auto 轨道）溢出 366 的容器
  → 浏览器按内容扩宽布局视口到 474
```

实测证据：依次移除 `.memo-foot`、`.memo-head`、`.media`、`.zip-row` 都不变；移除 `.files` 后 `innerWidth` 从 474 回到 390。临时套用下面的轨道修正后，`innerWidth` 390、`docScrollWidth` 390、`.memo` 366，零溢出。

### 1.2 次要问题（实测值）

| 类别 | 现状 | 标准 |
| --- | --- | --- |
| 图标按钮 | 30 个 `.btn` 均为 32×32 | iOS 44 / Android 48 |
| 侧栏导航行 | `.nav-row` 高 30 | 44 |
| 附件下载/删除 | `.fact .btn` 26×26 | 44 |
| 对话框按钮 | 52×32 | 44 高 |
| 复选框 / 开关 | 15–16px | 至少 20 |
| 分段控件 | 26 / 30 高 | 36 / 40 |
| 灯箱按钮 | `.lb-btn` 高 32 | 40 |
| 搜索框 | `font-size: 13px`，高 32 | 16px（iOS 聚焦缩放阈值） |
| 管理页表单 | `input/select` 14px | 16px |
| 状态页下拉 | `#connect-url` 14px | 16px |
| 安全区 | 只有登录页、`.main-body` 底部、`.toasts` 用了 `env(safe-area-inset-*)` | 顶栏、抽屉、灯箱、横屏左右都缺 |

已确认**不需要**改的：`.md pre{overflow-x:auto}`（代码块内部横滚，页面不溢出）、宽 markdown 表格（浏览器自动压进 366）、状态页二维码卡（360 下正常换行）、侧栏抽屉宽度 290/390（74%，合理）。

## 2. 设计原则

1. 桌面（>720px）像素级不变：除第 3.1 节的全局轨道修正外，所有规则都在 `@media (max-width: 720px)` 内。
2. 不改交互结构：不把 composer 吸底、不加底部 tab、不加手势、不做 PWA。
3. 用现有断点（900 / 720 / 480），不引入新断点体系。
4. 优先复用现有令牌（`--control-sm/md`、`--icon-md`、`--space-*`），少写散装数值。

## 3. 改动清单

### 3.1 `web/style.css`：网格轨道修正（全局）

放在「基础」或「时间线卡片」附近，附注释说明原因：

```css
/* 移动端布局视口会被 nowrap 内容（附件名/操作按钮）撑破并整页缩放；
   显式给隐式 auto 轨道加 0 下限，避免 min-content 顶破容器。 */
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
```

兜底（防未来再有 nowrap 内容撑破页面，且不像 `overflow-x:hidden` 那样破坏 sticky）：

```css
html {
  overflow-x: clip;
}
```

### 3.2 `web/style.css`：移动端触控与密度（`@media (max-width: 720px)`）

在现有 720 媒体查询内追加：

```css
:root {
  --control-sm: 34px;
  --control-md: 40px;
  --icon-md: 20px;
}
.main-head {
  height: auto;
  min-height: 56px;
  padding-top: var(--safe-t);
}
.nav-row { height: 44px; }
.menu-row { min-height: 44px; }
.segmented > button { height: 36px; }
.segmented-block > button { height: 40px; }
.files li { padding: 8px 8px 8px 10px; }
.files .fact .btn { width: 36px; height: 36px; }
.memo-foot .btn { height: 36px; }
.lb-btn { height: 40px; padding: 0 14px; }
.check {
  min-height: 44px;
}
input[type='checkbox'],
.settings-input input[type='checkbox'] { width: 20px; height: 20px; }
.dialog-actions .btn { min-height: 44px; }
.composer-bar { flex-wrap: wrap; row-gap: var(--space-2); }
input,
select,
textarea { font-size: 16px; }
```

说明：
- `--control-md` 从 32 → 40 会同时放大顶栏图标按钮、composer 附件按钮、抽屉关闭按钮，一处改全局一致。
- `.composer-bar` 加 `flex-wrap` 是为了在 320 宽下不因按钮变大而横向溢出。
- 复选框必须同时写 `.settings-input input[type='checkbox']`（它在 2144 行的特异性更高，只写通用选择器压不住）。
- 480 断点里原有的 `.auth .field input{font-size:16px}` 保留（更精确），与 720 的通用规则不冲突。

### 3.3 `web/style.css`：安全区令牌与横屏

`--safe-*` 令牌必须定义在 `:root`（不能只在媒体查询里，否则桌面读取时为空）：

```css
:root {
  --safe-t: env(safe-area-inset-top, 0px);
  --safe-b: env(safe-area-inset-bottom, 0px);
  --safe-l: env(safe-area-inset-left, 0px);
  --safe-r: env(safe-area-inset-right, 0px);
}
```

套用点（改写现有 `padding` 声明，不新增元素）：

| 选择器 | 改法 |
| --- | --- |
| `.sidebar` | `padding: max(var(--space-4), var(--safe-t)) max(var(--space-3), var(--safe-r)) max(var(--space-4), var(--safe-b)) max(var(--space-3), var(--safe-l))` |
| `.drawer-head` | 现为 `padding: 0 max(var(--space-5), calc((100% - var(--admin-width)) / 2))`；改为上下 `max(var(--space-2), var(--safe-t))`，左右加 `var(--safe-l/r)` 作为额外下限 |
| `.drawer-body` | 同上左右；底部改 `max(var(--space-8), var(--safe-b))` |
| `.lb` | `padding: max(var(--space-4), var(--safe-t)) max(var(--space-4), var(--safe-r)) max(var(--space-4), var(--safe-b)) max(var(--space-4), var(--safe-l))` |
| `.main-body` | 720 断点里的左右 `var(--space-3)` 改 `max(var(--space-3), var(--safe-l/r))`，底部保留现有 |
| `.toasts` | 480 断点里的 `left/right: var(--space-3)` 改 `max(var(--space-3), var(--safe-l/r))` |
| `.auth` | 顶部/底部已用 env()，左右 `var(--space-4)` 改 `max(var(--space-4), var(--safe-l/r))` |

### 3.4 `web/style.css`：次要字号（`@media (max-width: 720px)`）

```css
.memo-ip,
.files .fmeta,
.pill,
.account-role { font-size: 12px; }
```

### 3.5 `web/index.html`：移动端搜索入口

`.main-head` 里 `#view-title` 之后加：

```html
<button id="btn-head-search" class="btn btn-icon only-mobile" type="button"
  aria-label="搜索" title="搜索">
  <span class="icon" data-icon="search"></span>
</button>
```

### 3.6 `web/main.js`：绑定搜索按钮

在现有移动端侧栏绑定区（`btn-sidebar-open` / `btn-sidebar-close` 附近）追加：

```js
$('btn-head-search').addEventListener('click', () => {
  if (!$('app-view').classList.contains('sidebar-open')) openSidebar();
  // 等抽屉 0.2s 过渡结束再聚焦，否则 iOS 会在键盘弹出前把输入框滚走
  setTimeout(() => $('search').focus(), 220);
});
```

不改搜索逻辑本身：`#search` 的 input 处理、`setFilter`、`state.q` 全部复用。

## 4. 验证

用本地 CDP 脚本（`Node 22+` 内置 `WebSocket`，不提交进仓库）对 360 / 390 / 430 三档各跑 8 个界面：登录、时间线、侧栏抽屉、账号菜单、管理（用户/设置）、状态、灯箱、删除确认框。

断言：

1. `window.innerWidth === 视口宽` 且 `document.documentElement.scrollWidth === 视口宽`。
2. 所有 `button / a / input / select / textarea / summary` 的命中区 ≥ 36×36（图标按钮 40）。
3. 所有 `input / select / textarea` 的 `font-size >= 16px`。
4. 没有 `position:fixed` 元素超出视口。
5. 桌面回归：1280 宽跑同一组断言，且 `git diff` 只应包含 `@media (max-width: 720px)` 内的声明与 3.1 的全局轨道修正。

人工确认：iOS Safari 真机「输入框聚焦不再自动放大」「横屏刘海不压内容」。

## 5. 风险与应对

| 风险 | 应对 |
| --- | --- |
| `overflow-x: clip` 影响 `position: sticky`（`.main-head`） | 先在 Chromium/Safari 验证；异常则删除该行，只保留轨道修正（轨道修正本身已足够） |
| `--control-md: 40px` 让移动端 composer 变挤 | `.composer-bar` 加 `flex-wrap`；320 宽专项量测 |
| 通用 16px 输入让设置页变高 | 接受；不再下调（低于 16px 会重新触发 iOS 缩放） |
| iOS 聚焦时键盘遮挡 composer | 本次不处理（composer 不吸底，浏览器会自动滚到聚焦元素），列入后续「方案 C」 |

## 6. 明确不做（YAGNI）

- composer 吸底 / 底部 tab / 抽屉滑动手势 / 下拉刷新
- PWA（manifest、图标、service worker）
- 文件行改两行布局（`.fmeta` 在 ≤480 已隐藏，`.fname` 已有省略号，够用）
- 桌面端任何视觉调整
