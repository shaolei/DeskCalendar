package ui

import (
	"image"
	"image/color"
	"sync/atomic"

	"github.com/gogpu/gg"
	"github.com/shaolei/DeskCalendar/internal/theme"
)

// 默认逻辑设计尺寸（96 DPI 基准）；窗口固定尺寸，DPI 缩放由 Render(Scale) 在
// 光栅化期处理（#41）：Render 按物理像素创建 gg 上下文并 dc.Scale(Scale,Scale)，
// 使面板在高 DPI 下清晰；win32 窗口/DIB 尺寸仍为物理像素，blitScaled 退化为 1:1。
// app 经 ui.DefaultWidth 反算 Scale = 物理宽 / DefaultWidth（见 app.go）。
const (
	DefaultWidth  = 360
	DefaultHeight = 480
	// PanelCornerRadius 面板圆角半径（逻辑像素，ADR-09 阶段 2）。
	// 当前生产路径不再自绘圆角（由窗口 DWM 圆角裁剪，见 Draw 注释）；
	// 保留该常量供后续 HWND 补丁（自绘圆角 + HitTestTransparent）使用。
	PanelCornerRadius = 16
	// DefaultWeatherBandH 顶部天气带默认高度（逻辑像素）；app 经 RenderOptions
	// 传入以保持 Render 与 HitTest 共用同一偏移（#149）。
	DefaultWeatherBandH = 64
	// DefaultTabStripH 待办 Tab 条默认高度（逻辑像素）；仅在注入待办服务
	// （opts.Todo != nil）时由 app 传入 >0，否则布局与旧版完全一致（向后兼容）。
	DefaultTabStripH = 36
)

// panelAlpha 是 opaque() 统一使用的面板 alpha。用户真机要求：面板要有明显
// 通透感以便观察半透明合成是否生效（#361 FR1 验收），暂定 180（约 70% 不透明）；
// 确认合成正常后可按视觉偏好调回 235~245。
// Render 包装（BitBlt/测试路径）临时切 255 保持历史单测；atomic 仅为跨
// goroutine 读写的安全余量（生产渲染线程/测试主线程）。
var panelAlpha atomic.Uint32

func init() {
	panelAlpha.Store(180)
}

// RenderOptions 渲染参数（逻辑设计尺寸）。
type RenderOptions struct {
	Width  int // 逻辑宽（如 360）；≤0 → 360
	Height int // 逻辑高（如 480）；≤0 → 480
	// WeatherBandH 顶部天气带高度；>0 时日历区整体下移该高度（#149）。
	// 与 HitTest 共用，确保点击坐标与绘制对齐。0 表示无天气带。
	WeatherBandH int
	// TabStripH 待办/日历切换 Tab 条高度；>0 时内容区再下移该高度并在顶部绘制
	// 两个 Tab（#148）。仅当注入待办服务时由 app 设为 DefaultTabStripH；0 表示
	// 无 Tab 条（旧版布局，完全向后兼容）。
	TabStripH int
	// ViewMode 当前视图（#148）；HitTest 据此把内容区派发到日历或待办命中逻辑。
	// 必须与 Render 读取的 Model.ViewMode 保持一致（由 app 同步设置）。
	ViewMode ViewMode
	// TodoCount 当前待办条数（#148）；HitTest 判定待办行命中时用，避免越界。
	// 与 Model.Todos 长度一致（由 app 同步设置）。
	TodoCount int
	// Scale 渲染缩放比 = 物理 DPI / 96（#41）。>0 时 Render 按物理尺寸
	// （round(Width*Scale) × round(Height*Scale)）创建 gg 上下文并 dc.Scale(Scale,Scale)，
	// 之后所有 Draw/HitTest 仍用逻辑坐标（96-DPI 基准），从而在高 DPI 下产出清晰像素，
	// 且窗口 DIB 与位图 1:1（blitScaled 退化为无缩放直拷）。≤0 或 0 表示 1.0（逻辑分辨率）。
	// 注意：HitTest 永远在逻辑坐标工作，不感知 Scale；app 计算 Scale 与 Render 共用同
	// 一逻辑宽，确保几何一致（画在哪、点哪对齐）。
	Scale float64
}

// View 是可挂载到面板的子视图（MVP 仅 CalendarView）。
// Draw 在给定矩形内绘制；OnShow/OnHide 在面板显隐时回调（MVP 多为空操作）。
type View interface {
	Draw(dc *gg.Context, rect image.Rectangle, m Model, th *theme.Theme)
	OnShow()
	OnHide()
}

// Draw 将完整面板绘制进调用方提供的 gg 上下文（逻辑坐标，96-DPI 基准）。
// 阶段 2（ADR-09）生产路径：面板整矩形**不透明**绘制，四角透明由窗口自身的
// DWM 圆角裁剪提供（用户真机确认：自绘 16px 圆角与窗口圆角不重合会出现
// “未填满窗口圆角”的月牙）。供 WithTransparent(true) 的每像素 alpha 表面
// 直接合成。
// 内容交由各子视图 Draw 组合（CalendarView / TodoView / WeatherView）。
// 两种调用方式：
//   - ggcanvas 路径：dc 来自 ggcanvas.Canvas.Context()，已按设备缩放设置好 CTM，
//     本函数不创建上下文、不重复 Scale；由适配器在渲染线程调用。
//   - 测试/旧路径：Render 包装调用内部 drawPanel（不圆角、不透明），保证与
//     旧行为一致（高 DPI 清晰、逻辑坐标绘制）。
func Draw(dc *gg.Context, m Model, opts RenderOptions, th *theme.Theme) {
	drawPanel(dc, m, opts, th, false)
}

// drawPanel 是 Draw/Render 共用的绘制体。rounded 参数为预留：后续 HWND 补丁
// （自绘圆角 + HitTestTransparent）可切 true；当前生产与 Render 包装均为 false
// （整矩形不透明，圆角由窗口 DWM 裁剪）。
func drawPanel(dc *gg.Context, m Model, opts RenderOptions, th *theme.Theme, rounded bool) {
	w, h := opts.Width, opts.Height
	if w <= 0 {
		w = DefaultWidth
	}
	if h <= 0 {
		h = DefaultHeight
	}

	if rounded {
		// 圆角裁剪：此后所有绘制（背景/天气带/Tab 条/内容）都限制在圆角矩形内，
		// 四角保持透明（阶段 2 透明窗口；gg 的 ClipRoundRect 会按设备缩放换算半径）。
		dc.ClipRoundRect(0, 0, float64(w), float64(h), PanelCornerRadius)
	}

	// 背景：半透明面板（alpha 由 opaque() 统一为 panelAlpha=180，真机观察用；
	// 圆角由窗口 DWM 裁剪，阴影依赖 gogpu frameless 的 DWM 阴影，见 ADR-09 阶段 2）。
	dc.SetColor(opaque(th.Palette.Background))
	dc.DrawRectangle(0, 0, float64(w), float64(h))
	_ = dc.Fill()

	// 天气带：若 Model 含天气卡片，在顶部预留并绘制；日历区整体下移（#149）。
	bandH := 0
	if m.Weather != nil {
		bandH = opts.WeatherBandH
		if bandH <= 0 {
			bandH = DefaultWeatherBandH
		}
		var wv WeatherView
		wv.Draw(dc, image.Rect(0, 0, w, bandH), m, th)
	}

	// Tab 条（#148）：仅当 TabStripH>0（注入待办服务）时绘制，内容区再下移。
	tabH := opts.TabStripH
	if tabH < 0 {
		tabH = 0
	}
	if tabH > 0 {
		drawTabStrip(dc, image.Rect(0, bandH, w, bandH+tabH), m, th)
	}

	// 子视图组合：内容区自天气带+Tab 条之下开始；按 ViewMode 派发到
	// CalendarView 或 TodoView（#148）。
	contentTop := bandH + tabH
	if m.ViewMode == ViewTodo {
		var tdv TodoView
		tdv.Draw(dc, image.Rect(0, contentTop, w, h), m, th)
	} else {
		var cv CalendarView
		cv.Draw(dc, image.Rect(0, contentTop, w, h), m, th)
	}
}

// Render 用 gg 将完整面板光栅化为实心不透明 *image.RGBA（兼容旧路径/单测包装）。
// 内部创建物理分辨率上下文、临时切 panelAlpha=255、调用 drawPanel（不圆角）；
// 返回的缓冲 alpha 全部置 255，
// 与旧 win32 普通弹窗（DIBSection + BitBlt 忽略 alpha）兼容。
// ggcanvas 生产路径不调用本函数，直接调 Draw + canvas.Render。
func Render(m Model, opts RenderOptions, th *theme.Theme) *image.RGBA {
	panelAlpha.Store(255)
	defer panelAlpha.Store(180)
	w, h := opts.Width, opts.Height
	if w <= 0 {
		w = DefaultWidth
	}
	if h <= 0 {
		h = DefaultHeight
	}
	// 物理缩放比：>0 时按物理像素创建上下文（#41 高 DPI 清晰）；≤0 退化为 1.0。
	scale := opts.Scale
	if scale <= 0 {
		scale = 1
	}
	// 物理像素尺寸（与 win32 DIB 同尺寸，blitScaled 退化为 1:1 直拷，无缩放模糊）。
	// round 与 win32.scaleLogical 一致（半值进位）；app 侧 Scale 由 物理宽/逻辑宽 反算，
	// 此处 round(逻辑*Scale)≈物理宽，确保位图与 DIB 恰好 1:1。
	pw := int(float64(w)*scale + 0.5)
	ph := int(float64(h)*scale + 0.5)
	if pw <= 0 {
		pw = w
	}
	if ph <= 0 {
		ph = h
	}
	// 自建上下文（gg 内部 Pixmap 持有真实像素缓冲）；绘制后经 dc.Image() 取回
	// 其 *image.RGBA。注意：不可回填传入的 image.NewRGBA——NewContextForImage 会
	// 把图像拷入独立 Pixmap，原始 img 不会被写入（实测全黑）。
	dc := gg.NewContext(pw, ph)
	// CTM 缩放：之后所有 Draw 调用以逻辑坐标（96-DPI 基准）表达，gg 自动映射
	// 到物理像素（含文字——gg#2434 后 DrawString 尊重完整 CTM，按 deviceSize=
	// faceSize*Scale 栅格化，故高 DPI 下文字同样清晰）。
	dc.Scale(scale, scale)
	drawPanel(dc, m, opts, th, false)

	// 取回 gg 写入的 *image.RGBA（Pixmap.ToImage 保证返回 *image.RGBA）。
	img, ok := dc.Image().(*image.RGBA)
	if !ok {
		b := dc.Image().Bounds()
		img = image.NewRGBA(b)
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				img.Set(x, y, dc.Image().At(x, y))
			}
		}
	}

	// 强制整图不透明：普通弹窗的 BitBlt 忽略 alpha，此步保证像素全不透明、
	// 与 blitScaled 的 straight-RGBA 假设一致（gg 写入的是 straight alpha，无歧义）。
	flattenAlpha(img)
	return img
}

// opaque 将带 alpha 的主题色转为面板统一 alpha（panelAlpha：生产 180，Render
// 包装临时 255）。旧 BitBlt/测试路径由 Render 包装的 flattenAlpha 最终置回 255；
// ggcanvas 生产路径（透明窗口）保留 240 的合成 alpha。
func opaque(c color.RGBA) color.RGBA {
	c.A = uint8(panelAlpha.Load())
	return c
}

// drawTabStrip 在 rect（宽=面板宽、高=TabStripH）内绘制「日历 | 待办」两个 Tab，
// 当前 ViewMode 对应的 Tab 以 Surface 底色 + Accent 下划线高亮（#148）。
// rect 由 Render 填好不透明背景，本函数仅覆写该条。
func drawTabStrip(dc *gg.Context, rect image.Rectangle, m Model, th *theme.Theme) {
	w := float64(rect.Dx())
	x0, y0 := float64(rect.Min.X), float64(rect.Min.Y)
	tabH := float64(rect.Dy())

	// Tab 条底色（与天气带一致的 Surface，和日历内容区分）。
	dc.SetColor(opaque(th.Palette.Surface))
	dc.DrawRectangle(x0, y0, w, tabH)
	_ = dc.Fill()

	// 底部分隔线。
	dc.SetColor(opaque(th.Palette.Border))
	dc.SetLineWidth(1)
	dc.DrawLine(x0, y0+tabH-0.5, x0+w, y0+tabH-0.5)
	_ = dc.Stroke()

	labels := []struct {
		text string
		mode ViewMode
	}{
		{"日历", ViewCalendar},
		{"待办", ViewTodo},
	}
	half := w / 2.0
	for i, tab := range labels {
		tx := x0 + half*float64(i) + half/2.0
		active := m.ViewMode == tab.mode
		col := th.Palette.Muted
		if active {
			col = th.Palette.Accent
		}
		applyFont(dc, 14)
		dc.SetColor(opaque(col))
		dc.DrawStringAnchored(tab.text, tx, y0+tabH/2, 0.5, 0.5)
		// 激活 Tab 底部 Accent 短下划线。
		if active {
			dc.SetColor(opaque(th.Palette.Accent))
			dc.SetLineWidth(2)
			dc.DrawLine(tx-14, y0+tabH-2, tx+14, y0+tabH-2)
			_ = dc.Stroke()
		}
	}
}

// withAlpha 返回给定色但指定 alpha（0..255），用于同帧内半透明叠绘（如今日底色）。
// 阶段 2 透明窗口下该 alpha 直接参与表面合成；旧 Render 包装路径经 flattenAlpha
// 置回不透明，故此处 alpha 主要影响同帧相对混合。
func withAlpha(c color.RGBA, a uint8) color.RGBA {
	c.A = a
	return c
}

// flattenAlpha 将整张缓冲 alpha 置 255。
func flattenAlpha(img *image.RGBA) {
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			img.Pix[img.PixOffset(x, y)+3] = 255
		}
	}
}
