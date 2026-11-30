module github.com/shaolei/DeskCalendar

go 1.27.3

require (
	// 农历/节气/干支换算（纯 Go、MIT、零 CGO）。
	github.com/6tail/lunar-go v1.4.6
	github.com/coregx/signals v0.1.1
	// UI / 窗口 / 托盘 / 通知 全栈：mygo（纯 Go、零 CGO 的桌面框架）。
	// 重构说明见 docs/ADR-10-迁移至mygo.md：原 gogpu/gg/自拥 win32 窗口栈
	// 整体替换为 mygo 的托盘 + flyout 面板 + 原生 UI 控件树。
	github.com/egoist/mygo v0.10.0
	golang.org/x/sys v0.48.0
)

require (
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	golang.org/x/image v0.46.0 // indirect
	golang.org/x/net v0.59.0 // indirect
	golang.org/x/text v0.43.0 // indirect
)
