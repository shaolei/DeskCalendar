package ui

import (
	"fmt"
	"testing"
	"time"

	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/calendar"
)

// newTestCalendar 构造确定性的日历服务（2026-07-24 选中）。
func newTestCalendar(t *testing.T) calendar.CalendarService {
	t.Helper()
	svc, err := calendar.NewDefaultCalendarService(nil)
	if err != nil {
		t.Fatalf("NewDefaultCalendarService: %v", err)
	}
	svc.SetSelectedDate(time.Date(2026, 7, 24, 0, 0, 0, 0, time.Local))
	return svc
}

// testModel 构造一个确定性的展示模型（2026-07-24 选中，含农历与节假日）。
func testModel(t *testing.T) *Model {
	t.Helper()
	svc := newTestCalendar(t)
	m := NewMonthModel(svc.MonthGrid(), true, true)
	m.Detail = NewDayDetail(svc.GetDayInfo(svc.SelectedDate()))
	return &m
}

// TestNewMonthModel_GridAndHeader 验证网格尺寸、表头随周首旋转、农历/节假日填充。
func TestNewMonthModel_GridAndHeader(t *testing.T) {
	svc := newTestCalendar(t)
	m := NewMonthModel(svc.MonthGrid(), true, true)
	if m.Year != 2026 || m.Month != time.July {
		t.Errorf("year/month = %d/%v, want 2026/July", m.Year, m.Month)
	}
	// 周一为周首（CalendarService 以 time.Monday 生成网格）。
	if got, want := m.Weekdays[0], "一"; got != want {
		t.Errorf("weekday[0] = %q, want %q (Monday first)", got, want)
	}
	// 2026-07-24 是周五，必须落在网格中且标记为选中。
	found := false
	for r := 0; r < 6; r++ {
		for c := 0; c < 7; c++ {
			cell := m.Weeks[r][c]
			if cell.Date.Day() == 24 && cell.Date.Month() == time.July && cell.IsSelected {
				found = true
				if !cell.InMonth {
					t.Error("July 24 must be in the current month")
				}
			}
		}
	}
	if !found {
		t.Error("July 24 was not marked as the selected cell")
	}
}

// TestNewMonthModel_HidesLunarAndHoliday 验证显示开关生效（来自 config.Display）。
func TestNewMonthModel_HidesLunarAndHoliday(t *testing.T) {
	svc := newTestCalendar(t)
	m := NewMonthModel(svc.MonthGrid(), false, false)
	for r := 0; r < 6; r++ {
		for c := 0; c < 7; c++ {
			cell := m.Weeks[r][c]
			if cell.Lunar != "" {
				t.Fatalf("cell[%d][%d].Lunar = %q, want empty when ShowLunar=false", r, c, cell.Lunar)
			}
			if cell.Holiday != "" || cell.IsHoliday {
				t.Fatalf("cell[%d][%d] has holiday data with ShowHoliday=false", r, c)
			}
		}
	}
}

// TestNewDayDetail 验证底栏摘要含公历、农历与干支。
func TestNewDayDetail(t *testing.T) {
	svc := newTestCalendar(t)
	d := NewDayDetail(svc.GetDayInfo(time.Date(2026, 7, 24, 0, 0, 0, 0, time.Local)))
	if d.Title != "2026年7月24日 周五" {
		t.Errorf("Title = %q", d.Title)
	}
	if d.Lunar == "" || d.Lunar[:len("农历")] != "农历" {
		t.Errorf("Lunar = %q, want 农历…", d.Lunar)
	}
	if d.GanZhi == "" {
		t.Error("GanZhi is empty, want 干支 string")
	}
}

// TestRender_ShowsMonthAndDetail 验证视图树渲染出标题/表头/底栏日期文本。
func TestRender_ShowsMonthAndDetail(t *testing.T) {
	svc := newTestCalendar(t)
	m := NewMonthModel(svc.MonthGrid(), true, true)
	m.Detail = NewDayDetail(svc.GetDayInfo(svc.SelectedDate()))

	tt := mgo.NewTester(func(c *mgo.Context) { Render(c, &m, nil, Actions{}) },
		DefaultWidth, DefaultHeight)
	for _, want := range []string{"2026年7月", "上一月", "下一月", "回到今天", "2026年7月24日 周五"} {
		if _, ok := tt.Find(want); !ok {
			t.Errorf("view does not show %q", want)
		}
	}
}

// TestClickCellSelectsDate 验证点击格子把日期回传给上层（Actions.SelectDate）。
func TestClickCellSelectsDate(t *testing.T) {
	svc := newTestCalendar(t)
	m := NewMonthModel(svc.MonthGrid(), true, true)
	// 网格第 0 行第 1 列（周一为周首时是 6 月 30 日，一定存在）。
	want := m.Weeks[0][1].Date
	var got time.Time
	tt := mgo.NewTester(func(c *mgo.Context) {
		Render(c, &m, nil, Actions{SelectDate: func(d time.Time) { got = d }})
	}, DefaultWidth, DefaultHeight)
	label := fmt.Sprintf("%d月%d日", int(want.Month()), want.Day())
	if err := tt.Click(label); err != nil {
		t.Fatalf("click cell %q: %v", label, err)
	}
	if !got.Equal(want) {
		t.Errorf("SelectDate got %v, want %v", got, want)
	}
}

// TestClickNavButtons 验证上一月/下一月/今天按钮回调。
func TestClickNavButtons(t *testing.T) {
	svc := newTestCalendar(t)
	m := NewMonthModel(svc.MonthGrid(), true, true)
	var prev, next, today int
	tt := mgo.NewTester(func(c *mgo.Context) {
		Render(c, &m, nil, Actions{
			PrevMonth: func() { prev++ },
			NextMonth: func() { next++ },
			GoToToday: func() { today++ },
		})
	}, DefaultWidth, DefaultHeight)
	for _, label := range []string{"上一月", "下一月", "回到今天"} {
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v", label, err)
		}
	}
	if prev != 1 || next != 1 || today != 1 {
		t.Errorf("prev/next/today = %d/%d/%d, want 1/1/1", prev, next, today)
	}
}

// TestTodoView_ListsAndToggles 验证待办视图渲染行并回报完成态切换。
func TestTodoView_ListsAndToggles(t *testing.T) {
	due := time.Date(2026, 7, 24, 15, 0, 0, 0, time.Local)
	m := Model{
		ShowTodo: true,
		ViewMode: ViewTodo,
		Tab:      1,
		Todos: []*TodoItem{
			{ID: "a", Title: "团队周会", Due: &due, Overdue: true},
			{ID: "b", Title: "写周报", Done: true},
		},
	}
	var toggled []string
	tt := mgo.NewTester(func(c *mgo.Context) {
		Render(c, &m, nil, Actions{ToggleTodo: func(id string) { toggled = append(toggled, id) }})
	}, DefaultWidth, DefaultHeight)

	if !tt.HasText("团队周会") || !tt.HasText("写周报") {
		t.Fatalf("todo rows not rendered, texts = %q", tt.Texts())
	}
	if !tt.HasText("1 项待完成") {
		t.Errorf("active count not rendered, texts = %q", tt.Texts())
	}
	if err := tt.Click("完成 团队周会"); err != nil {
		t.Fatalf("click done checkbox: %v", err)
	}
	if len(toggled) != 1 || toggled[0] != "a" {
		t.Errorf("toggled = %v, want [a]", toggled)
	}
}

// TestTodoView_SubmitAddsTodo 验证回车提交草稿时回报 AddTodo。
func TestTodoView_SubmitAddsTodo(t *testing.T) {
	m := Model{ShowTodo: true, ViewMode: ViewTodo, Tab: 1}
	var added []string
	tt := mgo.NewTester(func(c *mgo.Context) {
		Render(c, &m, nil, Actions{AddTodo: func(title string) { added = append(added, title) }})
	}, DefaultWidth, DefaultHeight)

	if err := tt.Click("新待办"); err != nil {
		t.Fatalf("focus draft input: %v", err)
	}
	tt.Type("买牛奶")
	tt.Key(0, mgo.KeyEnter)
	if len(added) != 1 || added[0] != "买牛奶" {
		t.Errorf("added = %v, want [买牛奶]", added)
	}
}

// TestWeatherBand_RendersAndDegrades 验证天气带正常与降级两种形态。
func TestWeatherBand_RendersAndDegrades(t *testing.T) {
	m := Model{
		Weather: &WeatherCard{
			Status:  WeatherReady,
			Current: &WeatherItem{TempC: 23, ConditionText: "多云", Icon: "云"},
			Forecast: []*WeatherItem{
				{TempC: 27, LowC: 18, HasRange: true},
				{TempC: 29, LowC: 19, HasRange: true},
			},
		},
	}
	tt := mgo.NewTester(func(c *mgo.Context) { Render(c, &m, nil, Actions{}) },
		DefaultWidth, DefaultHeight)
	for _, want := range []string{"云", "23°", "多云"} {
		if !tt.HasText(want) {
			t.Errorf("weather band missing %q, texts = %q", want, tt.Texts())
		}
	}

	m.Weather = &WeatherCard{Status: WeatherError}
	tt2 := mgo.NewTester(func(c *mgo.Context) { Render(c, &m, nil, Actions{}) },
		DefaultWidth, DefaultHeight)
	if !tt2.HasText("天气暂不可用") {
		t.Errorf("degraded band missing placeholder, texts = %q", tt2.Texts())
	}
}
