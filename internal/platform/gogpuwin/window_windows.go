//go:build windows

package gogpuwin

import (
	"fmt"
	"image"
	"log/slog"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/gogpu/gg"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"github.com/shaolei/DeskCalendar/internal/platform"
	"golang.org/x/sys/windows"
)

// 功能键键码（与 app 内部常量一致，VK_* 语义）。
const (
	keyEnter  = 0x0D
	keyBack   = 0x08
	keyTab    = 0x09
	keyDelete = 0x2E

	whMouseLL = 14 // WH_MOUSE_LL

	wmLButtonDown = 0x0201
	wmRButtonDown = 0x0204
	wmMBtnDown    = 0x0207

	gaRoot = 2 // GA_ROOT
)

type winCmdKind int

const (
	cmdShow winCmdKind = iota
	cmdHide
	cmdAnchor
	cmdQuit
)

type winCmd struct {
	kind winCmdKind
	rect *image.Rectangle // cmdAnchor 使用（堆分配，跨 goroutine 安全）
}

// gogpuWindow 是 gogpu 后端实现。线程模型：
//   - run() 在专属 goroutine（LockOSThread）跑 gogpu.App.Run，即消息循环；
//   - Show/Hide/Anchor/Quit 由主 goroutine 经 cmdCh 下发，OnUpdate 消费；
//   - 渲染：PostFrame 投递绘制闭包 → OnUpdate 触发 RequestRedraw →
//     OnDraw（渲染线程）画进 ggcanvas 并 Render；
//   - 事件回调（pointer/key/text/focus）运行于适配器 goroutine（gogpu 主线程），
//     只经注册回调把坐标/键码/信号投递给主循环（ADR-02 双循环铁律）。
type gogpuWindow struct {
	opts   Options
	app    *gogpu.App // 仅在 ready 之后可读；run 结束前不再变
	cfg    gogpu.Config
	cmdCh  chan winCmd
	done   chan error
	logger *slog.Logger

	visible atomic.Int32
	physW   atomic.Int64 // 物理像素尺寸缓存（DPI 变化时由 OnResize/anchor 更新）
	physH   atomic.Int64

	frameMu      sync.Mutex
	pendingFrame DrawFunc // 最近一帧绘制闭包（后写覆盖先写，OnDraw 消费后清空）

	lastTray   *image.Rectangle                // 仅适配器 goroutine 访问：最近锚定矩形（DPI 变化重锚）
	tex        *gogpu.Texture                  // 仅渲染线程访问：CPU 光栅化结果的 GPU 纹理
	texW       int                             // 纹理物理宽（像素）
	texH       int                             // 纹理物理高（像素）
	winRect    atomic.Pointer[image.Rectangle] // 本窗口物理屏幕矩形（锚定后更新；钩子排除用）
	diagLogged bool                            // 仅渲染线程访问：首帧后端诊断日志

	hookMu sync.Mutex
	hookFn func(code, wparam, lparam uintptr) uintptr // 防止回调被 GC
	hook   windows.Handle                             // 仅适配器 goroutine 访问

	onClick      atomic.Pointer[func(int, int)]
	onChar       atomic.Pointer[func(rune)]
	onKey        atomic.Pointer[func(int)]
	onDPIChanged atomic.Pointer[func()]
	onDismissed  atomic.Pointer[func()]
}

var _ WindowController = (*gogpuWindow)(nil)
var _ FramePresenter = (*gogpuWindow)(nil)
var _ Clicker = (*gogpuWindow)(nil)
var _ Keyboarder = (*gogpuWindow)(nil)
var _ DPIAware = (*gogpuWindow)(nil)
var _ DPIChangeListener = (*gogpuWindow)(nil)
var _ Dismisser = (*gogpuWindow)(nil)

// NewWindow 构造 gogpu 后端并启动专属 goroutine，返回前确保 gogpu.App 已装配
// （happens-before：ready channel）。
func NewWindow(opts Options) WindowController {
	if opts.Width <= 0 {
		opts.Width = 360
	}
	if opts.Height <= 0 {
		opts.Height = 480
	}
	if opts.Margin <= 0 {
		opts.Margin = 8
	}
	w := &gogpuWindow{
		opts:   opts,
		cmdCh:  make(chan winCmd, 16),
		done:   make(chan error, 1),
		logger: slog.Default(),
	}
	ready := make(chan error, 1)
	go w.run(ready)
	<-ready // 装配完成（App 已建、事件已接）；gogpu 消息循环随后启动
	return w
}

// run 在专属 goroutine 运行 gogpu 主循环。
func (w *gogpuWindow) run(ready chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cfg := gogpu.DefaultConfig().
		WithTitle("DeskCalendar").
		WithSize(w.opts.Width, w.opts.Height).
		WithResizable(false).
		WithFrameless(true).
		WithTransparent(true).                  // 阶段 2：每像素 alpha（#361 FR1 真机验收）
		WithGraphicsAPI(gogpu.GraphicsAPIDX12). // 真机：Vulkan 表面未提供 Premultiplied → 强制 DX12 DirectComposition
		WithVSync(false).
		WithContinuousRender(false).
		WithBackend(gogpu.BackendNative)
	w.cfg = cfg
	app := gogpu.NewApp(cfg)
	w.app = app

	es := app.EventSource()
	if pes, ok := es.(gpucontext.PointerEventSource); ok {
		pes.OnPointer(func(ev gpucontext.PointerEvent) {
			// 客户区左键按下 → 逻辑坐标（gogpu 已做 DPI 换算），投递给主循环命中测试。
			if ev.Type != gpucontext.PointerDown || ev.Button != gpucontext.ButtonLeft {
				return
			}
			if fn := w.onClick.Load(); fn != nil {
				(*fn)(int(ev.X), int(ev.Y))
			}
		})
	}
	es.OnKeyPress(func(key gpucontext.Key, _ gpucontext.Modifiers) {
		switch key {
		case gpucontext.KeyEscape:
			// Esc 隐藏（与旧 wndProc 一致），并通知生命周期回写 desiredVisible。
			if w.visible.CompareAndSwap(1, 0) {
				if win := app.PrimaryWindow(); win != nil {
					win.Hide()
				}
				w.fireDismissed()
			}
		case gpucontext.KeyEnter:
			w.postKey(keyEnter)
		case gpucontext.KeyBackspace:
			w.postKey(keyBack)
		case gpucontext.KeyTab:
			w.postKey(keyTab)
		case gpucontext.KeyDelete:
			w.postKey(keyDelete)
		}
	})
	es.OnTextInput(func(text string) {
		if fn := w.onChar.Load(); fn != nil {
			for _, r := range text {
				(*fn)(r)
			}
		}
	})
	es.OnResize(func(_ int, _ int) {
		w.handleResize(app)
	})
	app.OnAnyWindowClosed(func(_ gogpu.WindowID) {
		// #5 防御兜底：若窗口因任何原因被销毁（本地补丁已让 Alt+F4 走隐藏，
		// 正常不会触发），同步期望可见态为 false；下次 Show 时重建窗口。
		if w.visible.CompareAndSwap(1, 0) {
			w.fireDismissed()
		}
	})
	// #5 修复（本地 fork 补丁 codex/wm-close-reject）：SetOnClose 返回 false
	// 时 gogpu 会重置 shouldClose 且不销毁窗口——Alt+F4 由此走「隐藏」而非
	// 销毁，消息循环与 WakeUp 通道保持存活。
	app.OnSurfaceAvailable(func() {
		if win := app.PrimaryWindow(); win != nil {
			win.SetOnClose(func() bool {
				if w.visible.CompareAndSwap(1, 0) {
					win.Hide()
					w.fireDismissed()
				}
				return false
			})
		}
	})
	app.OnUpdate(func(float64) {
		w.drain(app)
	})
	app.OnDraw(func(dc *gogpu.Context) {
		w.draw(app, dc)
	})

	ready <- nil
	// #2：低层鼠标钩子必须在有消息泵的线程安装（本 goroutine 的 gogpu 主循环），
	// 且仅对可见窗口生效；退出时卸载。
	w.installOutsideClickHook()
	defer w.uninstallOutsideClickHook()
	err := app.Run()
	w.app = nil
	w.done <- err
}

// drain 消费主 goroutine 下发的窗口命令（OnUpdate 内，适配器 goroutine）。
func (w *gogpuWindow) drain(app *gogpu.App) {
	for {
		select {
		case c := <-w.cmdCh:
			switch c.kind {
			case cmdShow:
				if win := app.PrimaryWindow(); win != nil {
					win.Show()
				} else {
					// #5 防御兜底：主窗口缺失时重建（本地补丁下 Alt+F4 不会销毁，
					// 此分支仅在异常销毁路径触发），并重新接线绘制与 DPI 事件。
					nw, err := app.NewWindow(w.cfg)
					if err != nil {
						w.logger.Error("gogpuwin: recreate window failed", "err", err)
						break
					}
					nw.SetOnDraw(func(dc *gogpu.Context) {
						w.draw(app, dc)
					})
					nw.SetOnResize(func(_ int, _ int) {
						w.handleResize(app)
					})
					win = nw
					if w.lastTray != nil {
						w.anchor(app, w.lastTray)
					}
					win.Show()
				}
			case cmdHide:
				if win := app.PrimaryWindow(); win != nil {
					win.Hide()
				}
			case cmdAnchor:
				if c.rect != nil {
					w.lastTray = c.rect
					w.anchor(app, c.rect)
				}
			case cmdQuit:
				app.Quit()
				return
			}
		default:
			return
		}
	}
}

// anchor 把窗口锚定到托盘图标正上方居中（物理坐标计算 → 逻辑 DIP 下发）。
func (w *gogpuWindow) anchor(app *gogpu.App, r *image.Rectangle) {
	win := app.PrimaryWindow()
	if win == nil {
		return
	}
	pw, ph := win.PhysicalSize()
	w.physW.Store(int64(pw))
	w.physH.Store(int64(ph))
	scale := app.ScaleFactor()
	if scale <= 0 {
		scale = 1
	}
	tray := platform.Rect{X: r.Min.X, Y: r.Min.Y, W: r.Dx(), H: r.Dy()}
	mon := monitorFromPoint(tray.X+tray.W/2, tray.Y+tray.H/2)
	target := platform.AnchorAboveTray(pw, ph, w.opts.Margin, tray, mon)
	w.winRect.Store(&image.Rectangle{
		Min: image.Point{X: target.X, Y: target.Y},
		Max: image.Point{X: target.X + target.W, Y: target.Y + target.H},
	})
	win.SetPosition(int(float64(target.X)/scale+0.5), int(float64(target.Y)/scale+0.5))
}

// handleResize 处理 DPI/尺寸变化（App 级 OnResize 与重建窗口的 SetOnResize 共用）：
// 更新物理尺寸缓存、通知主循环重渲、按上次托盘矩形重锚。
func (w *gogpuWindow) handleResize(app *gogpu.App) {
	if win := app.PrimaryWindow(); win != nil {
		pw, ph := win.PhysicalSize()
		w.physW.Store(int64(pw))
		w.physH.Store(int64(ph))
	}
	if fn := w.onDPIChanged.Load(); fn != nil {
		(*fn)()
	}
	if w.lastTray != nil {
		w.anchor(app, w.lastTray)
	}
}

// draw 在渲染线程把最近一帧 CPU 光栅化（gg）后以纹理呈现（OnDraw 内调用）。
// 路径：ui.Draw → gg 纯 CPU 光栅化（premultiplied RGBA）→ gogpu 纹理 → PresentTexture。
// 刻意绕开 ggcanvas 的 GPU 合成层：其 frameRendered 跨帧残留 / 读回 Porter-Duff over
// 会把半透明内容逐帧叠加成不透明（ADR-09 阶段 2 真机定位）。
func (w *gogpuWindow) draw(app *gogpu.App, dc *gogpu.Context) {
	scale := dc.ScaleFactor()
	if scale <= 0 {
		scale = 1
	}
	if !w.diagLogged {
		w.diagLogged = true
		pw, ph := dc.FramebufferSize()
		// #361 FR1 诊断：记录实际渲染后端，便于确认表面是否走
		// DX12 DirectComposition / premultiplied alpha（GLES/软件后端常降级 Opaque）。
		w.logger.Info("gogpuwin: first draw",
			"backend", dc.Backend(),
			"scale", scale,
			"framebuffer", fmt.Sprintf("%dx%d", pw, ph),
		)
	}

	fn := w.takeFrame()
	if fn == nil {
		return
	}

	// CPU 光栅化：逻辑尺寸 + 设备缩放（物理像素缓冲，premultiplied RGBA）。
	cc := gg.NewContextWithScale(w.opts.Width, w.opts.Height, scale)
	fn(cc)
	rgba, ok := cc.Image().(*image.RGBA)
	if !ok {
		w.logger.Error("gogpuwin: gg CPU raster output is not *image.RGBA",
			"type", fmt.Sprintf("%T", cc.Image()))
		return
	}

	// 复用/重建 GPU 纹理（DPI 变化时重建）。
	pw, ph := cc.PixelWidth(), cc.PixelHeight()
	if w.tex == nil || w.texW != pw || w.texH != ph {
		if w.tex != nil {
			w.tex.Destroy()
		}
		t, err := dc.Renderer().NewTextureFromRGBA(pw, ph, rgba.Pix)
		if err != nil {
			w.logger.Error("gogpuwin: NewTextureFromRGBA failed", "err", err)
			return
		}
		t.SetPremultiplied(true)
		w.tex = t
		w.texW, w.texH = pw, ph
	} else if err := w.tex.UpdateData(rgba.Pix); err != nil {
		w.logger.Error("gogpuwin: texture UpdateData failed", "err", err)
		return
	}

	// 透明清屏 + 纹理呈现：LoadOpClear(0,0,0,0) 保证交换链每帧从透明开始，
	// premultiplied 半透明内容由 DComp 直接合成到桌面。
	dc.Clear(0, 0, 0, 0)
	if err := dc.PresentTexture(w.tex); err != nil {
		w.logger.Warn("gogpuwin: PresentTexture failed", "err", err)
	}
}

// ---- WindowController 实现 -------------------------------------------------

func (w *gogpuWindow) Show() {
	w.visible.Store(1)
	w.post(cmdShow, nil)
	w.wake()
}

func (w *gogpuWindow) Hide() {
	w.visible.Store(0)
	w.post(cmdHide, nil)
	w.wake()
}

func (w *gogpuWindow) Visible() bool {
	return w.visible.Load() == 1
}

func (w *gogpuWindow) AnchorAboveTray(r image.Rectangle) {
	rp := new(image.Rectangle)
	*rp = r
	w.post(cmdAnchor, rp)
	w.wake()
}

// Quit 请求 gogpu 消息循环退出，并阻塞等待 goroutine 收口（3s 超时兜底，
// 与旧 win32.Quit 的 N1 收口语义一致）。
func (w *gogpuWindow) Quit() {
	w.post(cmdQuit, nil)
	w.wake()
	select {
	case <-w.done:
	case <-time.After(3 * time.Second):
		w.logger.Warn("gogpuwin: Quit timed out waiting for gogpu loop")
	}
}

// PostFrame 投递最新一帧绘制闭包（主 goroutine 调用，非阻塞）。
func (w *gogpuWindow) PostFrame(fn DrawFunc) {
	if fn == nil {
		return
	}
	w.frameMu.Lock()
	w.pendingFrame = fn
	w.frameMu.Unlock()
	w.wake()
}

// OnClick 注册客户区左键点击回调（#113 命中测试接线）。
func (w *gogpuWindow) OnClick(fn func(int, int)) { w.onClick.Store(&fn) }

// OnChar 注册字符输入回调（#148 待办输入框）。
func (w *gogpuWindow) OnChar(fn func(rune)) { w.onChar.Store(&fn) }

// OnKey 注册功能键回调（#148：Enter/Backspace/Tab/Delete）。
func (w *gogpuWindow) OnKey(fn func(int)) { w.onKey.Store(&fn) }

// OnDPIChanged 注册 DPI 变更回调（#41：主循环据此重渲）。
func (w *gogpuWindow) OnDPIChanged(fn func()) { w.onDPIChanged.Store(&fn) }

// OnDismissed 注册「窗口自行隐藏」回调（#151：回写生命周期期望可见态）。
func (w *gogpuWindow) OnDismissed(fn func()) { w.onDismissed.Store(&fn) }

// PhysicalSize 返回最近缓存的物理像素尺寸（#41 高 DPI 重渲用；原子读，跨线程安全）。
func (w *gogpuWindow) PhysicalSize() (int, int) {
	return int(w.physW.Load()), int(w.physH.Load())
}

// ---- 内部辅助 -------------------------------------------------------------

func (w *gogpuWindow) post(kind winCmdKind, rect *image.Rectangle) {
	select {
	case w.cmdCh <- winCmd{kind: kind, rect: rect}:
	default:
		w.logger.Warn("gogpuwin: command channel full, dropping command", "kind", kind)
	}
}

// wake 唤醒 gogpu 空闲消息循环（WaitEvents）。Run 启动前调用安全：
// RequestRedraw 落入 pendingRedraw，启动时补发首帧。
func (w *gogpuWindow) wake() {
	if w.app != nil {
		w.app.RequestRedraw()
	}
}

func (w *gogpuWindow) takeFrame() DrawFunc {
	w.frameMu.Lock()
	defer w.frameMu.Unlock()
	fn := w.pendingFrame
	w.pendingFrame = nil
	return fn
}

func (w *gogpuWindow) fireDismissed() {
	if fn := w.onDismissed.Load(); fn != nil {
		(*fn)()
	}
}

func (w *gogpuWindow) postKey(k int) {
	if fn := w.onKey.Load(); fn != nil {
		(*fn)(k)
	}
}

// ---- 点击外部关闭（低层鼠标钩子，#2 修复）----------------------------------
//
// 预案（ADR-09 缺口 2 决策 B→A）：OnFocus(false) 在真机上被托盘点击触发了
// 「先隐藏再 Toggle」竞态（闪一下仍显示）。改用与旧 win32 后端相同的
// WH_MOUSE_LL 钩子：检测鼠标在本窗口矩形外（且非托盘）按下时隐藏，托盘点击
// 被排除 → 只产生 CmdToggle 单一意图，根除竞态。
//
// 排除判断：
//   - 本窗口：用锚定后记录的物理屏幕矩形做包含判断（不依赖 HWND 访问器）；
//   - 系统托盘：根窗口类名 Shell_TrayWnd；
//   - 本进程其它窗口（systray 的 HWND_MESSAGE 窗口、托盘右键菜单/子菜单等）：
//     按进程 ID 排除，避免「点菜单项被当成外部点击而隐藏弹窗」（真机：
//     主题子菜单项位置在窗口矩形外时，切深色/跟随系统会误关窗口）。

// installOutsideClickHook 安装全局低层鼠标钩子。必须在有消息泵的线程安装
// （本适配器 goroutine 的 gogpu 主循环），钩子回调随消息泵派发。
func (w *gogpuWindow) installOutsideClickHook() {
	w.hookMu.Lock()
	defer w.hookMu.Unlock()
	if w.hook != 0 {
		return
	}
	w.hookFn = func(code, wparam, lparam uintptr) uintptr {
		switch wparam {
		case wmLButtonDown, wmRButtonDown, wmMBtnDown:
			if w.outsideClickAt() {
				if w.visible.CompareAndSwap(1, 0) {
					if win := w.app.PrimaryWindow(); win != nil {
						win.Hide()
					}
					w.fireDismissed()
				}
			}
		}
		r, _, _ := procCallNextHookEx.Call(0, code, wparam, lparam)
		return r
	}
	h, _, _ := procSetWindowsHookEx.Call(
		uintptr(whMouseLL),
		windows.NewCallback(w.hookFn),
		0, // hMod：低层钩子可传 0
		0, // dwThreadId：0 = 全局
	)
	w.hook = windows.Handle(h)
	if w.hook == 0 {
		w.logger.Warn("gogpuwin: WH_MOUSE_LL install failed, outside-click close disabled")
	}
}

func (w *gogpuWindow) uninstallOutsideClickHook() {
	w.hookMu.Lock()
	defer w.hookMu.Unlock()
	if w.hook != 0 {
		procUnhookWindowsHookEx.Call(uintptr(w.hook))
		w.hook = 0
	}
	w.hookFn = nil
}

// outsideClickAt 判断当前光标是否属于「窗口外（且非托盘）」按下。窗口不可见时
// 一律 false（隐藏态不动作）；未锚定（无矩形）时按外部处理（防御）。
func (w *gogpuWindow) outsideClickAt() bool {
	if w.visible.Load() != 1 {
		return false
	}
	r := w.winRect.Load()
	if r == nil {
		return true
	}
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if pt.X >= int32(r.Min.X) && pt.X < int32(r.Max.X) &&
		pt.Y >= int32(r.Min.Y) && pt.Y < int32(r.Max.Y) {
		return false // 点击本窗口内部
	}
	packed := uintptr(uint32(pt.X)) | (uintptr(uint32(pt.Y)) << 32)
	hwnd, _, _ := procWindowFromPoint.Call(packed)
	return !isTrayWindow(hwnd) && !isOwnProcessWindow(hwnd)
}

// isTrayWindow 判断给定 hwnd 是否属于系统托盘（Shell_TrayWnd 根窗口）。
func isTrayWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	root, _, _ := procGetAncestor.Call(hwnd, uintptr(gaRoot))
	if root == 0 {
		return false
	}
	var buf [64]uint16
	n, _, _ := procGetClassNameW.Call(root, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return false
	}
	return windows.UTF16ToString(buf[:n]) == "Shell_TrayWnd"
}

// isOwnProcessWindow 判断 hwnd 是否属于本进程（托盘窗口/上下文菜单/弹窗等）。
func isOwnProcessWindow(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	return pid == uint32(windows.GetCurrentProcessId())
}

// ---- 显示器查询（锚定用，物理像素） -----------------------------------------

type winMonitor struct{ work platform.Rect }

func (m winMonitor) Bounds() platform.Rect { return m.work }
func (m winMonitor) DPI() int              { return 96 } // AnchorAboveTray 只用 Bounds

// monitorFromPoint 返回包含给定点的显示器工作区（MONITORINFO.rcWork）。
// POINT 按值打包为单参数（与旧 win32 #154 修复同源）。
func monitorFromPoint(x, y int) platform.Monitor {
	packed := uintptr(uint32(x)) | (uintptr(uint32(y)) << 32)
	monitor, _, _ := procMonitorFromPoint.Call(packed, uintptr(monitorDefaultToNearest))
	if monitor == 0 {
		return winMonitor{work: platform.Rect{X: 0, Y: 0, W: 1920, H: 1080}}
	}
	var mi monitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	procGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&mi)))
	r := mi.RcWork
	return winMonitor{work: platform.Rect{
		X: int(r.Left), Y: int(r.Top), W: int(r.Right - r.Left), H: int(r.Bottom - r.Top),
	}}
}

type point struct{ X, Y int32 }

type rect32 struct {
	Left, Top, Right, Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor rect32
	RcWork    rect32
	DwFlags   uint32
}

const (
	monitorDefaultToNearest = 0x00000002
)

var (
	user32                       = windows.NewLazySystemDLL("user32.dll")
	procMonitorFromPoint         = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfo           = user32.NewProc("GetMonitorInfoW")
	procSetWindowsHookEx         = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx           = user32.NewProc("CallNextHookEx")
	procUnhookWindowsHookEx      = user32.NewProc("UnhookWindowsHookEx")
	procGetCursorPos             = user32.NewProc("GetCursorPos")
	procWindowFromPoint          = user32.NewProc("WindowFromPoint")
	procGetAncestor              = user32.NewProc("GetAncestor")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
)
