# ADR-10：迁移至 mygo —— 用桌面框架替换自建窗口/渲染/托盘栈

## Status

Accepted（2026-11-30）。取代 ADR-08（路径 D 自拥 Win32 弹窗）与 ADR-09
（回归 gogpu 主库两阶段迁移）。

## Context

ADR-03 → ADR-08 → ADR-09 是本项目围绕「窗口 + 渲染 + 托盘」的三次反复：

1. **ADR-03**：希望用 `gogpu/ui` + `gogpu` 主库做无边框 + 每像素透明 + 圆角，
   但所需能力（`WS_EX_LAYERED`、premultiplied alpha、运行时 Show/Hide/SetPosition）
   只存在于本地 patch，上游 #361 长期无响应。
2. **ADR-08**：降级为「自拥 Win32 弹窗 + gg CPU 光栅 + gogpu/systray」。
   代价是本项目自己维护约 1400 行 Win32 互操作代码，并连续踩出
   #151/#152/#153/#154 四个真机死锁/事件循环缺陷（低层鼠标钩子、
   `POINT` 按值打包、失焦自隐藏竞争…）。
3. **ADR-09**：上游 #361 落地后回归 gogpu 主库 + ggcanvas。仍是「自建渲染管线 +
   自建控件绘制」，只是把 Win32 互操作交回上游。

三次方案都建立在同一个假设上：**UI 需要我们自己画**。这带来三块持续成本：

- **平台互操作**：DPI、多屏、置顶、不占任务栏、点击外部关闭、焦点、输入法、
  无障碍——每一项都要自己调 Win32 API 并在真机上调试竞态。
- **控件树**：日历网格、按钮、输入框、勾选框、列表都要手工栅格化（本项目
  `calendar_view.go` / `todo_view.go` / `hittest.go` 的布局与命中测试必须
  「画在哪、点哪」对齐，两边各写一份坐标公式）。
- **测试**：像素级验收只能靠截图肉眼比对，交互路径无法在 `go test` 中断言。

`github.com/egoist/mygo`（本次引入 v0.10.0，现升级至 v0.11.1）正好覆盖这三块：纯 Go、零 CGO 的
桌面框架，提供托盘图标、flyout 面板、原生 UI 控件树（flexbox 布局、日历控件、
输入框、表格、无障碍树），以及可离屏运行的 `ui.Tester`。

## Decision

**整体迁移到 mygo**：删除自建窗口/渲染/托盘栈，由 mygo 提供窗口、托盘、面板
定位、控件与无障碍；本项目只保留领域层与「模型 → 控件树」的映射。

具体决策（逐项）：

1. **依赖**：`github.com/egoist/mygo v0.11.1`（模块代理可取，无需本地 replace）。
   升级记录见 [附录：v0.11.1 升级](#附录v0111-升级2026-12-02)。
   Go 版本随 mygo 升到 `1.27.3`（`go.mod`），工具链经 `GOTOOLCHAIN=auto` 自动拉取。
2. **窗口形态**：`mygo.NewFlyout`（`Tray` 锚定 + `PlacementBottom` + `Focusable`
   + `Shadow` + `CornerRadius`）。放弃 `NewWindow`，因为 flyout 原生就实现了本
   项目的核心交互：贴托盘图标弹出、点图标切换、点击外部/`Escape` 关闭、
   不占任务栏、不进 Alt-Tab。
3. **托盘**：`mygo.NewTray` + `OnClick`（切换面板）+ `OnRightClick`（右键菜单）。
   托盘图标继续复用 `internal/theme/embedded/icons` 与内置 `defaultIcon()`。
4. **设置**：托盘右键菜单（`mygo.NewMenu`）——显示/隐藏、显示农历、显示节假日、
   开机启动、主题（浅色/深色/跟随系统）、退出。**开机启动改用
   `mygo.App.SetOpenAtLogin` / `OpenAtLogin`**，删除自建的 HKCU Run 读写
   （`internal/platform/startup.go`）。
5. **主题**：保留既有 `internal/theme`（JSON 主题 + 浅深色 + 强调色），新增
   `ui.ThemeOf` 把 `theme.Theme` 映射为 `mygo/ui.Theme`，使 40-Theme 体系继续
   驱动控件取色，而不是另起一套。
6. **视图**：`internal/ui` 重写为「声明式控件树」——`ui.Render(c, *Model, th, Actions)`
   每帧构建：顶栏（年月 + 上/下月 + 今天）、天气带、Tab 条（日历/待办）、
   6×7 月网格、底栏日详情、待办列表 + 输入框。交互通过 `Actions` 回调上报，
   `ui` 不反向依赖 `app`/`todo`/`weather`（保持 ADR-07a 依赖方向）。
7. **线程模型**：由 mygo 保证（视图/菜单/事件回调都在主线程）。删除
   `internal/platform`（托盘命令通道、DPI、多屏、通知占位）与 `internal/shell`
   （生命周期状态机）——它们存在的唯一目的就是手工编排「托盘 goroutine 只发命令、
   窗口线程只执行」的双消息循环，mygo 已内建。
8. **后台刷新**：天气刷新与跨午夜刷新改走 `Window.Update(func())` 回到主线程改
   状态，替代旧的 `SendCommand(cmdCh, …)` + 单写者纪律。
9. **文档**：本 ADR 取代 ADR-08/ADR-09；`00-项目介绍.md` / `01-总体架构.md` /
   `03-项目目录规范.md` 同步重写。其余模块文档（50-Calendar / 60-Todo /
   70-Weather / 40-Theme）保留，因其描述的是领域层与主题资源，未随 UI 栈变化。

## 迁移映射（旧 → 新）

| 旧（ADR-08/09） | 新（ADR-10） |
|---|---|
| `internal/platform/win32`（Win32 窗口、DIB、低层鼠标钩子） | `mygo.NewFlyout` |
| `internal/platform/gogpuwin`（gogpu 窗口适配器） | 删除 |
| `internal/platform/tray*.go`（systray 封装 + 命令通道） | `mygo.NewTray` + `mygo.NewMenu` |
| `internal/platform/startup*.go`（HKCU Run） | `mygo.App.SetOpenAtLogin` |
| `internal/platform/dpi*.go` / `multimonitor*.go` | mygo 内建（flyout 贴托盘、贴工作区） |
| `internal/platform/notification.go`（noop 占位） | `mygo.NewNotification`（待办提醒可直接启用） |
| `internal/platform/windowstyle`（样式声明） | `FlyoutOptions{Shadow, CornerRadius}` |
| `internal/shell`（显隐状态机） | 删除（flyout 生命周期由 mygo 管理） |
| `internal/settings`（托盘菜单声明树） | `app.buildMenu()`（`mygo.MenuItem`） |
| `internal/ui/render.go`（gg 光栅化 → `*image.RGBA`） | `ui.Render(c, …)`（控件树） |
| `internal/ui/hittest.go`（坐标命中测试） | 控件自身的 `Clicked()` / `Changed()` |
| `internal/ui/font.go`（CJK 字体加载） | mygo 文本系统（系统字体自动回退） |
| `internal/ui/animator`（预留动画原语） | mygo 的 `Animation` / `Transitions`（包保留待用） |

## Consequences

### 收益

- **删除 39 个文件**、约 5000 行平台/渲染代码，`internal/platform`、`internal/shell`、
  `internal/settings` 三个包整体消失。
- **依赖从 6 个降到 2 个直接依赖**（mygo、lunar-go）；`gogpu`、`gg`、`systray`、
  `gpucontext`、`wgpu`、`goffi` 全部移出 `go.mod`。
- **交互不再是手工命中测试**：点击格子、翻月、按钮、复选、输入框提交都由控件
  自己处理，坐标公式不再重复两遍。
- **可测试性**：`mygo/ui.Tester` 让「点格子选中日期 / 回车新增待办 / 点完成切换
  状态 / 天气降级占位」这类交互在 `go test` 中断言（新增 11 个视图测试 + 11 个
  app 测试）。
- **无障碍**：控件自带 role/name，屏幕阅读器可读日历格子与待办行。

### 代价与风险

- **框架年轻**：mygo 处于 v0.x，API 可能变动；升级需同步调整视图层
  （视图与框架的耦合面已收敛在 `internal/ui/view.go` 一个文件）。
- **Go 版本要求 1.27.3**：本机与 CI 需自动下载工具链（`GOTOOLCHAIN=auto`）。
- **视觉定制上限**：面板外观跟随 mygo 主题（圆角、阴影、间距），
  不再逐像素自绘；`theme.CornerRadius` 现在映射为控件圆角而非窗口圆角。
- **安装包体积**：mygo 自带音频/压缩等能力，exe 从 ~12MB 增至 ~20MB
  （仍单文件、零 CGO、免安装）。
- **回滚**：旧实现完整保留在 `codex/gogpu-migration` 分支与 git 历史中，
  可在任意时刻切回。

## 验证记录（2026-11-30）

- `CGO_ENABLED=0 go build ./...` / `go vet ./...` / `go test ./...` 全绿。
- 交叉编译 `GOOS=windows GOARCH={amd64,arm64}` 与 `GOOS=linux GOARCH=amd64`
  （CI runner 目标）均通过。
- 真机（Windows 11 1920×1080）：`dist/DeskCalendar-mygo.exe` 启动后托盘图标出现，
  面板贴在通知区上方弹出，显示 2026 年 11 月网格（农历/节气/今日高亮）、
  底栏「2026年11月30日 周一 · 农历十月廿二 · 丙午马年 己亥月 戊申日」，
  天气带因无网络显示「天气暂不可用」降级占位。
- 离屏渲染截图见 `internal/ui/testdata/calendar-golden.png`（`go test
  ./internal/ui -run TestRenderCalendarGolden` 可复现）。

---

## 附录：v0.11.1 升级（2026-12-02）

从 `v0.10.0` 升到 `v0.11.1`（上游 448 个提交）。**无需架构级重构**：本项目用到的
公开 API（`App.*` / `NewTray` / `TrayOptions` / `NewFlyout` / `FlyoutOptions` /
`NewMenu` / `MenuItem` / `NewNotification`，以及 `ui` 的 `Column`/`Row`/`Grid`/
`Text`/`Button`/`Checkbox`/`Tabs`/`TextInput`/`Scroll`/`NewTester`/`Render` 等）
签名全部未变，升级后 `go build` / `go vet` / `go test` 零改动即可通过。

### 采用的改进

| 上游改动 | 对本项目的影响 |
|---|---|
| `power: keep a Windows app at full speed while it runs out of sight (#2197)` — `Power.KeepRunning` 在 Windows 上从空实现变为真正调用 `SetProcessInformation(ProcessPowerThrottling)` | **已采用**：常驻托盘应用的面板通常不可见，而后台仍在跑天气刷新（30 min）与待办提醒扫描（30 s）。Windows 会把「看不见的进程」降频并挪到能效核，导致提醒延迟。`app.keepRunning()` 在就绪时持有，退出时 `release` 交还系统 |

### 需要本地规避的上游回归

**`Button` 在 `Width ≤ 34` 时丢失标签字形**（v0.10.0 正常，v0.11.1 起出现）。

- 根因：v0.11.1 新增了 `internal/text/layout.go` 的单行溢出截断——`SingleLine`
  会在「整行宽度 > 可用宽度」时调用 `ellipsize`；而 `ellipsize` 在
  `省略号宽度 > 可用宽度` 时直接返回空行（`shapedLine{start: start, end: start}`）。
  `Button` 内部给标签强制加 `SingleLine()`，于是窄按钮的文字被整段丢弃。
- 实测边界：默认按钮左右 padding 各 14 DIP，字形 `›` 宽约 4.42 DIP，故
  `Width ≥ 36` 正常，`Width ≤ 34` 空白（`Width(40)`、`MinWidth(32)`、不设宽度均正常）。
- 规避：顶栏 `‹ / ›` 导航按钮宽度从 32 改为常量 `navButtonWidth = 36`
  （见 `internal/ui/view.go`）。这是**上游行为回归**，不是本项目的用法错误；
  若上游修复，可安全调回 32。

### 升级验证

- `CGO_ENABLED=0`：`go build` / `go vet` / `go test ./...` 全绿；
  `gofmt -l` 干净；交叉编译 windows amd64+arm64、linux amd64 均通过。
- `go.mod` 仅 `github.com/egoist/mygo v0.10.0 → v0.11.1`，无新增直接/传递依赖。
- 视觉基线：升级本身只造成 24–26 个像素差异（即上述 `‹ ›` 字形丢失）；规避后
  重新生成 `internal/ui/testdata/{calendar,todo}-golden.png`。
- 真机（Windows 11）：托盘图标正常，面板贴通知区上方弹出，箭头可见可点，
  网格/农历/节气/底栏/天气降级占位均正常。
