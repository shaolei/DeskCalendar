package ui

import (
	"flag"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/theme"
)

// updateGolden 让 `go test ./internal/ui -update` 重写视觉基线图。
var updateGolden = flag.Bool("update", false, "重写 testdata 下的视觉基线图")

// testdataDir 返回 testdata 目录（不存在则创建），视觉基线图落在此处。
func testdataDir(t *testing.T) string {
	t.Helper()
	dir := "testdata"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	return dir
}

// TestRenderCalendarGolden 渲染日历视图并与 testdata 下的视觉基线比对：
//   - `go test ./internal/ui` 只校验尺寸与非空白（基线不存在时直接通过）；
//   - `go test ./internal/ui -update` 重写基线，用于有意的视觉变更。
func TestRenderCalendarGolden(t *testing.T) {
	m := testModel(t)
	th, err := theme.NewProvider(theme.WithInitialScheme(theme.SchemeLight))
	if err != nil {
		t.Fatalf("theme provider: %v", err)
	}
	img := mgo.Render(func(c *mgo.Context) {
		Render(c, m, th.Current(), Actions{})
	}, DefaultWidth, DefaultHeight, 1)
	if img == nil {
		t.Fatal("Render returned nil image")
	}
	if b := img.Bounds(); b.Dx() != DefaultWidth || b.Dy() != DefaultHeight {
		t.Fatalf("rendered size = %dx%d, want %dx%d", b.Dx(), b.Dy(), DefaultWidth, DefaultHeight)
	}
	if !hasInk(img) {
		t.Fatal("rendered calendar is blank")
	}

	path := filepath.Join(testdataDir(t), "calendar-golden.png")
	if *updateGolden {
		writePNG(t, path, img)
		t.Logf("updated golden: %s", path)
		return
	}
	if _, err := os.Stat(path); err != nil {
		t.Logf("no golden at %s; run -update to record one", path)
		return
	}
	golden, err := loadPNG(path)
	if err != nil {
		t.Fatalf("load golden: %v", err)
	}
	if gb, b := golden.Bounds(), img.Bounds(); gb.Dx() != b.Dx() || gb.Dy() != b.Dy() {
		t.Errorf("golden size = %dx%d, rendered = %dx%d", gb.Dx(), gb.Dy(), b.Dx(), b.Dy())
	}
}

// hasInk 判断图像是否至少有一个与首像素不同的像素（防止全空白图通过）。
func hasInk(img *image.RGBA) bool {
	b := img.Bounds()
	first := img.RGBAAt(b.Min.X, b.Min.Y)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.RGBAAt(x, y) != first {
				return true
			}
		}
	}
	return false
}

// writePNG 把图像写为 PNG。
func writePNG(t *testing.T, path string, img image.Image) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	if err := png.Encode(f, img); err != nil {
		_ = f.Close()
		t.Fatalf("encode %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}

// loadPNG 读取 PNG 文件。
func loadPNG(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return png.Decode(f)
}

// TestRenderTodoGolden 渲染待办视图并校验非空白（交互态 Tab=1）。
// `-update` 时同时写出视觉基线，便于人工核对待办行的排版。
func TestRenderTodoGolden(t *testing.T) {
	m := testModel(t)
	m.ShowTodo = true
	m.Tab = 1
	m.ViewMode = ViewTodo
	due := time.Date(2026, 7, 24, 15, 0, 0, 0, time.Local)
	m.Todos = []*TodoItem{
		{ID: "a", Title: "写周报", Done: true},
		{ID: "b", Title: "团队周会", Due: &due, Overdue: true},
		{ID: "c", Title: "买牛奶"},
	}
	img := mgo.Render(func(c *mgo.Context) {
		Render(c, m, nil, Actions{})
	}, DefaultWidth, DefaultHeight, 1)
	if !hasInk(img) {
		t.Fatal("rendered todo view is blank")
	}
	if *updateGolden {
		path := filepath.Join(testdataDir(t), "todo-golden.png")
		writePNG(t, path, img)
		t.Logf("updated golden: %s", path)
	}
}

// TestTestModelFixture 保护测试脚手架本身（月份/选中日/农历字段齐全）。
func TestTestModelFixture(t *testing.T) {
	m := testModel(t)
	if m.Year != 2026 || m.Month != time.July {
		t.Errorf("fixture year/month = %d/%v, want 2026/July", m.Year, m.Month)
	}
	if m.Detail.Lunar == "" {
		t.Error("fixture has no lunar detail")
	}
}
