# PanelView 详细设计 — 90-UI（ADR-10 / mygo 控件树）

> 版本：v2.0 ｜ 最后更新：2026-11-30 ｜ 范围：**MVP（v1.0）** ｜ 包：`internal/ui`
> 关联：ADR-10（迁移至 mygo）、ADR-07a（依赖方向）、`50-Calendar`、`40-Theme`
> 取代：`CalendarView.md` / `MainWindow.md` / `Settings.md` / `TodoView.md` /
> `WeatherView.md` 中关于「自绘 + 像素推送」的实现描述（领域契约仍有效）。

---

## 1. 📦 package 设计

- **包名**：`ui`（Go package `internal/ui`）。
- **职责一句话**：把日历领域数据（`calendar.MonthGrid` / `DayInfo`）、待办、天气映射为
  **展示模型 `Model`**，再把它构建成 mygo 的**声明式控件树**（`ui.Render`）。
- **依赖方向**：
  - 依赖：`github.com/egoist/mygo/ui`（控件与布局）、`internal/calendar`（值对象）、
    `internal/theme`（`*theme.Theme` 值对象）。
  - **不依赖**：`internal/app`、`internal/todo`、`internal/weather`——领域对象由 `app`
    映射为 `Model`（ADR-07a 依赖倒置）。
- **对外公开符号**：`Model`、`Cell`、`DayDetail`、`TodoItem`、`WeatherCard`、
  `WeatherItem`、`ViewMode`、`NewMonthModel`、`NewDayDetail`、`Render`、`Actions`、
  `ThemeOf`、`DefaultWidth`、`DefaultHeight`。
- **边界**：
  - 归它管：展示模型构建、控件树布局与配色、交互事件上报（`Actions`）。
  - 不归它管：农历算法、节假日数据、持久化、窗口显隐、托盘菜单、天气拉取。

---

## 2. 📐 UML 类图

```mermaid
classDiagram
    class Model {
        +int Year
        +time.Month Month
        +[7]string Weekdays
        +[6][7]Cell Weeks
        +DayDetail Detail
        +bool ShowLunar
        +bool ShowHoliday
        +WeatherCard Weather
        +bool ShowTodo
        +ViewMode ViewMode
        +int Tab
        +string Draft
        +[]TodoItem Todos
    }
    class Actions {
        +func SelectDate(time.Time)
        +func PrevMonth()
        +func NextMonth()
        +func GoToToday()
        +func AddTodo(string)
        +func ToggleTodo(string)
        +func RemoveTodo(string)
    }
    class Render {
        <<function>>
        +Render(c, m, th, act)
    }
    class CalendarService {
        <<interface>>
        +MonthGrid() MonthGrid
        +GetDayInfo(date) DayInfo
        +SelectedDate() time.Time
    }
    class ThemeProvider {
        +Current() *Theme
    }
    class MygoUI {
        <<framework>>
        +Column / Row / Grid / Text
        +Tabs / TextInput / Button / Checkbox
        +Context.SetTheme(*Theme)
    }
    Render ..> Model : reads
    Render ..> Actions : reports
    Render ..> MygoUI : builds
    Model <.. CalendarService : NewMonthModel
    Model <.. ThemeProvider : ThemeOf
```

---

## 3. 🔄 数据流图

```mermaid
flowchart LR
    subgraph CALC["50-Calendar"]
        Lunar["lunar-go 农历/节气"]
        Holiday["holiday-cn 节假日/调休"]
        Svc["CalendarService"]
    end
    subgraph APP["internal/app"]
        Refresh["refreshModel()"]
        Act["actions()"]
    end
    subgraph UI["internal/ui"]
        Model["ui.Model"]
        Render["Render(c, *Model, theme, Actions)"]
    end
    subgraph FRAME["mygo"]
        Tree["控件树"] --> Paint["GPU 绘制"]
        Paint --> Panel["Flyout 面板"]
        Panel --> Input["点击 / 键入"]
    end
    Lunar --> Svc
    Holiday --> Svc
    Svc -->|MonthGrid / DayInfo| Refresh
    Refresh --> Model
    Model --> Render
    Render --> Tree
    Input --> Act
    Act -->|改领域状态| Refresh
```

- **数据源**：lunar-go（离线算法）、holiday-cn（嵌入 JSON）、`CalendarService`、
  `todo.Service`、`weather.Service`。
- **汇点**：mygo 每帧重建控件树并绘制到 flyout 面板。
- **触发重建**：用户点击（`Actions`）→ `app.rerender()` → `panel.Invalidate()`；
  天气刷新 / 跨午夜 → `panel.Update(func(){...})`。

---

## 4. 🎨 UI 原型图（ASCII）

```
┌──────────────────────────────────────────────┐
│  2026年11月                  ‹    ›    今天  │ ← 顶栏
├──────────────────────────────────────────────┤
│  晴  14°  当前             今 20°/8°  明 …   │ ← 天气带（无网时降级为「天气暂不可用」）
├──────────────────────────────────────────────┤
│  日历 │ 待办                                 │ ← Tab 条（注入待办服务时）
├──────────────────────────────────────────────┤
│  一   二   三   四   五   六   日             │ ← 星期表头（随 WeekStart 旋转）
│  26  27  28  29  30  31   1                  │
│  十七 十八 十九 二十 廿一 廿二 廿三            │ ← 农历小字（节气/节日优先）
│  2   3    4    5    6    7    8              │
│  廿四 廿五 廿六 廿七 廿八 立冬 三十            │
│  …                                            │
│ [30]  1    2    3    4    5    6             │ ← [30]=选中（强调色底 + 反色字）
│  廿二 廿三 廿四 廿五 廿六 廿七 廿八            │
├──────────────────────────────────────────────┤
│  2026年11月30日 周一                          │ ← 底栏日详情
│  农历十月廿二                                  │
│  丙午马年 己亥月 戊申日                        │
└──────────────────────────────────────────────┘
```

待办视图（Tab 条已给出「待办」标题，内容区只留一行数量统计）：

```
│  日历 | 待办                2 项待完成 / 共 3 项 │
│  ☑ 写周报（已完成，文字弱化）                  ✕ │
│  ☐ 团队周会              07-24 15:00（延期红字） ✕ │
│  ☐ 买牛奶                                      ✕ │
│  ┌──────────────────────────────────────────────┐ │
│  │ 输入待办，回车添加…                           │ │
│  └──────────────────────────────────────────────┘ │
```

删除按钮用 `ButtonBase`（无底色 + 小内边距）而非 `Button`：默认按钮的内边距会把
整行宽度撑开，行内会只剩一个巨大的按钮。悬停时叠一层 `Danger` 12% 底色。

天气带两行布局：第一行「图标 + 温度 + 天气文字（+ 旧数据角标）」，第二行
「今/明/后 三天温度区间」横排——早期版本把预报放右侧竖列，窄面板里会换行折成两行。

配色规则（来自 `theme.Palette`，经 `ThemeOf` 映射）：

| 情形 | 日数字色 | 底色 |
|---|---|---|
| 选中 | `AccentText` | `Accent` |
| 今日 | `Accent` | `Accent` @14% |
| 非当月 | `Muted` | 无 |
| 法定节假日 | `HolidayRed` | 无 |
| 其余 | `Foreground` | 无 |

---

## 5. 🗂 数据库设计

**N/A** — `ui` 无持久化；数据来自 `50-Calendar` / `60-Todo` / `70-Weather`。

---

## 6. 📡 Event / Signal 流程

```mermaid
sequenceDiagram
    participant U as 用户
    participant Tree as mygo 控件树
    participant Act as ui.Actions
    participant App as app.actions()
    participant Dom as 领域服务
    participant Panel as Flyout

    U->>Tree: 点击「7月24日」格子
    Tree->>Act: SelectDate(2026-07-24)
    Act->>App: 回调
    App->>Dom: SetSelectedDate / RefreshToday / AddTodo …
    App->>App: refreshModel()
    App->>Panel: Invalidate()
    Panel->>Tree: 下一帧用新 Model 重建
```

- `ui` 自身**无状态、无 goroutine**：`Model` 由 `app` 持有并就地更新交互态
  （`Tab` / `Draft` / `ViewMode`）。
- 交互上报统一走 `Actions` 回调，视图不直接调用领域服务。

---

## 7. 🔌 Plugin API

**N/A（MVP）** — 未来插件可在 `Model` 上叠加自定义标记（日程圆点等），
v1.4 经 `80-Plugin` 事件总线注入。

---

## 8. 🧩 Feature 生命周期

```mermaid
stateDiagram-v2
    [*] --> ModelBuilt: app.refreshModel()
    ModelBuilt --> TreeBuilt: Render(c, &Model, …)
    TreeBuilt --> Painted: mygo GPU 绘制
    Painted --> Interacted: 点击/键入
    Interacted --> ModelBuilt: Actions → 领域服务 → refreshModel
    Painted --> TreeBuilt: 天气/主题/跨午夜 → Invalidate
```

- 面板**每次显示新建、关闭即销毁**（`app.newPanel` + `OnClosed` 清空引用）。
  不要把它做成常驻窗口再在 `OnClose` 里 `PreventDefault` + `Hide`：托盘图标点击会先
  关闭（Hide）再打开（Show），表现为「点图标关不掉」。真正退出走托盘菜单 `App.Quit()`。

---

## 9. 📖 Go 接口定义

```go
package ui

import (
	"time"

	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/calendar"
	"github.com/shaolei/DeskCalendar/internal/theme"
)

// 面板默认逻辑尺寸（DIP）。
const (
	DefaultWidth  = 380
	DefaultHeight = 520
)

// Cell 月网格单格展示模型。
type Cell struct {
	Date       time.Time
	Day        int
	InMonth    bool
	IsToday    bool
	IsSelected bool
	Lunar      string
	Holiday    string
	IsHoliday  bool
	IsWorkday  bool
}

// DayDetail 底栏「选中日完整信息」摘要。
type DayDetail struct {
	Title    string
	Lunar    string
	Term     string
	Festival string
	Holiday  string
	GanZhi   string
}

// Model 构建面板所需的完整展示模型。
type Model struct {
	Year        int
	Month       time.Month
	Weekdays    [7]string
	Weeks       [6][7]Cell
	Detail      DayDetail
	ShowLunar   bool
	ShowHoliday bool
	Weather     *WeatherCard
	ShowTodo    bool

	ViewMode ViewMode
	Tab      int
	Draft    string
	Todos    []*TodoItem
}

// Actions 是视图向上层回报的用户意图。
type Actions struct {
	SelectDate func(time.Time)
	PrevMonth  func()
	NextMonth  func()
	GoToToday  func()
	AddTodo    func(title string)
	ToggleTodo func(id string)
	RemoveTodo func(id string)
}

// NewMonthModel 由 calendar.MonthGrid 构建网格部分展示模型。
func NewMonthModel(grid calendar.MonthGrid, showLunar, showHoliday bool) Model

// NewDayDetail 由 calendar.DayInfo 构建底栏摘要。
func NewDayDetail(info calendar.DayInfo) DayDetail

// Render 构建面板控件树（mygo 每帧调用）。
func Render(c *mgo.Context, m *Model, th *theme.Theme, act Actions)

// ThemeOf 把 theme.Theme 映射为 mygo 的 ui.Theme。
func ThemeOf(t *theme.Theme) *mgo.Theme
```

---

## 10. 🚀 Milestone 任务拆分

- **v1.0（MVP，已实现）**：
  - T1：`Model` 展示模型 + `NewMonthModel` / `NewDayDetail` 映射 — 验收：网格 42 格、
    表头随 `WeekStart` 旋转、农历/节假日按开关填充（单测覆盖）。
  - T2：`ui.Render` 控件树（顶栏 / 天气带 / Tab / 网格 / 底栏）— 验收：离屏渲染出
    可读日历（`TestRenderCalendarGolden`），真机面板显示同上。
  - T3：点击选日 / 上下月 / 今天 — 验收：`TestClickCellSelectsDate`、
    `TestClickNavButtons` 通过。
  - T4：待办视图（行勾选、删除、回车新增）— 验收：`TestTodoView_*` 通过。
  - T5：天气带 + 降级占位 — 验收：`TestWeatherBand_RendersAndDegrades` 通过。
- **v1.1**：调休补班「班」字角标；待办分组/筛选。
- **v1.2**：面板显隐动画（mygo `Transitions`）。
- **v1.3**：皮肤/字号自定义（`ThemeOf` 已留扩展点）。
- **v1.4**：插件叠加标记注入点。
