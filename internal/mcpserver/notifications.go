package mcpserver

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

type eventReferences struct {
	TodoID          string   `json:"todo_id"`
	AffectedTodoIDs []string `json:"affected_todo_ids"`
}

// Run polls committed outbox events and fans resource update notifications to subscribed sessions.
func (s *Server) Run(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C:
		}
		drained, err := s.pollOnce(ctx)
		if err != nil && ctx.Err() == nil && s.logger != nil {
			s.logger.Error("MCP resource notification poll failed", "error", err)
		}
		wait := s.pollInterval
		if drained {
			wait = time.Millisecond
		}
		timer.Reset(wait)
	}
}

func (s *Server) pollOnce(ctx context.Context) (bool, error) {
	servers := s.serversSnapshot()
	if len(servers) == 0 {
		return false, nil
	}
	cursor, initialized := s.eventCursor()
	if !initialized {
		latest, err := s.events.LatestSequence(ctx)
		if err != nil {
			return false, err
		}
		s.setEventCursor(latest)
		return false, nil
	}
	events, err := s.events.ListEventsAfter(ctx, cursor, defaultNotifyBatch)
	if err != nil {
		return false, err
	}
	if len(events) == 0 {
		return false, nil
	}
	for _, event := range events {
		s.notifyEvent(ctx, servers, event)
		cursor = event.Sequence
	}
	s.setEventCursor(cursor)
	return len(events) == defaultNotifyBatch, nil
}

func (s *Server) serversSnapshot() []*mcp.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]*mcp.Server, 0, len(s.servers))
	for _, server := range s.servers {
		result = append(result, server)
	}
	return result
}

func (s *Server) eventCursor() (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cursor, s.cursorSet
}

func (s *Server) setEventCursor(cursor int64) {
	s.mu.Lock()
	s.cursor = cursor
	s.cursorSet = true
	s.mu.Unlock()
}

func (s *Server) notifyEvent(ctx context.Context, servers []*mcp.Server, event outbox.Event) {
	var references eventReferences
	_ = json.Unmarshal(event.Payload, &references)
	uris := map[string]struct{}{}
	isTodoEvent := strings.HasPrefix(event.Topic, "todo.") || event.Topic == outbox.TopicReminderDue
	hasAffectedTodos := len(references.AffectedTodoIDs) > 0
	if isTodoEvent || hasAffectedTodos {
		uris[collectionURI()] = struct{}{}
	}
	if todoID, err := platform.ParseID(references.TodoID); err == nil {
		uris[todoURI(todoID)] = struct{}{}
	}
	for _, rawID := range references.AffectedTodoIDs {
		if todoID, err := platform.ParseID(rawID); err == nil {
			uris[todoURI(todoID)] = struct{}{}
		}
	}
	if len(uris) == 0 {
		return
	}
	ordered := make([]string, 0, len(uris))
	for uri := range uris {
		ordered = append(ordered, uri)
	}
	sort.Strings(ordered)
	for _, uri := range ordered {
		for _, server := range servers {
			if err := server.ResourceUpdated(ctx, &mcp.ResourceUpdatedNotificationParams{URI: uri}); err != nil {
				if ctx.Err() == nil && s.logger != nil {
					s.logger.Error("MCP resource update notification failed", "uri", uri, "error", err)
				}
			}
		}
	}
}
