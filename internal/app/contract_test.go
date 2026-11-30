package app

import (
	"bytes"
	"image"
	"testing"
)

// TestApp_ConstructionDefaults 验证构造期默认值（面板尺寸兜底、未持有托盘/面板、
// 未处于退出态）。ADR-10 迁移后 app 不再有平台层字段，此测试同时防止回潮。
func TestApp_ConstructionDefaults(t *testing.T) {
	a := &app{}
	if w, h := a.panelSize(); w != DefaultWidth || h != DefaultHeight {
		t.Errorf("panelSize = %dx%d, want %dx%d", w, h, DefaultWidth, DefaultHeight)
	}
	if a.panel != nil || a.tray != nil {
		t.Error("a fresh app must not own a tray or panel before ready()")
	}
	if a.quitting.Load() {
		t.Error("a fresh app must not be quitting")
	}
}

// TestDefaultIcon_DecodableSquarePNG 验证内置托盘图标是可解码的方形 PNG
// （Windows 通知区图标要求；非方形会被系统裁切或拉伸）。
func TestDefaultIcon_DecodableSquarePNG(t *testing.T) {
	data := defaultIcon()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("defaultIcon is not a decodable image: %v", err)
	}
	if format != "png" {
		t.Errorf("tray icon format = %q, want png", format)
	}
	if cfg.Width != cfg.Height {
		t.Errorf("tray icon is %dx%d, want square", cfg.Width, cfg.Height)
	}
	if cfg.Width < 16 {
		t.Errorf("tray icon is %dpx wide, want at least 16 (notification area)", cfg.Width)
	}
	if cfg.Width > 256 {
		t.Errorf("tray icon is %dpx wide, want at most 256", cfg.Width)
	}
}
