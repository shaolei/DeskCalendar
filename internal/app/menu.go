package app

import (
	"github.com/egoist/mygo"
)

// buildMenu 构建托盘右键菜单：显示/隐藏、显示开关、主题、开机启动、退出。
//
// 所有回调都在 mygo 的主线程执行，因此可以直接改 cfg 并持久化（新架构不再
// 需要旧的「菜单回调只发命令」纪律；线程安全由框架保证）。
func (a *app) buildMenu() *mygo.Menu {
	showLunar := &mygo.MenuItem{
		Label:   "显示农历",
		Type:    mygo.MenuItemCheckbox,
		Checked: a.cfg.Display.ShowLunar,
		Click: func(it *mygo.MenuItem, _ *mygo.Window) {
			a.cfg.Display.ShowLunar = it.IsChecked()
			a.rerender()
		},
	}
	showHoliday := &mygo.MenuItem{
		Label:   "显示节假日",
		Type:    mygo.MenuItemCheckbox,
		Checked: a.cfg.Display.ShowHoliday,
		Click: func(it *mygo.MenuItem, _ *mygo.Window) {
			a.cfg.Display.ShowHoliday = it.IsChecked()
			a.rerender()
		},
	}
	autoStart := &mygo.MenuItem{
		Label:   "开机启动",
		Type:    mygo.MenuItemCheckbox,
		Checked: a.cfg.Startup.AutoStart,
		Click: func(it *mygo.MenuItem, _ *mygo.Window) {
			enabled := it.IsChecked()
			if err := mygo.App.SetOpenAtLogin(enabled); err != nil {
				// 失败时回滚勾选态，避免菜单显示与实际注册不一致。
				it.SetChecked(!enabled)
				return
			}
			a.cfg.Startup.AutoStart = enabled
			_ = saveConfig(a.cfgPath, a.cfg)
		},
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示/隐藏", Click: func(*mygo.MenuItem, *mygo.Window) { a.toggle() }},
		mygo.Separator(),
		showLunar,
		showHoliday,
		autoStart,
		mygo.Separator(),
		{Label: "主题", Submenu: []*mygo.MenuItem{
			{Label: "浅色", Click: func(*mygo.MenuItem, *mygo.Window) { a.applyTheme("light") }},
			{Label: "深色", Click: func(*mygo.MenuItem, *mygo.Window) { a.applyTheme("dark") }},
			{Label: "跟随系统", Click: func(*mygo.MenuItem, *mygo.Window) { a.applyTheme("system") }},
		}},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

// applyTheme 应用主题模式：写配置 + 应用覆盖 + 重绘。
//
// mygo 自身也跟随系统浅/深（Theme.SetSource），因此 "system" 除了清除覆盖，
// 还要把 mygo 的外观来源交回系统。mygo 的 Theme 模块要求应用已在运行，故仅在
// 应用就绪时转发（单测路径下只验证配置与主题覆盖）。
func (a *app) applyTheme(mode string) {
	a.cfg.Theme.Mode = mode
	if a.theme != nil {
		if err := a.theme.ApplyMode(mode); err != nil {
			// 非法模式不会出现在菜单里；失败即保持原状。
			return
		}
	}
	applyMygoThemeSource(mode)
	a.rerender()
}

// applyMygoThemeSource 把主题模式转发给 mygo 的外观来源（需应用已就绪）。
func applyMygoThemeSource(mode string) {
	if !mygo.App.IsReady() {
		return
	}
	switch mode {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}
}
