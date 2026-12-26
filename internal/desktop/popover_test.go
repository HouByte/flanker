package desktop

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
)

func TestBuildPopoverSnapshotOrdersCurrentWorkAndCountsDueState(t *testing.T) {
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatalf("load location: %v", err)
	}
	now := time.Date(2026, time.January, 15, 12, 0, 0, 0, time.UTC)
	today := epochDayForTime(now.In(location))
	priorityP0 := "P0"
	priorityP1 := "P1"
	priorityP2 := "P2"
	todayAt := time.Date(2026, time.January, 15, 18, 0, 0, 0, location).UnixMilli()
	yesterday := today - 1
	tomorrow := today + 1
	older := today - 2

	records := []popoverTodoRecord{
		{ID: "unscheduled", Title: "整理资料", Status: "open", StatusLabel: "未开始", DueKind: "none", UpdatedAtMs: 600},
		{ID: "waiting", Title: "等待回复", Status: "waiting", StatusLabel: "等待", Priority: &priorityP1, DueKind: "date", DueDay: &older, UpdatedAtMs: 300},
		{ID: "upcoming", Title: "准备发布", Status: "open", StatusLabel: "未开始", Priority: &priorityP2, DueKind: "date", DueDay: &tomorrow, UpdatedAtMs: 500},
		{ID: "today", Title: "完成说明", Status: "doing", StatusLabel: "进行中", Priority: &priorityP0, DueKind: "datetime", DueAtMs: &todayAt, UpdatedAtMs: 400},
		{ID: "overdue", Title: "修复问题", Status: "open", StatusLabel: "未开始", DueKind: "date", DueDay: &yesterday, UpdatedAtMs: 200},
		{ID: "done", Title: "已完成", Status: "done", StatusLabel: "已完成", DueKind: "none", UpdatedAtMs: 100},
	}

	snapshot := buildPopoverSnapshot(records, now, location)
	if !snapshot.Connected {
		t.Fatal("snapshot is not connected")
	}
	if snapshot.IncompleteCount != 5 || snapshot.TodayCount != 1 || snapshot.OverdueCount != 1 {
		t.Fatalf("counts = incomplete:%d today:%d overdue:%d, want 5/1/1", snapshot.IncompleteCount, snapshot.TodayCount, snapshot.OverdueCount)
	}
	wantOrder := []string{"overdue", "today", "upcoming", "waiting", "unscheduled"}
	if len(snapshot.Items) != len(wantOrder) {
		t.Fatalf("items = %d, want %d", len(snapshot.Items), len(wantOrder))
	}
	for index, want := range wantOrder {
		if snapshot.Items[index].ID != want {
			t.Fatalf("item[%d].ID = %q, want %q", index, snapshot.Items[index].ID, want)
		}
	}
	if snapshot.Items[0].DueText != "昨天" || !snapshot.Items[0].Overdue {
		t.Fatalf("overdue item = %+v", snapshot.Items[0])
	}
	if snapshot.Items[1].DueText != "今天 18:00" || snapshot.Items[1].Priority != "P0" {
		t.Fatalf("today item = %+v", snapshot.Items[1])
	}
	if snapshot.Items[2].DueText != "明天" {
		t.Fatalf("upcoming item = %+v", snapshot.Items[2])
	}
	if snapshot.Items[3].DueText != "1月13日" || !snapshot.Items[3].Overdue {
		t.Fatalf("waiting item = %+v", snapshot.Items[3])
	}
}

func TestResolvePopoverLocationPrefersUserTimezone(t *testing.T) {
	userTimezone := "Asia/Tokyo"
	session := &popoverSession{}
	session.User.Timezone = &userTimezone
	session.Workspace.DefaultTimezone = "Asia/Shanghai"
	location := resolvePopoverLocation(session)
	if location == nil || location.String() != "Asia/Tokyo" {
		t.Fatalf("location = %v, want Asia/Tokyo", location)
	}
}

func TestPopoverLoadsSnapshotAndCreatesTodoThroughCapabilities(t *testing.T) {
	cfg := config.Config{DataDir: filepath.Join(t.TempDir(), "flanker-data")}
	localCore, err := openDesktopCore(cfg, nil)
	if err != nil {
		t.Fatalf("openDesktopCore() error = %v", err)
	}
	defer func() {
		_ = localCore.Shutdown(context.Background())
	}()
	app := newApp(localCore, nil)

	initial := app.loadPopoverSnapshot()
	if !initial.Connected || initial.Error != "" || initial.IncompleteCount != 0 {
		t.Fatalf("initial snapshot = %+v", initial)
	}
	if err := app.quickAddPopoverTodo("从菜单栏记录"); err != nil {
		t.Fatalf("quickAddPopoverTodo() error = %v", err)
	}
	updated := app.loadPopoverSnapshot()
	if !updated.Connected || updated.IncompleteCount != 1 || len(updated.Items) != 1 {
		t.Fatalf("updated snapshot = %+v", updated)
	}
	if updated.Items[0].Title != "从菜单栏记录" || updated.Items[0].StatusLabel != "未开始" {
		t.Fatalf("created item = %+v", updated.Items[0])
	}
}
