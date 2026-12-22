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
	serversByWorkspace := s.serversByWorkspace()
	if len(serversByWorkspace) == 0 {
		return false, nil
	}
	workspaces := make([]platform.ID, 0, len(serversByWorkspace))
	for workspaceID := range serversByWorkspace {
		workspaces = append(workspaces, workspaceID)
	}
	sort.Slice(workspaces, func(i, j int) bool { return workspaces[i] < workspaces[j] })

	drained := false
	for _, workspaceID := range workspaces {
		cursor, initialized := s.workspaceCursor(workspaceID)
		if !initialized {
			latest, err := s.events.LatestSequence(ctx, workspaceID)
			if err != nil {
				return drained, err
			}
			s.setWorkspaceCursor(workspaceID, latest)
			continue
		}
		events, err := s.events.ListEventsAfter(ctx, workspaceID, cursor, defaultNotifyBatch)
		if err != nil {
			return drained, err
		}
		if len(events) == 0 {
			continue
		}
		drained = drained || len(events) == defaultNotifyBatch
		for _, event := range events {
			s.notifyEvent(ctx, workspaceID, serversByWorkspace[workspaceID], event)
			cursor = event.Sequence
		}
		s.setWorkspaceCursor(workspaceID, cursor)
	}
	return drained, nil
}

func (s *Server) serversByWorkspace() map[platform.ID][]*mcp.Server {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make(map[platform.ID][]*mcp.Server)
	for _, bound := range s.servers {
		result[bound.workspaceID] = append(result[bound.workspaceID], bound.server)
	}
	return result
}

func (s *Server) workspaceCursor(workspaceID platform.ID) (int64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cursor, ok := s.cursors[workspaceID]
	return cursor, ok
}

func (s *Server) setWorkspaceCursor(workspaceID platform.ID, cursor int64) {
	s.mu.Lock()
	s.cursors[workspaceID] = cursor
	s.mu.Unlock()
}

func (s *Server) notifyEvent(ctx context.Context, workspaceID platform.ID, servers []*mcp.Server, event outbox.Event) {
	var references eventReferences
	_ = json.Unmarshal(event.Payload, &references)
	uris := map[string]struct{}{}
	isTodoEvent := strings.HasPrefix(event.Topic, "todo.") || event.Topic == outbox.TopicReminderDue
	hasAffectedTodos := len(references.AffectedTodoIDs) > 0
	if isTodoEvent || hasAffectedTodos {
		uris[collectionURI(workspaceID)] = struct{}{}
	}
	if todoID, err := platform.ParseID(references.TodoID); err == nil {
		uris[todoURI(workspaceID, todoID)] = struct{}{}
	}
	for _, rawID := range references.AffectedTodoIDs {
		if todoID, err := platform.ParseID(rawID); err == nil {
			uris[todoURI(workspaceID, todoID)] = struct{}{}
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
					s.logger.Error("MCP resource update notification failed", "workspace_id", workspaceID.String(), "uri", uri, "error", err)
				}
			}
		}
	}
}
