// Package ui 用 mygo 原生控件树重建 DeskCalendar 面板视图（ADR-10）。
//
// 职责一句话：把日历领域数据（calendar.MonthGrid + 农历/节假日）、待办、天气
// 映射为 mygo UI 的声明式控件树，由 mygo 每帧按需重建（GPU 直接绘制，无需
// 自建位图与像素推送）。
//
// 依赖方向（ADR-07a）：
//   - 本包 import internal/calendar（仅取 MonthGrid/DayInfo 值对象）与
//     internal/theme（取 *Theme 值对象）;
//   - 框架层只 import github.com/egoist/mygo/ui（别名 mgo）;
//   - 绝不 import internal/app、internal/todo、internal/weather —— app 负责把
//     领域对象映射为本包的展示模型（Model），保持本包可独立单测。
package ui

import (
	"fmt"
	"time"

	"github.com/shaolei/DeskCalendar/internal/calendar"
)

// ViewMode 面板当前视图（Tab 切换）。
type ViewMode int

const (
	// ViewCalendar 日历视图（默认）。
	ViewCalendar ViewMode = iota
	// ViewTodo 待办视图。
	ViewTodo
)

// Cell 是月网格单格的展示视图模型（已扁平化自 calendar.Cell）。
type Cell struct {
	Date       time.Time
	Day        int    // 公历日
	InMonth    bool   // 是否属于当前月（补位格=false）
	IsToday    bool   // 是否今天
	IsSelected bool   // 是否选中
	Lunar      string // 农历小字（节气/农历节日/初一十五…）；ShowLunar=false 时为空
	Holiday    string // 节假日名（元旦…）；ShowHoliday=false 时为空
	IsHoliday  bool   // 法定节假日
	IsWorkday  bool   // 调休补班日
}

// DayDetail 底栏「选中日完整信息」摘要。
type DayDetail struct {
	Title    string // "2026年7月24日 周五"
	Lunar    string // "农历六月初十"
	Term     string // 节气（可空）
	Festival string // 农历节日（可空）
	Holiday  string // 法定节假日/调休（可空）
	GanZhi   string // 干支（可空）
}

// TodoItem 待办列表行的展示视图模型（由 app 从 todo.Todo 映射）。
type TodoItem struct {
	ID      string     // 待办 ID（点击命中后 app 据此定位领域对象）
	Title   string     // 标题
	Due     *time.Time // 截止时间，nil 表示无期限
	Done    bool       // 已完成
	Overdue bool       // 已延期（未完成且已过截止时间）
	DueSoon bool       // 即将到期/已到提醒
}

// WeatherStatus 天气加载状态（驱动降级态）。
type WeatherStatus int

const (
	// WeatherLoading 刷新中。
	WeatherLoading WeatherStatus = iota
	// WeatherReady 有数据（新鲜或降级旧数据）。
	WeatherReady
	// WeatherError 无网络且无缓存：整块降级。
	WeatherError
)

// WeatherItem 单条天气展示（当前实况或某日预报）。
// Icon 用 CJK 单字（晴/云/雨…），避免 emoji 在部分字体下缺字形。
type WeatherItem struct {
	TempC         float64 // 当前温度℃（预报时为该日最高温）
	LowC          float64 // 预报最低温℃（实况为 0）
	ConditionText string  // 天气文字：晴/多云/雨…
	Icon          string  // CJK 单字图标
	Pop           float64 // 降水概率 0..1（预报）
	HasRange      bool    // 是否含 LowC（预报项）
}

// WeatherCard 面板顶部天气卡片（含降级态）。
type WeatherCard struct {
	Status   WeatherStatus
	Current  *WeatherItem
	Forecast []*WeatherItem
	Source   string // "open-meteo" / "qweather"
	Stale    bool   // 降级旧数据（显示「·旧数据」角标）
}

// Model 是构建面板所需的完整展示模型。
//
// 它是 app 与视图之间唯一的数据契约：app 每帧（或状态变更后）调用 NewModel
// 重建领域部分，视图只读；Draft/Tab/ViewMode 是交互态，由视图就地回写。
type Model struct {
	Year     int
	Month    time.Month
	Weekdays [7]string  // 表头，按 grid.WeekStart 旋转为「第 0 列 = 周首」
	Weeks    [6][7]Cell // 6 行 7 列网格
	Detail   DayDetail

	ShowLunar   bool // 显示农历小字
	ShowHoliday bool // 高亮节假日
	Weather     *WeatherCard
	ShowTodo    bool // 注入待办服务时为 true：显示 Tab 条

	// 交互态（视图就地回写，app 不重置）。
	ViewMode ViewMode
	Tab      int    // Tab 条索引：0=日历 1=待办
	Draft    string // 待办输入框草稿
	Todos    []*TodoItem
}

// WeekdayLabels 中文星期表头（以 time.Weekday 索引：日=0…六=6）。
var WeekdayLabels = [7]string{"日", "一", "二", "三", "四", "五", "六"}

// rotateWeekdays 以 weekStart 为第 0 列重排中文星期表头，使表头与网格列对齐。
func rotateWeekdays(weekStart time.Weekday) [7]string {
	var out [7]string
	for i := 0; i < 7; i++ {
		out[i] = WeekdayLabels[(int(weekStart)+i)%7]
	}
	return out
}

// NewMonthModel 由 calendar.MonthGrid 构建网格部分展示模型。
// showLunar/showHoliday 控制农历小字与节假日高亮的显隐（来自 config.Display）。
func NewMonthModel(grid calendar.MonthGrid, showLunar, showHoliday bool) Model {
	m := Model{
		Year:        grid.Year,
		Month:       grid.Month,
		Weekdays:    rotateWeekdays(grid.WeekStart),
		ShowLunar:   showLunar,
		ShowHoliday: showHoliday,
	}
	for r := 0; r < 6; r++ {
		for c := 0; c < 7; c++ {
			src := grid.Weeks[r][c]
			cell := Cell{
				Date:       src.Date,
				Day:        src.Date.Day(),
				InMonth:    src.InCurrentMonth,
				IsToday:    src.IsToday,
				IsSelected: src.IsSelected,
			}
			if showLunar {
				cell.Lunar = lunarText(src.Lunar)
			}
			if showHoliday {
				cell.Holiday = src.Holiday.Name
				cell.IsHoliday = src.Holiday.IsHoliday
				cell.IsWorkday = src.Holiday.IsWorkday
			}
			m.Weeks[r][c] = cell
		}
	}
	return m
}

// NewDayDetail 由 calendar.DayInfo 构建底栏摘要。
func NewDayDetail(info calendar.DayInfo) DayDetail {
	d := DayDetail{
		Title: fmt.Sprintf("%d年%d月%d日 %s",
			info.Solar.Year, int(info.Solar.Month), info.Solar.Day, WeekdayName(info.Solar.Weekday)),
		Lunar:    lunarFullText(info.Lunar),
		Term:     info.Lunar.SolarTerm,
		Festival: info.Lunar.Festival,
		Holiday:  info.Holiday.Name,
	}
	if info.Lunar.GanZhiYear != "" {
		d.GanZhi = fmt.Sprintf("%s%s年 %s月 %s日",
			info.Lunar.GanZhiYear, info.Lunar.Zodiac, info.Lunar.GanZhiMonth, info.Lunar.GanZhiDay)
	}
	return d
}

// WeekdayName 返回「周一」形式的中文星期名。
func WeekdayName(w time.Weekday) string {
	return "周" + WeekdayLabels[int(w)]
}

// lunarText 选择格内农历小字优先级：节气 > 农历节日 > 农历日（初一/十五…）。
func lunarText(l calendar.LunarInfo) string {
	if l.SolarTerm != "" {
		return l.SolarTerm
	}
	if l.Festival != "" {
		return l.Festival
	}
	return l.DayStr
}

// lunarFullText 返回「农历六月初十」形式的完整农历表述。
func lunarFullText(l calendar.LunarInfo) string {
	if l.MonthStr == "" && l.DayStr == "" {
		return ""
	}
	return "农历" + l.MonthStr + l.DayStr
}
