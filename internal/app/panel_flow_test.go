package app

import (
	"testing"

	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/ui"
)

// TestPanelFlow_CalendarToTodo 验证面板内从日历切到待办、输入并回车新增，
// 再点完成切换状态的端到端交互（视图树 + Actions 一起验证）。
func TestPanelFlow_CalendarToTodo(t *testing.T) {
	a := newTestApp(t)
	m := &a.model
	// 视图回调里用 a.model 的实时快照，模拟 app 的 Content 闭包。
	render := func(c *mgo.Context) {
		ui.Render(c, m, a.currentTheme(), a.actions())
	}
	tt := mgo.NewTester(render, ui.DefaultWidth, ui.DefaultHeight)

	// 起始在日历视图。
	if !tt.HasText("2026年7月") {
		t.Fatalf("calendar view not shown, texts = %q", tt.Texts())
	}
	if err := tt.Click("待办"); err != nil {
		t.Fatalf("click 待办 tab: %v", err)
	}
	if a.model.ViewMode != ui.ViewTodo {
		t.Fatalf("ViewMode = %v, want ViewTodo after clicking the tab", a.model.ViewMode)
	}

	// 输入框回车新增待办。
	if err := tt.Click("新待办"); err != nil {
		t.Fatalf("focus draft: %v", err)
	}
	tt.Type("团队周会")
	tt.Key(0, mgo.KeyEnter)
	if len(a.model.Todos) != 1 {
		t.Fatalf("todos = %d after submit, want 1", len(a.model.Todos))
	}
	title := a.model.Todos[0].Title
	if title != "团队周会" {
		t.Errorf("todo title = %q, want 团队周会", title)
	}
	if a.model.Draft != "" {
		t.Errorf("draft = %q, want cleared after submit", a.model.Draft)
	}

	// 点勾选框切完成态。
	if err := tt.Click("完成 " + title); err != nil {
		t.Fatalf("click done checkbox: %v", err)
	}
	if !a.model.Todos[0].Done {
		t.Errorf("todo %q still active after clicking its checkbox", title)
	}

	// 切回日历视图仍然显示月份标题。
	if err := tt.Click("日历"); err != nil {
		t.Fatalf("click 日历 tab: %v", err)
	}
	if a.model.ViewMode != ui.ViewCalendar {
		t.Errorf("ViewMode = %v, want ViewCalendar", a.model.ViewMode)
	}
}
