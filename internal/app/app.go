// Package app 负责进程级装配（ADR-10：迁移至 mygo）。
//
// 与旧实现（自建 win32 窗口 + gg CPU 光栅 + gogpu/systray + 双 channel 命令循环）
// 相比，本包在 mygo 之上只做三件事：
//  1. 领域装配：配置、主题、日历、待办、天气服务；
//  2. 平台装配：mygo 托盘图标 + mygo flyout 面板 + 托盘右键菜单；
//  3. 状态编排：把用户动作（视图回调 / 托盘菜单）落到领域服务，重建展示模型，
//     再让 mygo 重绘（Window.Invalidate）。
//
// 线程模型由 mygo 保证：视图、事件回调、菜单回调都在主线程执行；后台
// goroutine（天气刷新、跨午夜刷新）只经 Window.Update 回到主线程改状态，
// 因此不再需要旧实现的 channel 命令通道与单写者手工纪律。
package app

import (
	"context"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	mgo "github.com/egoist/mygo/ui"
	"github.com/shaolei/DeskCalendar/internal/calendar"
	"github.com/shaolei/DeskCalendar/internal/infra/config"
	"github.com/shaolei/DeskCalendar/internal/theme"
	"github.com/shaolei/DeskCalendar/internal/todo"
	"github.com/shaolei/DeskCalendar/internal/ui"
	"github.com/shaolei/DeskCalendar/internal/weather"
)

// 面板默认逻辑尺寸（DIP）。
const (
	DefaultWidth  = 380
	DefaultHeight = 520
)

// Options 是 Run 的装配选项。生产环境由 main 填充。
type Options struct {
	// Width/Height 面板逻辑尺寸；0 用默认 380×520。
	Width, Height int
	// Icon 托盘图标 PNG 字节；空则使用内置默认图标。
	Icon []byte
	// Config/ConfigPath 退出前持久化的配置与路径。
	Config     *config.Config
	ConfigPath string

	// 以下为可注入依赖（nil 时使用生产实现/不启用对应功能）。
	Theme    *theme.ThemeProvider
	Calendar calendar.CalendarService
	Todo     *todo.Service
	Weather  *weather.Service

	// StartMinimized 为 true 时仅驻托盘、启动不弹面板（开机自启场景）。
	StartMinimized bool
}

// app 是运行时状态（全部在主线程读写，除标注的原子量）。
type app struct {
	opts    Options
	cfg     *config.Config
	cfgPath string
	// ctx 是进程生命周期上下文：退出时取消，用来收口后台刷新。
	ctx    context.Context
	cancel context.CancelFunc

	theme    *theme.ThemeProvider
	calendar calendar.CalendarService
	todo     *todo.Service
	weather  *weather.Service

	tray  *mygo.Tray
	panel *mygo.Window
	model ui.Model

	// reminder 是待办提醒调度器（注入待办服务时启动）。
	reminder *todo.ReminderService
	// releaseFast 交还「保持全速」的持有（见 keepRunning），退出时调用。
	releaseFast func()
	// todos 是待办列表的最近一次映射（点击回写时按 ID 定位领域对象）。
	todos []*todo.Todo
}

// Run 装配并启动 mygo 应用，返回即代表进程退出。
func Run(opts Options) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &app{opts: opts, ctx: ctx, cancel: cancel}

	cfg := opts.Config
	if cfg == nil {
		c := config.Default()
		cfg = &c
	}
	a.cfg = cfg
	a.cfgPath = defaultConfigPath(opts.ConfigPath)

	// ---- 领域服务装配（失败只降级，不阻塞启动）----
	if opts.Theme != nil {
		a.theme = opts.Theme
	} else if p, err := theme.NewProvider(); err == nil {
		a.theme = p
	} else {
		logf("DeskCalendar: theme provider unavailable: %v", err)
	}
	if opts.Calendar != nil {
		a.calendar = opts.Calendar
	} else if c, err := calendar.NewDefaultCalendarService(nil); err == nil {
		a.calendar = c
	} else {
		logf("DeskCalendar: calendar service unavailable: %v", err)
	}
	a.todo = opts.Todo
	a.weather = opts.Weather

	mygo.App.SetName("DeskCalendar")
	mygo.App.WhenReady(a.ready)

	// 关窗即隐藏：面板是常驻托盘应用，真正的退出走托盘「退出」。
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if a.tray != nil {
			a.tray.Destroy()
		}
		if a.weather != nil {
			a.weather.Stop()
		}
		if a.reminder != nil {
			_ = a.reminder.Stop()
		}
		if a.releaseFast != nil {
			a.releaseFast()
		}
		a.cancel()
		_ = config.Save(a.cfgPath, *a.cfg)
	})

	return mygo.App.Run()
}

// ready 在应用就绪后创建托盘、面板与托盘菜单。
func (a *app) ready() {
	icon := a.opts.Icon
	if len(icon) == 0 {
		icon = defaultIcon()
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      "deskcalendar",
		Icon:    icon,
		ToolTip: "DeskCalendar",
	})
	if err != nil {
		logf("DeskCalendar: tray unavailable: %v", err)
		return
	}
	a.tray = tray

	a.refreshModel()
	menu := a.buildMenu()
	// 左键切换面板、右键弹出菜单。Linux 的 AppIndicator 只支持菜单、不提供点击
	// 事件与图标位置，故把菜单直接挂到图标上作为唯一入口（面板从屏幕中央弹出）。
	if runtime.GOOS == "linux" {
		tray.SetMenu(menu)
	} else {
		tray.OnClick(a.toggle)
		tray.OnRightClick(func() {
			if a.panel != nil {
				a.panel.Hide()
			}
			// 菜单只在此次弹出期间挂载，保证之后的左键仍可切换面板。
			tray.SetMenu(menu)
			defer tray.SetMenu(nil)
			tray.PopUpMenu()
		})
	}

	if a.weather != nil {
		a.weather.SetOnUpdate(func() {
			if p := a.panel; p != nil {
				p.Update(func() { a.refreshModel() })
			}
		})
		go a.weather.Start(a.ctx)
	}
	a.startReminders()
	a.startMidnightRefresh()
	a.keepRunning()

	// 启动即显隐策略：开机自启（mygo 的 Run 项会带 --mygo-opened-at-login 启动）
	// 或显式 --minimized 时只驻托盘，等用户点图标才弹面板；正常启动直接弹面板。
	if !a.opts.StartMinimized && !mygo.App.WasOpenedAtLogin() {
		a.show()
	}
}

// keepRunning 让应用在面板隐藏时仍保持全速运行。
//
// 本应用是常驻托盘的应用：面板通常不可见，而后台仍在跑天气刷新（30 分钟一次）
// 与待办提醒扫描（30 秒一次）。Windows 会像 macOS 的 App Nap 一样，把「看不见的
// 进程」降频并挪到混合架构的能效核上，导致提醒延迟、跨午夜刷新漂移。
// mygo 的 Power.KeepRunning 正是为此提供的（v0.11.1 起在 Windows 上真正生效）。
//
// release 在退出时调用，把节流交还给系统。
func (a *app) keepRunning() {
	a.releaseFast = mygo.Power.KeepRunning("DeskCalendar 的后台刷新与提醒")
}
func (a *app) panelSize() (int, int) {
	w, h := a.opts.Width, a.opts.Height
	if w <= 0 {
		w = DefaultWidth
	}
	if h <= 0 {
		h = DefaultHeight
	}
	return w, h
}

// newPanel 创建一个 flyout 面板：贴着托盘图标弹出，点图标 / 点外部 / Escape
// 由 mygo 负责关闭（Focusable）。
//
// 每次显示都新建、关闭即销毁（与 mygo 的 menubar-flyout 示例一致）。这样
// 「点图标关闭」不会与「点图标打开」的时序打架——若复用一个常驻窗口并在
// OnClose 里 PreventDefault + Hide，图标点击会先关（Hide）再开（Show），
// 表现为「点了关不掉」。
func (a *app) newPanel() *mygo.Window {
	w, h := a.panelSize()
	panel := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:         a.tray,
		Placement:    mygo.PlacementBottom,
		Gap:          6,
		Width:        w,
		Height:       h,
		Focusable:    true,
		Shadow:       true,
		CornerRadius: 12,
		Content: mgo.View(func(c *mgo.Context) {
			ui.Render(c, &a.model, a.currentTheme(), a.actions())
		}),
	})
	panel.OnClosed(func() {
		if a.panel == panel {
			a.panel = nil
		}
	})
	return panel
}

// currentTheme 返回当前生效的 DeskCalendar 主题（无 Provider 时用内嵌默认）。
func (a *app) currentTheme() *theme.Theme {
	if a.theme != nil {
		if t := a.theme.Current(); t != nil {
			return t
		}
	}
	return fallbackTheme()
}

// actions 把视图回调接到应用状态（视图是 Model 的纯函数，改动集中在此）。
func (a *app) actions() ui.Actions {
	return ui.Actions{
		SelectDate: func(d time.Time) {
			if a.calendar == nil {
				return
			}
			a.calendar.SetSelectedDate(d)
			a.rerender()
		},
		PrevMonth: func() {
			if a.calendar == nil {
				return
			}
			a.calendar.PrevMonth()
			a.rerender()
		},
		NextMonth: func() {
			if a.calendar == nil {
				return
			}
			a.calendar.NextMonth()
			a.rerender()
		},
		GoToToday: func() {
			if a.calendar == nil {
				return
			}
			a.calendar.GoToToday()
			a.rerender()
		},
		AddTodo: func(title string) {
			if a.todo == nil {
				return
			}
			if _, err := a.todo.Add(context.Background(), title, todo.AddOpts{}); err == nil {
				a.model.Draft = ""
			}
			a.rerender()
		},
		ToggleTodo: func(id string) {
			if a.todo == nil {
				return
			}
			t := a.findTodo(id)
			if t == nil {
				return
			}
			if t.Status == todo.StatusActive {
				_, _ = a.todo.Complete(context.Background(), id)
			} else {
				_, _ = a.todo.Reopen(context.Background(), id)
			}
			a.rerender()
		},
		RemoveTodo: func(id string) {
			if a.todo == nil {
				return
			}
			_ = a.todo.Remove(context.Background(), id)
			a.rerender()
		},
	}
}

// findTodo 按 ID 在最近一次映射的待办列表中定位领域对象。
func (a *app) findTodo(id string) *todo.Todo {
	for _, t := range a.todos {
		if t.ID == id {
			return t
		}
	}
	return nil
}

// refreshModel 重建展示模型（保留交互态：Tab / ViewMode / Draft）。
func (a *app) refreshModel() {
	m := &a.model
	tab, draft, view := m.Tab, m.Draft, m.ViewMode

	if a.calendar != nil {
		grid := a.calendar.MonthGrid()
		next := ui.NewMonthModel(grid, a.cfg.Display.ShowLunar, a.cfg.Display.ShowHoliday)
		next.Detail = ui.NewDayDetail(a.calendar.GetDayInfo(a.calendar.SelectedDate()))
		next.ShowTodo = a.todo != nil
		next.Weather = a.weatherCard()
		next.Tab, next.Draft, next.ViewMode = tab, draft, view
		next.Todos, a.todos = a.todoItems()
		*m = next
		return
	}
	// 无日历服务（测试/降级）：至少保留交互态与 ShowTodo 标志。
	m.ShowTodo = a.todo != nil
	m.Weather = a.weatherCard()
	m.Todos, a.todos = a.todoItems()
}

// todoItems 把 todo.Todo 映射为展示项并缓存领域对象供回写定位。
func (a *app) todoItems() ([]*ui.TodoItem, []*todo.Todo) {
	if a.todo == nil {
		return nil, nil
	}
	todos, err := a.todo.List(context.Background(), todo.ListFilter{})
	if err != nil {
		return nil, nil
	}
	now := time.Now()
	items := make([]*ui.TodoItem, 0, len(todos))
	for _, t := range todos {
		items = append(items, &ui.TodoItem{
			ID:      t.ID,
			Title:   t.Title,
			Due:     t.Due,
			Done:    t.Status == todo.StatusDone,
			Overdue: t.IsOverdue(now),
			DueSoon: t.IsDueForReminder(now),
		})
	}
	return items, todos
}

// weatherCard 把 weather.Snapshot 映射为视图卡片（ui 不反向依赖 internal/weather）。
func (a *app) weatherCard() *ui.WeatherCard {
	if a.weather == nil {
		return nil
	}
	return mapSnapshot(a.weather.Snapshot())
}

// mapSnapshot 是 weather.Snapshot → ui.WeatherCard 的纯映射函数（可单测）。
func mapSnapshot(s weather.Snapshot) *ui.WeatherCard {
	card := &ui.WeatherCard{Stale: s.Stale}
	if s.Current != nil {
		card.Source = s.Current.Source
	} else if len(s.Forecast) > 0 && s.Forecast[0] != nil {
		card.Source = s.Forecast[0].Source
	}
	switch s.Status {
	case weather.StatusReady, weather.StatusStale:
		card.Status = ui.WeatherReady
	case weather.StatusLoading:
		card.Status = ui.WeatherLoading
	default:
		card.Status = ui.WeatherError
	}
	if s.Current != nil {
		card.Current = &ui.WeatherItem{
			TempC:         s.Current.TempC,
			ConditionText: s.Current.ConditionText,
			Icon:          s.Current.Icon,
		}
	}
	for _, f := range s.Forecast {
		if f == nil {
			continue
		}
		card.Forecast = append(card.Forecast, &ui.WeatherItem{
			TempC:         f.TempC,
			LowC:          f.LowC,
			ConditionText: f.ConditionText,
			Icon:          f.Icon,
			Pop:           f.Pop,
			HasRange:      true,
		})
	}
	return card
}

// rerender 重建模型并请求 mygo 重绘（主线程）。
func (a *app) rerender() {
	a.refreshModel()
	if a.panel != nil {
		a.panel.Invalidate()
	}
	_ = config.Save(a.cfgPath, *a.cfg)
}

// show 显示面板（锚定到托盘图标由 mygo 负责）。
// show 显示面板：每次新建一个 flyout（锚定到托盘图标由 mygo 负责）。
func (a *app) show() {
	if a.tray == nil {
		return
	}
	a.refreshModel()
	a.panel = a.newPanel()
	a.panel.Show()
}

// toggle 左键点托盘：已显示则关闭，否则新建并显示。
func (a *app) toggle() {
	if a.panel != nil {
		a.panel.Close() // OnClosed 清空 a.panel：关闭即销毁
		return
	}
	a.show()
}

// startMidnightRefresh 在每日 00:00 重建模型，使「今天」高亮跨午夜后自动纠正。
// 进程退出（a.ctx 取消）时立即收口，杜绝 goroutine 泄漏。
func (a *app) startMidnightRefresh() {
	go func() {
		for {
			now := time.Now()
			next := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).
				AddDate(0, 0, 1)
			timer := time.NewTimer(time.Until(next))
			select {
			case <-a.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if a.panel == nil {
				return
			}
			a.panel.Update(func() {
				if a.calendar != nil {
					a.calendar.RefreshToday()
				}
				a.refreshModel()
			})
		}
	}()
}

// defaultConfigPath 返回配置文件路径（显式优先，其次标准用户配置目录）。
func defaultConfigPath(explicit string) string {
	if explicit != "" {
		return explicit
	}
	if p, err := config.DefaultPath(); err == nil {
		return p
	}
	return "config.json"
}
