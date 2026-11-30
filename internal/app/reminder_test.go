package app

import (
	"context"
	"testing"
	"time"

	"github.com/shaolei/DeskCalendar/internal/todo"
)

// recordingNotifier 记录 Notify 调用（替代真实系统通知）。
type recordingNotifier struct {
	title string
	body  string
	calls int
}

func (n *recordingNotifier) Notify(_ context.Context, title, body string) error {
	n.calls++
	n.title, n.body = title, body
	return nil
}

// TestReminderService_FiresDueTodo 验证到期待办触发一次通知（进程内去重）。
func TestReminderService_FiresDueTodo(t *testing.T) {
	repo, err := todo.NewJSONFileRepository(t.TempDir() + "/t.json")
	if err != nil {
		t.Fatalf("repo: %v", err)
	}
	svc := todo.NewService(repo)
	past := time.Now().Add(-time.Minute)
	td, err := svc.Add(context.Background(), "团队周会", todo.AddOpts{
		Due:        &past,
		ReminderAt: &past,
	})
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	// 未到提醒时间的待办不应触发。
	if _, err := svc.Add(context.Background(), "明天的事", todo.AddOpts{}); err != nil {
		t.Fatalf("add: %v", err)
	}

	n := &recordingNotifier{}
	r := todo.NewReminderService(svc, n, nil, todo.SchedulerConfig{
		Interval:     time.Hour,
		ImmediateRun: true,
	})
	ctx := context.Background()
	if err := r.Start(ctx); err != nil {
		t.Fatalf("start: %v", err)
	}
	defer func() { _ = r.Stop() }()

	if n.calls != 1 {
		t.Fatalf("notifications = %d, want 1 (only the due todo)", n.calls)
	}
	if n.title != "待办提醒" {
		t.Errorf("title = %q, want 待办提醒", n.title)
	}
	if n.body == "" || n.body[:len("团队周会")] != "团队周会" {
		t.Errorf("body = %q, want it to start with 团队周会", n.body)
	}
	_ = td
}

// TestNotifier_NoOpWhenAppNotReady 验证应用未就绪时通知降级为无操作（不 panic）。
func TestNotifier_NoOpWhenAppNotReady(t *testing.T) {
	if err := (notifier{}).Notify(context.Background(), "待办提醒", "x"); err != nil {
		t.Errorf("Notify before app ready = %v, want nil (degrade silently)", err)
	}
	if err := (notifier{}).Notify(context.Background(), "", "x"); err != nil {
		t.Errorf("Notify with empty title = %v, want nil", err)
	}
}

// TestStartReminders_WithoutTodoIsNoOp 验证未注入待办服务时不启动调度器。
func TestStartReminders_WithoutTodoIsNoOp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &app{ctx: ctx}
	a.startReminders()
	if a.reminder != nil {
		t.Error("reminder scheduler started without a todo service")
	}
}
