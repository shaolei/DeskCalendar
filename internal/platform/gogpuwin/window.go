// Package gogpuwin 基于 gogpu 主库（App/Window/EventSource）实现 DeskCalendar
// 的窗口后端（ADR-09 阶段 1）。
//
// 设计要点：
//   - 对外暴露与旧 win32.WindowController 同形的 WindowController 接口，
//     shell.Lifecycle / app 无需感知后端差异；
//   - gogpu 要求 App.Run 占用主线程（runtime.LockOSThread），故本包用专属
//     goroutine 跑 gogpu 消息循环，主 goroutine（app.Run 命令循环）经 channel
//     下发 Show/Hide/Anchor/Quit，与 ADR-02 双循环模型保持一致；
//   - 渲染走 ggcanvas：主 goroutine 只投递绘制闭包（模型快照），OnDraw
//     （渲染线程）里画进 Canvas 并 Render 到表面（阶段 2 开启透明时保留 alpha）。
//
// 阶段 1 决策（ADR-09）：接受 gogpu 普通窗口形态（无置顶/无工具窗/无 HWND
// 访问器），点击外部关闭先用 App.OnFocus(false)（真机验证托盘点击行为）。
package gogpuwin

import (
	"image"

	"github.com/gogpu/gg"
)

// WindowController 是生命周期驱动窗口所需的窄接口（与 win32.WindowController
// 同形，shell.WindowController 可结构化满足）。
type WindowController interface {
	Show()
	Hide()
	AnchorAboveTray(rect image.Rectangle)
	Visible() bool
	// Quit 请求窗口后端退出其 gogpu 消息循环（等待 goroutine 收口）。
	Quit()
}

// Options 构造窗口的选项。
type Options struct {
	Width  int // 逻辑设计宽（96-DPI 基准，默认 360）
	Height int // 逻辑设计高（默认 480）
	Margin int // 锚定到托盘上方时的留白（物理像素，默认 8）
}

// DrawFunc 是渲染帧的绘制闭包：在 gogpu 渲染线程（OnDraw）以逻辑坐标画入
// gg 上下文。由 app 构造（内部持有 model/opts/theme 只读快照），本包只负责调用。
type DrawFunc func(dc *gg.Context)

// FramePresenter 是支持按帧投递绘制闭包的窗口能力（生产 gogpuWindow 实现）。
type FramePresenter interface {
	PostFrame(fn DrawFunc)
}

// Clicker / Keyboarder / DPIAware / DPIChangeListener / Dismisser 与旧 win32
// 后端的可选能力同形，供 app 用类型断言接线（测试 fake 不实现时静默跳过）。
type Clicker interface {
	OnClick(fn func(x, y int))
}

type Keyboarder interface {
	OnChar(fn func(rune))
	OnKey(fn func(int))
}

type DPIAware interface {
	PhysicalSize() (int, int)
}

type DPIChangeListener interface {
	OnDPIChanged(fn func())
}

type Dismisser interface {
	OnDismissed(fn func())
}

// fakeWindow 供非 Windows 构建/CI 使用（gogpu 后端仅 Windows 启用）。
type fakeWindow struct {
	visible    bool
	anchorRect image.Rectangle
	showCalls  int
	hideCalls  int
	quitCalls  int
}

func (w *fakeWindow) Show()                             { w.showCalls++; w.visible = true }
func (w *fakeWindow) Hide()                             { w.hideCalls++; w.visible = false }
func (w *fakeWindow) Visible() bool                     { return w.visible }
func (w *fakeWindow) AnchorAboveTray(r image.Rectangle) { w.anchorRect = r }
func (w *fakeWindow) Quit()                             { w.quitCalls++ }

var _ WindowController = (*fakeWindow)(nil)
