module github.com/shaolei/DeskCalendar

go 1.25.0

require (
	// Phase 0 基础设施依赖：
	// - coregx/signals：响应式 Signal 原语（gogpu/ui/state.Signal 的类型别名来源，
	//   同一版本 v0.1.0 保证与未来 UI 层类型统一；纯 Go、零 CGO、可离线构建）。
	// gogpu 全栈（wgpu）推迟到 Phase 3（shell 装配）再引入，保持 Phase 0 精简。
	github.com/coregx/signals v0.1.1
	golang.org/x/sys v0.47.0
)

require (
	github.com/6tail/lunar-go v1.4.6
	github.com/gogpu/gg v0.50.11
	github.com/gogpu/gogpu v0.49.2
	github.com/gogpu/gpucontext v0.24.0
	github.com/gogpu/systray v0.2.6
)

// ADR-09 阶段 1 本地补丁：Windows WM_CLOSE 拒绝后重置 shouldClose，
// 使弹窗 Alt+F4 走「隐藏」而非销毁主窗口（上游 PR 待提交，合入后移除 replace）。
replace github.com/gogpu/gogpu => D:\workspace\github\gogpu

require (
	github.com/go-webgpu/goffi v0.6.3 // indirect
	github.com/go-webgpu/webgpu v0.5.5 // indirect
	github.com/godbus/dbus/v5 v5.2.2 // indirect
	github.com/gogpu/gputypes v0.5.1 // indirect
	github.com/gogpu/naga v0.18.0 // indirect
	github.com/gogpu/wgpu v0.30.36 // indirect
	golang.org/x/image v0.44.0 // indirect
	golang.org/x/text v0.40.0 // indirect
)
