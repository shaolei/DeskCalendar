//go:build !windows

package gogpuwin

// NewWindow 非 Windows 回退为内存 fake（与旧 win32.NewWindow 的 backend-seam
// 一致），保证跨平台可编译与单测。
func NewWindow(opts Options) WindowController {
	return &fakeWindow{}
}
