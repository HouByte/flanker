package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/gateway"
)

const (
	popoverTodoLimit   = 200
	popoverMaxPages    = 200
	popoverVisibleRows = 5
)

type popoverSnapshot struct {
	Connected       bool          `json:"connected"`
	IncompleteCount int           `json:"incomplete_count"`
	TodayCount      int           `json:"today_count"`
	OverdueCount    int           `json:"overdue_count"`
	Items           []popoverTodo `json:"items"`
	Error           string        `json:"error,omitempty"`
}

type popoverTodo struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	StatusLabel string `json:"status_label"`
	DueText     string `json:"due_text"`
	Priority    string `json:"priority"`
	Overdue     bool   `json:"overdue"`
}

type popoverSession struct {
	Workspace struct {
		ID              string `json:"id"`
		Name            string `json:"name"`
		DefaultTimezone string `json:"default_timezone"`
	} `json:"workspace"`
	User struct {
		Timezone *string `json:"timezone"`
	} `json:"user"`
}

type popoverTodoRecord struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Status      string  `json:"status"`
	StatusLabel string  `json:"status_label"`
	Priority    *string `json:"priority"`
	DueKind     string  `json:"due_kind"`
	DueDay      *int64  `json:"due_day"`
	DueAtMs     *int64  `json:"due_at_ms"`
	UpdatedAtMs int64   `json:"updated_at_ms"`
}

type popoverTodoPage struct {
	Items      []popoverTodoRecord `json:"items"`
	NextCursor *string             `json:"next_cursor"`
	HasMore    bool                `json:"has_more"`
}

type popoverCandidate struct {
	popoverTodo
	rank         int
	dueSort      int64
	priorityRank int
	updatedAtMs  int64
}

var popoverBucketRanks = map[string]int{
	"overdue":     0,
	"today":       1,
	"upcoming":    2,
	"waiting":     3,
	"unscheduled": 4,
}

var popoverPriorityRanks = map[string]int{
	"P0": 0,
	"P1": 1,
	"P2": 2,
	"P3": 3,
}

func (a *App) loadPopoverSnapshot() popoverSnapshot {
	if a == nil || a.core == nil {
		return popoverSnapshot{Error: "本地核心不可用"}
	}

	sessionData, err := a.invokeDesktopCapability("session.get", map[string]any{}, "", "", false)
	if err != nil {
		return popoverSnapshot{Error: "无法连接本地核心"}
	}
	var session popoverSession
	if err := json.Unmarshal(sessionData, &session); err != nil || session.Workspace.ID == "" {
		return popoverSnapshot{Error: "无法读取本地会话"}
	}

	location := resolvePopoverLocation(&session)
	records := make([]popoverTodoRecord, 0)
	seen := make(map[string]struct{})
	var cursor string
	for pageIndex := 0; pageIndex < popoverMaxPages; pageIndex++ {
		input := map[string]any{
			"statuses": []string{"open", "doing", "waiting", "blocked"},
			"limit":    popoverTodoLimit,
		}
		if cursor != "" {
			input["cursor"] = cursor
		}
		pageData, err := a.invokeDesktopCapability("todo.list", input, session.Workspace.ID, "", true)
		if err != nil {
			return popoverSnapshot{Connected: true, Items: []popoverTodo{}, Error: "读取待办失败，请稍后重试"}
		}
		var page popoverTodoPage
		if err := json.Unmarshal(pageData, &page); err != nil {
			return popoverSnapshot{Connected: true, Items: []popoverTodo{}, Error: "读取待办失败，请稍后重试"}
		}
		for _, item := range page.Items {
			if item.ID == "" || item.Status == "done" || item.Status == "canceled" {
				continue
			}
			if _, exists := seen[item.ID]; exists {
				continue
			}
			seen[item.ID] = struct{}{}
			records = append(records, item)
		}
		if !page.HasMore || page.NextCursor == nil || *page.NextCursor == "" || *page.NextCursor == cursor {
			break
		}
		cursor = *page.NextCursor
	}

	return buildPopoverSnapshot(records, time.Now().UTC(), location)
}

func resolvePopoverLocation(session *popoverSession) *time.Location {
	if session != nil {
		candidates := make([]string, 0, 2)
		if session.User.Timezone != nil {
			candidates = append(candidates, *session.User.Timezone)
		}
		candidates = append(candidates, session.Workspace.DefaultTimezone)
		for _, name := range candidates {
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			if location, err := time.LoadLocation(name); err == nil {
				return location
			}
		}
	}
	return time.Local
}

func buildPopoverSnapshot(records []popoverTodoRecord, now time.Time, location *time.Location) popoverSnapshot {
	if location == nil {
		location = time.Local
	}
	localNow := now.In(location)
	todayDay := epochDayForTime(localNow)
	candidates := make([]popoverCandidate, 0, len(records))
	for _, record := range records {
		if record.ID == "" || record.Status == "done" || record.Status == "canceled" {
			continue
		}
		bucket, dueText, dueSort, dueDay, hasDue := classifyPopoverTodo(record, todayDay, localNow, location)
		priority := ""
		if record.Priority != nil {
			priority = strings.TrimSpace(*record.Priority)
		}
		candidates = append(candidates, popoverCandidate{
			popoverTodo: popoverTodo{
				ID:          record.ID,
				Title:       strings.TrimSpace(record.Title),
				StatusLabel: strings.TrimSpace(record.StatusLabel),
				DueText:     dueText,
				Priority:    priority,
				Overdue:     hasDue && dueDay < todayDay,
			},
			rank:         popoverBucketRanks[bucket],
			dueSort:      dueSort,
			priorityRank: popoverPriorityRank(priority),
			updatedAtMs:  record.UpdatedAtMs,
		})
	}

	snapshot := popoverSnapshot{
		Connected:       true,
		IncompleteCount: len(candidates),
		Items:           make([]popoverTodo, 0, min(popoverVisibleRows, len(candidates))),
	}
	for _, candidate := range candidates {
		if candidate.rank == popoverBucketRanks["today"] {
			snapshot.TodayCount++
		}
		if candidate.rank == popoverBucketRanks["overdue"] {
			snapshot.OverdueCount++
		}
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		if left.rank != right.rank {
			return left.rank < right.rank
		}
		if left.dueSort != right.dueSort {
			return left.dueSort < right.dueSort
		}
		if left.priorityRank != right.priorityRank {
			return left.priorityRank < right.priorityRank
		}
		return left.updatedAtMs > right.updatedAtMs
	})
	for index := 0; index < len(candidates) && index < popoverVisibleRows; index++ {
		snapshot.Items = append(snapshot.Items, candidates[index].popoverTodo)
	}
	return snapshot
}

func classifyPopoverTodo(record popoverTodoRecord, todayDay int64, localNow time.Time, location *time.Location) (string, string, int64, int64, bool) {
	if record.Status == "waiting" || record.Status == "blocked" {
		dueText, dueSort, dueDay, hasDue := popoverDueLabel(record, todayDay, localNow, location)
		return "waiting", dueText, dueSort, dueDay, hasDue
	}
	dueText, dueSort, dueDay, hasDue := popoverDueLabel(record, todayDay, localNow, location)
	if !hasDue {
		return "unscheduled", "", 0, 0, false
	}
	if dueDay < todayDay {
		return "overdue", dueText, dueSort, dueDay, true
	}
	if dueDay == todayDay {
		return "today", dueText, dueSort, dueDay, true
	}
	return "upcoming", dueText, dueSort, dueDay, true
}

func popoverDueLabel(record popoverTodoRecord, todayDay int64, localNow time.Time, location *time.Location) (string, int64, int64, bool) {
	switch record.DueKind {
	case "date":
		if record.DueDay == nil {
			return "", 0, 0, false
		}
		day := *record.DueDay
		date := time.Unix(day*86_400, 0).UTC()
		return popoverDayLabel(date, day, todayDay, localNow), day * 1_440, day, true
	case "datetime":
		if record.DueAtMs == nil {
			return "", 0, 0, false
		}
		due := time.UnixMilli(*record.DueAtMs).In(location)
		day := epochDayForTime(due)
		dayLabel := popoverDayLabel(due, day, todayDay, localNow)
		text := fmt.Sprintf("%s %02d:%02d", dayLabel, due.Hour(), due.Minute())
		return text, day*1_440 + int64(due.Hour()*60+due.Minute()), day, true
	default:
		return "", 0, 0, false
	}
}

func popoverDayLabel(date time.Time, day, todayDay int64, localNow time.Time) string {
	switch day - todayDay {
	case -1:
		return "昨天"
	case 0:
		return "今天"
	case 1:
		return "明天"
	}
	if date.Year() == localNow.Year() {
		return fmt.Sprintf("%d月%d日", int(date.Month()), date.Day())
	}
	return fmt.Sprintf("%d年%d月%d日", date.Year(), int(date.Month()), date.Day())
}

func epochDayForTime(value time.Time) int64 {
	midnight := time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
	return midnight.Unix() / 86_400
}

func popoverPriorityRank(priority string) int {
	if rank, ok := popoverPriorityRanks[priority]; ok {
		return rank
	}
	return len(popoverPriorityRanks)
}

func (a *App) quickAddPopoverTodo(title string) error {
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("请输入待办标题")
	}
	if a == nil || a.core == nil {
		return errors.New("本地核心不可用")
	}
	workspaceID := a.core.Principal().WorkspaceID().String()
	if workspaceID == "" {
		return errors.New("无法读取当前工作空间")
	}
	_, err := a.invokeDesktopCapability(
		"todo.create",
		map[string]any{"title": title},
		workspaceID,
		a.nextRequestID(),
		true,
	)
	if err != nil {
		return errors.New("创建待办失败，请稍后重试")
	}
	return nil
}

func (a *App) invokeDesktopCapability(capabilityName string, input any, workspaceID, idempotencyKey string, workspaceScoped bool) (json.RawMessage, error) {
	if a == nil || a.core == nil {
		return nil, errors.New("local core is unavailable")
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	request := gateway.Request{
		RequestID:      a.nextRequestID(),
		Capability:     capabilityName,
		Input:          inputJSON,
		IdempotencyKey: idempotencyKey,
	}
	if workspaceScoped {
		request.WorkspaceID = workspaceID
	}
	requestJSON, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	raw := a.Invoke(string(requestJSON))
	var envelope gateway.Envelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		return nil, err
	}
	if envelope.Error != nil {
		return nil, errors.New(envelope.Error.Message)
	}
	if len(envelope.Data) == 0 {
		return nil, errors.New("empty capability response")
	}
	return envelope.Data, nil
}
