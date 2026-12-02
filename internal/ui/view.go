package ui

import (
	"fmt"
	"time"

	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/theme"
)

// 面板默认逻辑尺寸（DIP）。app 用同一组默认值创建 flyout，测试用于离屏渲染。
const (
	DefaultWidth  = 380
	DefaultHeight = 520

	// navButtonWidth 是顶栏「‹ / ›」导航按钮的固定宽度。
	//
	// 取 36 而非更窄的值，是因为 mygo v0.11.1 起给 Button 的标签加了
	// SingleLine（单行 + 超宽即省略号截断）：当按钮内容区宽度小于省略号宽度时，
	// 截断逻辑会返回空行，字形整个消失（v0.10.0 无此行为）。默认 padding 左右各
	// 14 DIP，字形约 4.4 DIP，实测 Width ≥ 36 才稳定显示；Width ≤ 34 会空白。
	// 若将来 mygo 修好该回归（窄宽度不再丢字形），可安全调小。
	navButtonWidth = 36
)

// Actions 是视图向上层（app）回报的用户意图。
//
// 视图本身不直接改领域状态：它把点击/输入收集为动作，由 app 在主线程
// 统一落库、持久化并重绘（单写者，ADR-07a 依赖方向：ui 不反向依赖 app）。
type Actions struct {
	// SelectDate 选中某日（点击网格格子）。
	SelectDate func(time.Time)
	// PrevMonth / NextMonth 翻月；GoToToday 回到今天。
	PrevMonth func()
	NextMonth func()
	GoToToday func()
	// AddTodo 新增待办（标题来自输入框）。
	AddTodo func(title string)
	// ToggleTodo 切换完成态；RemoveTodo 删除。
	ToggleTodo func(id string)
	RemoveTodo func(id string)
}

// Render 构建面板视图树。mygo 每帧调用它（输入后、状态变更后），因此
// 视图必须是 Model 的纯函数 + 就地回写交互态（Tab/ViewMode/Draft）。
//
// th 为映射后的 mygo 主题（见 ThemeOf）；app 在主题切换时重建并传入。
func Render(c *mgo.Context, m *Model, th *theme.Theme, act Actions) {
	t := ThemeOf(th)
	c.SetTheme(t)

	root := mgo.Column(c).Fill().Padding(12).Gap(8)
	root.Background(t.Background)
	root.Children(func() {
		header(c, m, t, act)
		if m.Weather != nil {
			weatherBand(c, m, t)
		}
		if m.ShowTodo {
			tabs(c, m)
		}
		if m.ViewMode == ViewTodo {
			todoList(c, m, t, act)
		} else {
			monthGrid(c, m, t, act)
			dayDetail(c, m, t)
		}
	})
}

// header 绘制顶栏：年月标题 + 上一月/下一月/今天导航。
func header(c *mgo.Context, m *Model, t *mgo.Theme, act Actions) {
	mgo.Row(c).Gap(6).AlignItems(mgo.Center).Children(func() {
		mgo.Textf(c, "%d年%d月", m.Year, int(m.Month)).FontSize(20).Bold()
		mgo.Spacer(c)
		if mgo.Button(c.Key("prev-month"), "‹").Label("上一月").Width(navButtonWidth).Clicked() && act.PrevMonth != nil {
			act.PrevMonth()
		}
		if mgo.Button(c.Key("next-month"), "›").Label("下一月").Width(navButtonWidth).Clicked() && act.NextMonth != nil {
			act.NextMonth()
		}
		if mgo.Button(c.Key("today"), "今天").Label("回到今天").Clicked() && act.GoToToday != nil {
			act.GoToToday()
		}
	})
}

// weatherBand 顶部天气卡片（含降级态；无数据时只显示占位，绝不阻塞日历）。
//
// 布局：第一行「图标 温度 天气文字」，其下是「今/明/后」三天温度区间横排。
// 用横排而非右侧竖列，避免窄面板里预报文字换行折成两行。
func weatherBand(c *mgo.Context, m *Model, t *mgo.Theme) {
	card := m.Weather
	mgo.Box(c.Key("weather")).FillWidth().Padding(8).Gap(4).Radius(t.Radius).
		Background(t.Surface).Children(func() {
		if card.Status == WeatherError || card.Current == nil {
			mgo.Text(c, "天气暂不可用").FontSize(13).TextColor(t.TextMuted)
			return
		}
		mgo.Row(c).Gap(8).AlignItems(mgo.Center).Children(func() {
			mgo.Text(c, card.Current.Icon).FontSize(22)
			mgo.Textf(c, "%.0f°", card.Current.TempC).FontSize(22).Bold()
			// 图标本身就是天气字（晴/云/雨…），与文字相同时不重复显示。
			if card.Current.ConditionText != card.Current.Icon {
				mgo.Text(c, card.Current.ConditionText).FontSize(13)
			}
			mgo.Spacer(c)
			if card.Stale {
				mgo.Text(c, "·旧数据").FontSize(10).TextColor(t.TextMuted)
			}
		})
		if len(card.Forecast) > 0 {
			labels := []string{"今", "明", "后"}
			mgo.Row(c).Gap(12).AlignItems(mgo.Center).Children(func() {
				for i, f := range card.Forecast {
					if i >= len(labels) {
						break
					}
					mgo.Textf(c, "%s %.0f°/%.0f°", labels[i], f.TempC, f.LowC).
						FontSize(11).TextColor(t.TextMuted).MaxLines(1)
				}
			})
		}
	})
}

// tabs 日历/待办视图切换条（仅在注入待办服务时显示）。
func tabs(c *mgo.Context, m *Model) {
	mgo.Tabs(c.Key("view-tabs"), &m.Tab, "日历", "待办")
	if m.Tab == 1 {
		m.ViewMode = ViewTodo
	} else {
		m.ViewMode = ViewCalendar
	}
}

// monthGrid 绘制 6×7 月网格：星期表头 + 每格（公历日 + 农历小字）。
func monthGrid(c *mgo.Context, m *Model, t *mgo.Theme, act Actions) {
	mgo.Row(c).Gap(0).Children(func() {
		for _, wd := range m.Weekdays {
			mgo.Text(c, wd).Grow(1).FontSize(12).TextColor(t.TextMuted).TextAlign(mgo.Center)
		}
	})
	mgo.Grid(c).Columns(7).Gap(1).Children(func() {
		for r := 0; r < 6; r++ {
			for col := 0; col < 7; col++ {
				monthCell(c, t, act, m.Weeks[r][col], r*7+col)
			}
		}
	})
}

// monthCell 绘制单格：今日/选中底色、公历日、农历小字、节假日红字。
//
// 每格都带一个「7月24日」形式的名字（Label），既让辅助技术读出日期，也让视图
// 测试能按日期精确点击到某一格。
func monthCell(c *mgo.Context, t *mgo.Theme, act Actions, cell Cell, idx int) {
	box := mgo.Box(c.Key(fmt.Sprintf("cell-%d", idx))).
		Focusable().Radius(t.Radius).Padding(3).Gap(1).Justify(mgo.Center).
		Label(fmt.Sprintf("%d月%d日", int(cell.Date.Month()), cell.Day))
	// 今日：浅强调底；选中：实强调底 + 反色文字。
	var dayColor, subColor mgo.Color
	switch {
	case cell.IsSelected:
		box.Background(t.Accent)
		dayColor, subColor = t.AccentText, t.AccentText.Alpha(0.85)
	case cell.IsToday:
		box.Background(t.Accent.Alpha(0.14))
		dayColor, subColor = t.Accent, t.TextMuted
	case !cell.InMonth:
		dayColor, subColor = t.TextMuted, t.TextMuted
	case cell.IsHoliday:
		dayColor, subColor = t.Danger, t.Danger
	default:
		dayColor, subColor = t.Text, t.TextMuted
	}
	if box.Clicked() && act.SelectDate != nil {
		act.SelectDate(cell.Date)
	}
	box.Children(func() {
		mgo.Text(c, fmt.Sprint(cell.Day)).FontSize(14).TextColor(dayColor)
		sub := cell.Lunar
		if cell.Holiday != "" {
			sub = cell.Holiday
		}
		if sub != "" {
			mgo.Text(c, sub).FontSize(9).TextColor(subColor).MaxLines(1)
		}
	})
}

// dayDetail 底栏：选中日的完整信息摘要（公历 + 农历 + 节气 + 节假日 + 干支）。
func dayDetail(c *mgo.Context, m *Model, t *mgo.Theme) {
	d := m.Detail
	mgo.Box(c.Key("detail")).FillWidth().Padding(8).Gap(2).Radius(t.Radius).
		Background(t.Surface).Children(func() {
		mgo.Text(c, d.Title).FontSize(13).Bold()
		row := d.Lunar
		for _, extra := range []string{d.Term, d.Festival, d.Holiday} {
			if extra != "" {
				row += " · " + extra
			}
		}
		if row != "" {
			mgo.Text(c, row).FontSize(12).TextColor(t.TextMuted)
		}
		if d.GanZhi != "" {
			mgo.Text(c, d.GanZhi).FontSize(11).TextColor(t.TextMuted)
		}
	})
}

// todoList 待办视图：列表（勾选/删除）+ 底部输入框。
func todoList(c *mgo.Context, m *Model, t *mgo.Theme, act Actions) {
	active := 0
	for _, it := range m.Todos {
		if !it.Done {
			active++
		}
	}
	// 标题已由 Tab 条给出「待办」，这里只补一行数量，省掉重复标题。
	if len(m.Todos) > 0 {
		mgo.Row(c).AlignItems(mgo.Center).Children(func() {
			mgo.Spacer(c)
			mgo.Textf(c, "%d 项待完成 / 共 %d 项", active, len(m.Todos)).
				FontSize(11).TextColor(t.TextMuted)
		})
	}

	mgo.Scroll(c.Key("todo-scroll")).Grow(1).Children(func() {
		if len(m.Todos) == 0 {
			mgo.Text(c, "暂无待办，在下方输入框添加").
				FontSize(12).TextColor(t.TextMuted).Padding(8)
			return
		}
		mgo.Column(c).Gap(2).Children(func() {
			for _, it := range m.Todos {
				todoRow(c, m, t, act, it)
			}
		})
	})

	input := mgo.TextInput(c.Key("todo-draft"), &m.Draft).
		Placeholder("输入待办，回车添加…").
		Label("新待办").FillWidth()
	if input.Submitted() && m.Draft != "" && act.AddTodo != nil {
		act.AddTodo(m.Draft)
	}
}

// todoRow 单行待办：勾选态标记 + 标题 + 截止时间 + 删除按钮。
func todoRow(c *mgo.Context, m *Model, t *mgo.Theme, act Actions, it *TodoItem) {
	mgo.Row(c.Key("todo-" + it.ID)).Gap(6).AlignItems(mgo.Center).
		Padding(4).Radius(t.Radius).Children(func() {
		done := it.Done
		if mgo.Checkbox(c.Key("done-"+it.ID), &done, "").Label("完成 "+it.Title).Changed() &&
			act.ToggleTodo != nil {
			act.ToggleTodo(it.ID)
		}
		titleColor := t.Text
		if it.Done {
			titleColor = t.TextMuted
		}
		mgo.Text(c, it.Title).Grow(1).FontSize(13).TextColor(titleColor)
		if it.Due != nil {
			dueColor := t.TextMuted
			if it.Overdue {
				dueColor = t.Danger
			}
			mgo.Text(c, it.Due.Format("01-02 15:04")).FontSize(10).TextColor(dueColor)
		}
		// 删除按钮用无底色的按钮基座，避免默认按钮的大内边距占满整行。
		del := mgo.ButtonBase(c.Key("del-"+it.ID)).
			Label("删除 "+it.Title).Padding(2, 6).Radius(t.Radius)
		if del.Hovered() {
			del.Background(t.Danger.Alpha(0.12))
		}
		if del.Clicked() && act.RemoveTodo != nil {
			act.RemoveTodo(it.ID)
		}
		del.Children(func() {
			mgo.Text(c, "✕").FontSize(12).TextColor(t.TextMuted)
		})
	})
}
