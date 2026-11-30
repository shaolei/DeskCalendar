package app

import (
	"testing"

	"github.com/shaolei/DeskCalendar/internal/infra/config"
	"github.com/shaolei/DeskCalendar/internal/theme"
	"github.com/shaolei/DeskCalendar/internal/ui"
	"github.com/shaolei/DeskCalendar/internal/weather"
)

// TestWeatherCard_MapsStatus 验证 weather.Status → ui.WeatherStatus 的映射与降级标识。
func TestWeatherCard_MapsStatus(t *testing.T) {
	cases := []struct {
		name   string
		snap   weather.Snapshot
		want   ui.WeatherStatus
		stale  bool
		source string
	}{
		{
			name: "ready",
			snap: weather.Snapshot{
				Status:  weather.StatusReady,
				Current: &weather.Weather{Source: "open-meteo", TempC: 21, ConditionText: "晴", Icon: "晴"},
			},
			want: ui.WeatherReady, source: "open-meteo",
		},
		{
			name: "stale",
			snap: weather.Snapshot{
				Status:  weather.StatusStale,
				Stale:   true,
				Current: &weather.Weather{Source: "open-meteo", TempC: 18},
			},
			want: ui.WeatherReady, stale: true, source: "open-meteo",
		},
		{
			name: "loading",
			snap: weather.Snapshot{Status: weather.StatusLoading},
			want: ui.WeatherLoading,
		},
		{
			name: "error",
			snap: weather.Snapshot{Status: weather.StatusError},
			want: ui.WeatherError,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mapSnapshot(tc.snap)
			if got.Status != tc.want {
				t.Errorf("Status = %v, want %v", got.Status, tc.want)
			}
			if got.Stale != tc.stale {
				t.Errorf("Stale = %v, want %v", got.Stale, tc.stale)
			}
			if got.Source != tc.source {
				t.Errorf("Source = %q, want %q", got.Source, tc.source)
			}
		})
	}
}

// TestWeatherCard_MapsForecast 验证预报项保留温度区间与图标。
func TestWeatherCard_MapsForecast(t *testing.T) {
	card := mapSnapshot(weather.Snapshot{
		Status:  weather.StatusReady,
		Current: &weather.Weather{Source: "qweather", TempC: 20, ConditionText: "晴", Icon: "晴"},
		Forecast: []*weather.Weather{
			{Source: "qweather", TempC: 26, LowC: 15, Icon: "云", ConditionText: "多云", Pop: 0.2},
			nil, // 空项必须被跳过
			{Source: "qweather", TempC: 24, LowC: 14, Icon: "阴", ConditionText: "阴"},
		},
	})
	if len(card.Forecast) != 2 {
		t.Fatalf("forecast items = %d, want 2 (nil skipped)", len(card.Forecast))
	}
	if !card.Forecast[0].HasRange || card.Forecast[0].LowC != 15 {
		t.Errorf("forecast[0] = %+v, want range with LowC 15", card.Forecast[0])
	}
}

// TestApplyTheme_SetsConfigMode 验证主题菜单动作写配置并应用覆盖。
func TestApplyTheme_SetsConfigMode(t *testing.T) {
	a := newTestApp(t)
	a.applyTheme("dark")
	if a.cfg.Theme.Mode != "dark" {
		t.Errorf("config theme mode = %q, want dark", a.cfg.Theme.Mode)
	}
	if cur := a.theme.Current(); cur == nil || cur.Scheme != theme.SchemeDark {
		t.Errorf("current theme = %+v, want dark scheme", cur)
	}
	a.applyTheme("system")
	if a.cfg.Theme.Mode != "system" {
		t.Errorf("config theme mode = %q, want system", a.cfg.Theme.Mode)
	}
}

// TestBuildMenu_Structure 验证托盘菜单包含全部入口且勾选态来自配置。
func TestBuildMenu_Structure(t *testing.T) {
	a := newTestApp(t)
	a.cfg.Display.ShowLunar = true
	a.cfg.Display.ShowHoliday = false
	a.cfg.Startup.AutoStart = false
	menu := a.buildMenu()
	want := []string{"显示/隐藏", "", "显示农历", "显示节假日", "开机启动", "", "主题", "", "退出"}
	items := menu.Items()
	if len(items) != len(want) {
		t.Fatalf("menu items = %d, want %d", len(items), len(want))
	}
	for i, it := range items {
		if want[i] == "" {
			continue // 分隔线无标签
		}
		if it.Label != want[i] {
			t.Errorf("item[%d].Label = %q, want %q", i, it.Label, want[i])
		}
	}
	if !items[2].IsChecked() {
		t.Error("显示农历 should be checked (config true)")
	}
	if items[3].IsChecked() {
		t.Error("显示节假日 should be unchecked (config false)")
	}
	if sub := items[6].Submenu; len(sub) != 3 {
		t.Errorf("theme submenu = %d items, want 3", len(sub))
	}
}

// TestConfigPersistsAcrossRerender 验证 rerender 会把配置写回磁盘。
func TestConfigPersistsAcrossRerender(t *testing.T) {
	a := newTestApp(t)
	a.cfg.Display.ShowLunar = false
	a.rerender()
	loaded, err := config.Load(a.cfgPath)
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if loaded.Display.ShowLunar {
		t.Error("ShowLunar=false was not persisted")
	}
}
