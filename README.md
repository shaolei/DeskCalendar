# DeskCalendar

Windows 托盘日历：点击通知区图标弹出一个日历面板，替代系统自带的日历弹窗。
公历 + 农历/节气/节假日/调休完全离线，另有待办与天气。

> **v2.0 / ADR-10**：桌面层已整体迁移到
> [`github.com/egoist/mygo`](https://github.com/egoist/mygo)——窗口、托盘、面板定位、
> 控件树、无障碍全部交给框架，本项目只保留领域层与「模型 → 控件」的映射。
> 迁移细节与取舍见 [docs/ADR-10-迁移至mygo.md](docs/ADR-10-迁移至mygo.md)。

## 特性

- **托盘面板**：贴通知区图标弹出，点图标 / 点面板外部 / `Escape` 关闭；不占任务栏、
  不进 Alt-Tab。
- **离线日历**：lunar-go 农历、节气、干支；holiday-cn 法定节假日与调休补班。
- **待办**：勾选完成、回车新增、删除；到点弹系统通知（JSON 文件持久化）。
- **天气**：Open-Meteo 免 key，填和风 key 可切换；断网时降级为缓存或占位。
- **主题**：浅色 / 深色 / 跟随系统，JSON 主题可自定义调色板与圆角。
- **单一二进制**：`CGO_ENABLED=0`，纯 Go 依赖，免安装。

## 构建

需要 Go 1.27.3+（`go.mod` 指定；`GOTOOLCHAIN=auto` 会自动拉取工具链）。

```sh
# 本机运行
go run ./cmd/deskcalendar

# 交叉编译双架构（零 CGO）
make build            # → dist/deskcalendar-{amd64,arm64}.exe
make package          # → 便携版 zip + NSIS 安装器（无 makensis 时跳过）
```

## 目录

```
cmd/deskcalendar/   入口：装配配置、领域服务，交给 app.Run
cmd/packager/       发布期打包（便携版 / NSIS）
internal/app/       托盘 + flyout 面板装配、菜单、动作编排、模型重建
internal/ui/        展示模型 Model + mygo 控件树（Render）
internal/calendar/  农历、节气、节假日、月/周网格
internal/theme/     JSON 主题、浅深色、图标资源
internal/todo/      待办模型、JSON 仓储、提醒调度
internal/weather/   Open-Meteo / 和风 provider + 缓存
internal/state/     领域事件总线（+ Signal 原语）
internal/plugin/    插件宿主（只订阅、不能 emit）
internal/infra/     配置持久化、日志
build/              版本注入、NSIS 脚本、打包实现、构建期资源
docs/               设计文档（ADR + 分模块）
```

## 文档

| 文档 | 内容 |
|------|------|
| [00-项目介绍](docs/00-项目介绍.md) | 产品定位、目标、路线图 |
| [01-总体架构](docs/01-总体架构.md) | 分层、线程模型、模块边界 |
| [02-开发规范](docs/02-开发规范.md) | 语言与工具链、并发、测试、提交 |
| [03-项目目录规范](docs/03-项目目录规范.md) | 文档与代码目录约定 |
| [ADR-10 迁移至 mygo](docs/ADR-10-迁移至mygo.md) | 当前架构决策与迁移映射表 |
| [90-UI/PanelView](docs/90-UI/PanelView.md) | 面板视图契约（Model/Actions/Render） |
| [50-Calendar](docs/50-Calendar/Calendar.md) | 日历聚合根 |
| [60-Todo](docs/60-Todo/Model.md) | 待办领域模型 |
| [70-Weather](docs/70-Weather/Provider.md) | 天气 provider |

历史方案（ADR-03 / ADR-08 / ADR-09 与 `10-Shell` / `20-Platform` 等文档）保留作
决策记录，文首均标注已被 ADR-10 取代。

## 测试

```sh
CGO_ENABLED=0 go test ./...          # 全部单测
go test ./internal/ui -run Golden -v # 离屏渲染视觉基线（testdata/*.png）
go test ./internal/ui -update        # 有意改版后重写基线
```

视图交互测试不需要窗口：`mygo/ui.Tester` 可以点击日历格子、在输入框回车新增待办、
点勾选框切换完成态，并断言最终模型状态。

## 许可

MIT。
