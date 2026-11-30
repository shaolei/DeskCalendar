package app

import (
	"fmt"
	"image/color"
	"os"

	"github.com/shaolei/DeskCalendar/internal/infra/config"
	"github.com/shaolei/DeskCalendar/internal/theme"
)

// saveConfig 持久化配置（失败仅提示，不阻断交互）。
func saveConfig(path string, cfg *config.Config) error {
	if cfg == nil {
		return nil
	}
	if err := config.Save(path, *cfg); err != nil {
		fmt.Fprintln(os.Stderr, "DeskCalendar: save config:", err)
		return err
	}
	return nil
}

// logf 打印非致命诊断到 stderr（托盘/主题/日历不可用等降级路径）。
func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

// themeColor 构造不透明白色系 color.RGBA。
func themeColor(r, g, b uint8) color.RGBA {
	return color.RGBA{R: r, G: g, B: b, A: 0xFF}
}

// fallbackTheme 返回内嵌默认主题（Provider 不可用时兜底，浅色）。
func fallbackTheme() *theme.Theme {
	return &theme.Theme{
		Name:   "内置浅色",
		Scheme: theme.SchemeLight,
		Palette: theme.ColorPalette{
			Background: themeColor(0xF7, 0xF7, 0xF7),
			Surface:    themeColor(0xFF, 0xFF, 0xFF),
			Foreground: themeColor(0x1A, 0x1A, 0x1A),
			Muted:      themeColor(0x9A, 0xA0, 0xA6),
			Accent:     themeColor(0x2D, 0x7F, 0xF9),
			HolidayRed: themeColor(0xE5, 0x39, 0x35),
			TodayBlue:  themeColor(0x2D, 0x7F, 0xF9),
			Border:     themeColor(0xE0, 0xE0, 0xE0),
		},
		CornerRadius: 12,
		Alpha:        0.98,
	}
}
