# ADR-09：回归 gogpu 主库 —— 两阶段迁移（#361 落地后）

## Status

**Superseded（已被取代）** — 原 Proposed（2026-08-06）；2026-11-30 起由
[ADR-10：迁移至 mygo](ADR-10-迁移至mygo.md) 取代。本文件保留作历史决策记录。

## Context

ADR-08（2026-07-09）因 gogpu 上游未实现 #361（每像素 alpha + WS_EX_LAYERED +
运行时 Show/Hide/SetPosition/SetSize）而把窗口层降级为自拥 Win32 弹窗（Path D），
仅保留 `gogpu/gg`（CPU 光栅）与 `gogpu/systray`。

2026-08-04 起上游落地 #361：PR #419/#420/#421 合入 gogpu v0.49.0，
提供 `Config.WithTransparent`、`Window.Show/Hide/SetPosition/SetSize`，
以及 DX12 DirectComposition 的 premultiplied alpha 支持；v0.49.1/v0.49.2 修复
菜单与输入事件时序问题。issue #361 仍 OPEN，上游明确等待 DeskCalendar 真机验收后关闭。

同时 `gogpu/systray` 已发布 v0.2.x（2026-07-12 ~ 2026-08-05），修复了本项目
#150/#151/#154 依赖的多个 bug：子菜单 ID 冲突（#12）、子菜单动态更新（#13）、
`Remove()` 后 `Run()` 不退出（#14）、跨线程 Remove（v0.2.3/v0.2.4）等；
API 变更为 `Add/AddCheckbox/AddSubmenu` 返回 `*MenuItem`，支持动态 `SetChecked` 等。

因此用户决策：**重新使用 gogpu 主库实现窗口/事件/渲染**，并升级 systray 到最新版。

## Decision（已与用户逐项确认）

1. **总方案 A**：gogpu 主库（v0.49.2）+ `gg/integration/ggcanvas`，保留现有
   `internal/ui` 手绘 UI 与业务层（calendar/todo/weather/theme/state 不动）。
2. **缺口 1（置顶/不占任务栏/HWND 访问器）B**：迁移期接受普通窗口形态
   （会出现在任务栏 / Alt-Tab、可能被遮挡），`NativeHandle` / `SetTopmost` /
   `SetSkipTaskbar` 补丁后续再提（届时一并考虑 `HitTestTransparent`）。
3. **缺口 2（点击外部关闭）B**：先只用 gogpu `OnFocus(false)` 驱动隐藏；
   真机验证托盘点击行为，若出现“闪一下仍显示 / 连续点击卡死”再补低层鼠标钩子。
4. **渲染路径**：ggcanvas（gg 画进 Canvas → 脏区/纹理上传 → `RenderTo(dc)`），
   目标开启 `WithTransparent(true)` 验证 #361 FR1。
5. **视觉范围 A**：圆角 16px + 四角全透明 + 面板背景半透明（主题色 alpha 235~245）；
   阴影先依赖 gogpu frameless 的 DWM 阴影；透明四角点击死区迁移期接受。
6. **迁移顺序 A（两阶段）**：
   - 阶段 1：gogpu + ggcanvas 接入，`WithTransparent(false)`，视觉保持不透明，
     跑通窗口/事件/托盘/退出并真机验证；
   - 阶段 2：开 `WithTransparent(true)`，绘制切圆角半透明并保留 alpha，
     真机验收 #361 后转 Confirmed。
7. **systray A**：升级 v0.2.6，清除 v0.1.x workaround（平铺主题项 #150、
   checkbox 闭包记账、Remove/Run 退出），恢复「主题」子菜单；保留
   “`New()`/`Run()` 同线程”的 Win32 铁律写法。
8. **分支策略 A**：`codex/gogpu-migration` 分支走完两阶段；`internal/platform/win32`
   旧代码保留至透明验收通过后再删（天然回滚点）。
9. **文档 A**：本 ADR 与代码同步推进；验收后更新 `Window.md` / `App.md` /
   `01-总体架构.md` / `WindowStyle.md`，标注 ADR-08 被本 ADR 取代。

## 阶段 1 任务清单

1. 依赖升级：`gogpu/gogpu v0.49.2`、`gogpu/gg v0.50.11`、`gogpu/systray v0.2.6`。
2. 新增 gogpu 窗口适配器（实现现有 `WindowController` 接口）：
   `OnUpdate` drain 命令通道 + `RequestRedraw` 唤醒；`Window.SetOnPointer` /
   `SetOnKeyPress` / `SetOnTextInput` / `App.OnFocus` 接线；
   `SetPosition` 锚定（物理→逻辑换算）；DPI 变更重建 ggcanvas。
3. `internal/ui` 重构：抽出“画进 `*gg.Context`”的绘制体（保留 `Render`
   测试包装返回 `*image.RGBA`），ggcanvas 路径复用同一绘制体。
4. `app.go` 主循环改造：业务命令仍走 channel，由 gogpu `OnUpdate` 消费；
   渲染改为“主线程构建模型快照 → 渲染线程 OnDraw 绘制/上传”。
5. systray 适配器升级 v0.2.6 + `settings.BuildTrayMenu` 恢复主题子菜单。
6. `go build` / `go vet` / `go test` 全绿；真机验证（托盘显隐、点击、DPI、退出）。

## Consequences

- 恢复 gogpu 主库/wgpu 运行时依赖（ADR-08 曾移除）；零 CGO 承诺不变。
- 移除自拥 Win32 窗口后，维护责任从本项目转移回上游（#361 已覆盖核心能力）。
- 迁移期视觉/形态降级：普通窗口、无置顶、无工具窗；阶段 2 透明验收后由补丁补齐。
- 失败回滚：分支 + 保留 win32 旧代码，可在任意阶段回退到 Path D。
