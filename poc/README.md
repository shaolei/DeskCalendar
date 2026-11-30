# poc/ — 历史技术验证（不参与构建）

本目录是一次性技术验证（spike）的归档，**不参与主模块构建，也不在 CI 中编译**。
每个子目录有独立的 `go.mod`，其中部分仍 `replace` 指向本机 `D:\workspace\github\*`
的克隆副本——在主模块迁移到 mygo 后这些路径已不再需要，仅作历史记录保留。

| 目录 | 验证内容 | 结论 |
|------|----------|------|
| `layered-window/` | 零补丁、零 CGO 的 `WS_EX_LAYERED` + `UpdateLayeredWindow` 分层窗口 | ADR-08 路径 D 的依据；已被 ADR-10（mygo Flyout）取代 |
| `transparent-window/` | 每像素 alpha + 圆角 + 自绘阴影 | 同上 |
| `systray-spike/` | `gogpu/systray` 与主 goroutine / 窗口线程的双消息循环模型 | 曾被 ADR-02 采用；已被 mygo 托盘取代 |
| `screenshot/` | 全屏 BitBlt 截图（沙箱内替代 PowerShell Add-Type） | **仍在用**：真机验收截图（`go run .` 输出 `shot.png`） |

当前架构见 [`docs/ADR-10-迁移至mygo.md`](../docs/ADR-10-迁移至mygo.md)。

## 真机验收截图

`screenshot/` 与主模块无依赖关系，可独立运行：

```sh
cd poc/screenshot && go run .
# 产出 shot.png（1920x1080 全屏）
```
