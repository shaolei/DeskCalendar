package ui

import (
	"image/color"

	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/theme"
)

// mygo 主题默认排版参数（逻辑像素 / DIP）。
const (
	// FontSize 面板正文基准字号。
	FontSize = 13
	// PanelRadius 面板圆角（与 theme.CornerRadius 一起决定控件圆角）。
	PanelRadius = 8
)

// ThemeOf 把 DeskCalendar 的 theme.Theme（JSON 主题 / 浅深色方案）映射为
// mygo 的 ui.Theme，使既有 40-Theme 主题体系（调色板 + 圆角 + 强调色）继续
// 驱动 mygo 控件的取色，而不是另起一套主题。
//
// 映射表（theme.Palette → ui.Theme）：
//
//	Background → Background      Surface  → Surface
//	Foreground → Text            Muted    → TextMuted
//	Accent     → Accent          Border   → Border
//	HolidayRed → Danger          TodayBlue→ Focus（今日高亮用强调色族）
func ThemeOf(t *theme.Theme) *mgo.Theme {
	if t == nil {
		return mgo.LightTheme()
	}
	base := mgo.LightTheme()
	if t.Scheme == theme.SchemeDark {
		base = mgo.DarkTheme()
	}
	nt := *base
	p := t.Palette
	nt.Background = mgo.Hex(hexString(p.Background))
	nt.Surface = mgo.Hex(hexString(p.Surface))
	nt.Text = mgo.Hex(hexString(p.Foreground))
	nt.TextMuted = mgo.Hex(hexString(p.Muted))
	nt.Accent = mgo.Hex(hexString(p.Accent))
	nt.AccentHover = mgo.Hex(hexString(lighten(p.Accent, 0.12)))
	nt.AccentPressed = mgo.Hex(hexString(darken(p.Accent, 0.12)))
	nt.Border = mgo.Hex(hexString(p.Border))
	nt.Danger = mgo.Hex(hexString(p.HolidayRed))
	nt.Focus = mgo.Hex(hexString(p.TodayBlue))
	nt.Selection = mgo.Hex(hexString(withAlpha(p.Accent, 0x55)))
	nt.Radius = float32(maxInt(t.CornerRadius, PanelRadius))
	nt.FontSize = FontSize
	return &nt
}

// hexString 把 color.RGBA 转为 "#RRGGBB"（mygo 的 ui.Hex 接受该语法，alpha
// 单独用 Color.Alpha 表达，避免 "#RRGGBBAA" 在旧版本解析差异）。
func hexString(c color.RGBA) string {
	const hexdigits = "0123456789abcdef"
	buf := make([]byte, 0, 7)
	buf = append(buf, '#')
	for _, v := range []uint8{c.R, c.G, c.B} {
		buf = append(buf, hexdigits[v>>4], hexdigits[v&0xf])
	}
	return string(buf)
}

// withAlpha 返回同色但指定 alpha 的 color.RGBA。
func withAlpha(c color.RGBA, a uint8) color.RGBA {
	c.A = a
	return c
}

// lighten 按比例向白色混合（用于 hover 态强调色）。
func lighten(c color.RGBA, t float64) color.RGBA {
	return color.RGBA{
		R: mixChannel(c.R, 255, t),
		G: mixChannel(c.G, 255, t),
		B: mixChannel(c.B, 255, t),
		A: c.A,
	}
}

// darken 按比例向黑色混合（用于 pressed 态强调色）。
func darken(c color.RGBA, t float64) color.RGBA {
	return color.RGBA{
		R: mixChannel(c.R, 0, t),
		G: mixChannel(c.G, 0, t),
		B: mixChannel(c.B, 0, t),
		A: c.A,
	}
}

// mixChannel 把通道 v 向 target 混合 t∈[0,1]。
func mixChannel(v, target uint8, t float64) uint8 {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	out := float64(v)*(1-t) + float64(target)*t
	if out < 0 {
		out = 0
	}
	if out > 255 {
		out = 255
	}
	return uint8(out + 0.5)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
