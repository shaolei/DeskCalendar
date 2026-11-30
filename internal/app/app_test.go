package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/calendar"
	"github.com/shaolei/DeskCalendar/internal/infra/config"
	"github.com/shaolei/DeskCalendar/internal/theme"
	"github.com/shaolei/DeskCalendar/internal/todo"
	"github.com/shaolei/DeskCalendar/internal/ui"
)

// newTestApp 构造一个不触碰真实托盘/窗口的 app 实例（领域服务 + 配置就绪）。
func newTestApp(t *testing.T) *app {
	t.Helper()
	cfg := config.Default()
	svc, err := calendar.NewDefaultCalendarService(nil)
	if err != nil {
		t.Fatalf("calendar service: %v", err)
	}
	svc.SetSelectedDate(time.Date(2026, 7, 24, 0, 0, 0, 0, time.Local))
	tp, err := theme.NewProvider(theme.WithInitialScheme(theme.SchemeLight))
	if err != nil {
		t.Fatalf("theme provider: %v", err)
	}
	repo, err := todo.NewJSONFileRepository(filepath.Join(t.TempDir(), "todos.json"))
	if err != nil {
		t.Fatalf("todo repository: %v", err)
	}
	a := &app{
		cfg:      &cfg,
		cfgPath:  filepath.Join(t.TempDir(), "config.json"),
		calendar: svc,
		theme:    tp,
		todo:     todo.NewService(repo),
	}
	a.refreshModel()
	return a
}

// TestRefreshModel_BuildsCalendarModel 验证模型含网格、底栏与待办开关。
func TestRefreshModel_BuildsCalendarModel(t *testing.T) {
	a := newTestApp(t)
	if a.model.Year != 2026 || a.model.Month != time.July {
		t.Errorf("model year/month = %d/%v, want 2026/July", a.model.Year, a.model.Month)
	}
	if a.model.Detail.Title == "" {
		t.Error("detail title is empty")
	}
	if !a.model.ShowTodo {
		t.Error("ShowTodo should be true when a todo service is injected")
	}
}

// TestActions_NavigateMonths 验证翻月/回到今天把领域状态推进并重建模型。
func TestActions_NavigateMonths(t *testing.T) {
	a := newTestApp(t)
	act := a.actions()

	act.PrevMonth()
	if a.model.Month != time.June {
		t.Errorf("after PrevMonth month = %v, want June", a.model.Month)
	}
	act.NextMonth()
	act.NextMonth()
	if a.model.Month != time.August {
		t.Errorf("after NextMonth x2 month = %v, want August", a.model.Month)
	}
	act.GoToToday()
	if a.calendar.SelectedDate().Day() != time.Now().Day() {
		t.Errorf("GoToToday selected %v, want today", a.calendar.SelectedDate())
	}
}

// TestActions_SelectDate 验证点击格子写到领域服务并回读为选中态。
func TestActions_SelectDate(t *testing.T) {
	a := newTestApp(t)
	want := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	a.actions().SelectDate(want)
	if !sameYMD(a.calendar.SelectedDate(), want) {
		t.Errorf("selected = %v, want %v", a.calendar.SelectedDate(), want)
	}
	sel := false
	for r := 0; r < 6; r++ {
		for c := 0; c < 7; c++ {
			if cell := a.model.Weeks[r][c]; cell.Date.Day() == 1 &&
				cell.Date.Month() == time.July && cell.IsSelected {
				sel = true
			}
		}
	}
	if !sel {
		t.Error("model has no selected cell for July 1 after SelectDate")
	}
}

// TestActions_TodoLifecycle 验证新增/完成/删除通过视图动作落到领域服务。
func TestActions_TodoLifecycle(t *testing.T) {
	a := newTestApp(t)
	act := a.actions()

	act.AddTodo("买牛奶")
	if len(a.model.Todos) != 1 {
		t.Fatalf("after AddTodo todos = %d, want 1", len(a.model.Todos))
	}
	if a.model.Draft != "" {
		t.Errorf("draft = %q, want cleared after submit", a.model.Draft)
	}
	id := a.model.Todos[0].ID

	act.ToggleTodo(id)
	if !a.model.Todos[0].Done {
		t.Error("todo not marked done after ToggleTodo")
	}
	act.ToggleTodo(id)
	if a.model.Todos[0].Done {
		t.Error("todo still done after second ToggleTodo")
	}
	act.RemoveTodo(id)
	if len(a.model.Todos) != 0 {
		t.Errorf("after RemoveTodo todos = %d, want 0", len(a.model.Todos))
	}
}

// TestRefreshModel_PreservesInteractionState 验证交互态（Tab/草稿/视图）跨刷新保留。
func TestRefreshModel_PreservesInteractionState(t *testing.T) {
	a := newTestApp(t)
	a.model.Tab = 1
	a.model.ViewMode = 1
	a.model.Draft = "写周报"
	a.refreshModel()
	if a.model.Tab != 1 || a.model.ViewMode != 1 || a.model.Draft != "写周报" {
		t.Errorf("interaction state lost: tab=%d view=%d draft=%q",
			a.model.Tab, a.model.ViewMode, a.model.Draft)
	}
}

// TestCurrentTheme_FallsBack 验证主题 Provider 缺失时仍返回可用主题。
func TestCurrentTheme_FallsBack(t *testing.T) {
	a := &app{}
	if th := a.currentTheme(); th == nil || th.Palette.Background.A != 0xFF {
		t.Errorf("fallback theme = %+v, want opaque background", th)
	}
}

// TestRenderModel_WithActions 验证视图能基于 app 构建的模���渲染出月份标题。
func TestRenderModel_WithActions(t *testing.T) {
	a := newTestApp(t)
	m := a.model
	tt := mgo.NewTester(func(c *mgo.Context) {
		ui.Render(c, &m, a.currentTheme(), a.actions())
	}, 380, 520)
	if !tt.HasText("2026年7月") {
		t.Errorf("view missing month title, texts = %q", tt.Texts())
	}
}

// TestSaveConfig_WritesJSON 验证配置持久化落盘。
func TestSaveConfig_WritesJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")
	cfg := config.Default()
	cfg.Theme.Mode = "dark"
	if err := saveConfig(path, &cfg); err != nil {
		t.Fatalf("saveConfig: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if len(data) == 0 {
		t.Error("config file is empty")
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if loaded.Theme.Mode != "dark" {
		t.Errorf("reloaded theme mode = %q, want dark", loaded.Theme.Mode)
	}
}

// TestNextMidnightIsTomorrow 验证跨午夜刷新目标严格晚于当前时间（0 点触发）。
func TestNextMidnightIsTomorrow(t *testing.T) {
	now := time.Date(2026, 7, 24, 13, 40, 12, 0, time.Local)
	next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
		AddDate(0, 0, 1)
	if !next.After(now) {
		t.Errorf("next midnight %v is not after %v", next, now)
	}
	if next.Sub(now) != 10*time.Hour+19*time.Minute+48*time.Second {
		t.Errorf("duration to next midnight = %v", next.Sub(now))
	}
}

// TestDefaultConfigPath 验证显式路径优先。
func TestDefaultConfigPath(t *testing.T) {
	if got := defaultConfigPath("x/y.json"); got != "x/y.json" {
		t.Errorf("explicit path = %q, want x/y.json", got)
	}
	if got := defaultConfigPath(""); got == "" {
		t.Error("default path is empty")
	}
}

// TestDefaultIcon 验证内置托盘图标是合法 PNG。
func TestDefaultIcon(t *testing.T) {
	data := defaultIcon()
	if len(data) < 8 || string(data[1:4]) != "PNG" {
		t.Fatalf("defaultIcon is not a PNG: % x", data[:min(8, len(data))])
	}
}

// sameYMD 判断两个时间是否为同一公历日。
func sameYMD(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day()
}
