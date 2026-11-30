package app

import (
	"context"
	"time"

	"github.com/egoist/mygo"
	"github.com/shaolei/DeskCalendar/internal/todo"
)

// notifier 把 mygo 的桌面通知适配为 todo.Notifier（接口隔离：todo 包不依赖 UI 框架）。
type notifier struct{}

// Notify 发送一条系统通知。标题为空或应用未就绪时降级为无操作，
// 绝不阻塞提醒调度（调度器每 30s 扫描一次）。
func (notifier) Notify(_ context.Context, title, body string) error {
	if title == "" || !mygo.App.IsReady() {
		return nil
	}
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:    "deskcalendar-todo-" + title,
		Title: title,
		Body:  body,
	})
	return n.Show()
}

// startReminders 启动待办提醒调度（注入待办服务时）。到期的待办弹系统通知。
// ctx 取消（应用退出）即停止扫描。
func (a *app) startReminders() {
	if a.todo == nil {
		return
	}
	reminder := todo.NewReminderService(a.todo, notifier{}, nil, todo.SchedulerConfig{
		Interval:     30 * time.Second,
		ImmediateRun: true,
	})
	if err := reminder.Start(a.ctx); err != nil {
		logf("DeskCalendar: reminder scheduler unavailable: %v", err)
		return
	}
	a.reminder = reminder
}
