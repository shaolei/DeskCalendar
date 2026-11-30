package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/shaolei/DeskCalendar/internal/calendar"
	"github.com/shaolei/DeskCalendar/internal/infra/config"
	"github.com/shaolei/DeskCalendar/internal/todo"
)

// TestActions_NilServicesAreSafe 验证领域服务缺失时动作回调不 panic（降级路径）。
func TestActions_NilServicesAreSafe(t *testing.T) {
	cfg := config.Default()
	a := &app{cfg: &cfg, cfgPath: filepath.Join(t.TempDir(), "c.json")}
	a.refreshModel()
	act := a.actions()

	act.SelectDate(time.Now())
	act.PrevMonth()
	act.NextMonth()
	act.GoToToday()
	act.AddTodo("x")
	act.ToggleTodo("missing")
	act.RemoveTodo("missing")

	// 面板未创建时显隐/重绘也必须安全（托盘不可用等降级场景）。
	a.show()
	a.toggle()
	a.rerender()
}

// TestFindTodo 验证按 ID 在最近一次映射中定位领域对象。
func TestFindTodo(t *testing.T) {
	a := &app{}
	a.todos = []*todo.Todo{{ID: "a", Title: "写周报"}, {ID: "b", Title: "买牛奶"}}
	if got := a.findTodo("b"); got == nil || got.Title != "买牛奶" {
		t.Errorf("findTodo(b) = %+v, want 买牛奶", got)
	}
	if got := a.findTodo("zzz"); got != nil {
		t.Errorf("findTodo(zzz) = %+v, want nil", got)
	}
}

// TestPanelSize_Defaults 验证面板尺寸兜底到默认值。
func TestPanelSize_Defaults(t *testing.T) {
	a := &app{}
	if w, h := a.panelSize(); w != DefaultWidth || h != DefaultHeight {
		t.Errorf("panelSize = %dx%d, want %dx%d", w, h, DefaultWidth, DefaultHeight)
	}
	a.opts.Width, a.opts.Height = 420, 600
	if w, h := a.panelSize(); w != 420 || h != 600 {
		t.Errorf("panelSize = %dx%d, want 420x600", w, h)
	}
}

// TestRefreshModel_NoCalendarKeepsInteractionState 验证无日历服务时仍保留交互态。
func TestRefreshModel_NoCalendarKeepsInteractionState(t *testing.T) {
	cfg := config.Default()
	a := &app{
		cfg:     &cfg,
		cfgPath: filepath.Join(t.TempDir(), "c.json"),
	}
	a.model.Tab = 1
	a.model.Draft = "草稿"
	a.refreshModel()
	if a.model.Tab != 1 || a.model.Draft != "草稿" {
		t.Errorf("interaction state lost without calendar: tab=%d draft=%q",
			a.model.Tab, a.model.Draft)
	}
}

// TestTodayHighlightFollowsRefreshToday 验证跨午夜刷新后「今天」标记纠正到新的一天。
func TestTodayHighlightFollowsRefreshToday(t *testing.T) {
	svc, err := calendar.NewDefaultCalendarService(nil,
		calendar.WithToday(time.Date(2026, 7, 24, 23, 59, 0, 0, time.Local)))
	if err != nil {
		t.Fatalf("calendar service: %v", err)
	}
	svc.SetSelectedDate(time.Date(2026, 7, 24, 0, 0, 0, 0, time.Local))
	cfg := config.Default()
	a := &app{cfg: &cfg, cfgPath: filepath.Join(t.TempDir(), "c.json"), calendar: svc}
	a.refreshModel()

	marked := 0
	for r := 0; r < 6; r++ {
		for c := 0; c < 7; c++ {
			if a.model.Weeks[r][c].IsToday {
				marked++
				if a.model.Weeks[r][c].Date.Day() != 24 {
					t.Errorf("today marked on day %d, want 24", a.model.Weeks[r][c].Date.Day())
				}
			}
		}
	}
	if marked != 1 {
		t.Fatalf("today marked %d cells, want exactly 1", marked)
	}

	// RefreshToday 让「今天」回到真实系统日期（清除 WithToday 固定值）；再跳回今天
	// 所在月，网格应把真实今天标出来。
	svc.RefreshToday()
	a.actions().GoToToday()
	now := time.Now()
	found := false
	for r := 0; r < 6; r++ {
		for c := 0; c < 7; c++ {
			cell := a.model.Weeks[r][c]
			if cell.IsToday && cell.Date.Day() == now.Day() && cell.Date.Month() == now.Month() {
				found = true
			}
		}
	}
	if !found {
		t.Error("after RefreshToday the model has no today marker on the current date")
	}
}

// TestTodoItems_MapsDomainFields 验证领域字段映射到展示项。
func TestTodoItems_MapsDomainFields(t *testing.T) {
	repo, err := todo.NewJSONFileRepository(filepath.Join(t.TempDir(), "t.json"))
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	svc := todo.NewService(repo)
	past := time.Now().Add(-2 * time.Hour)
	if _, err := svc.Add(context.Background(), "过期任务", todo.AddOpts{Due: &past}); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, err := svc.Add(context.Background(), "普通任务", todo.AddOpts{}); err != nil {
		t.Fatalf("add: %v", err)
	}
	cfg := config.Default()
	a := &app{cfg: &cfg, cfgPath: filepath.Join(t.TempDir(), "c.json"), todo: svc}
	items, domains := a.todoItems()
	if len(items) != 2 || len(domains) != 2 {
		t.Fatalf("items=%d domains=%d, want 2/2", len(items), len(domains))
	}
	for _, it := range items {
		if it.Title == "过期任务" && !it.Overdue {
			t.Error("过期任务 should be marked overdue")
		}
		if it.Done {
			t.Errorf("%q should be active, not done", it.Title)
		}
	}
}
