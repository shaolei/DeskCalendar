package state

import "github.com/coregx/signals"

// Signal 是 DeskCalendar 全局复用的响应式原语。
//
// 它是 github.com/coregx/signals.Signal[T] 的类型别名，纯 Go、零 CGO、可离线
// 构建。UI 层（mygo/ui，ADR-10）自带「每帧重建视图」的状态模型，不直接消费
// 本包 Signal；本包主要服务领域事件总线（EventBus）与插件宿主。
//
// 线程安全铁律（见 docs/30-State/Signal.md §6）：
//   - Set / Update 仅允许在 mygo 主线程（视图/菜单回调）调用。
//   - Get 为只读，任意线程安全。
//   - Subscribe / SubscribeForever 注册的回调在主线程派发。
type Signal[T any] = signals.Signal[T]

// ReadonlySignal 是 Signal 的只读视图（Get + Subscribe），用于封装——对外暴露只读、
// 内部保留可写，防止外部绕过命令通道直改状态。
type ReadonlySignal[T any] = signals.ReadonlySignal[T]

// NewSignal 创建一个带初始值的可写 Signal。
func NewSignal[T any](initial T) Signal[T] {
	return signals.New[T](initial)
}

// NewSignalWithEqual 创建带自定义相等判定的 Signal：仅当新值与旧值不等时才通知订阅者。
// 适合切片/结构体等需要按内容比较的类型。
func NewSignalWithEqual[T any](initial T, equal func(a, b T) bool) Signal[T] {
	return signals.NewWithOptions(initial, signals.Options[T]{Equal: equal})
}
