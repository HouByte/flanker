package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

type sseEvent struct {
	ID            string          `json:"id"`
	WorkspaceID   string          `json:"workspace_id"`
	Sequence      int64           `json:"sequence"`
	Topic         string          `json:"topic"`
	AggregateType string          `json:"aggregate_type"`
	AggregateID   string          `json:"aggregate_id"`
	Payload       json.RawMessage `json:"payload"`
	OccurredAtMs  int64           `json:"occurred_at_ms"`
}

func (s *Server) handleEvents(route routeContext, workspaceID platform.ID) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	if !acceptsEventStream(route.req) {
		writeProblem(route.resp, route.req, route.requestID, problemSpec{
			status: http.StatusNotAcceptable, code: "not_acceptable",
			title: "Not acceptable", detail: "Accept must allow text/event-stream",
		})
		return
	}
	flusher, ok := route.resp.(http.Flusher)
	if !ok {
		s.writeInternal(route)
		return
	}

	lastEventValues := route.req.Header.Values("Last-Event-ID")
	var cursor int64
	switch len(lastEventValues) {
	case 0:
		latest, err := s.events.LatestSequence(route.req.Context(), workspaceID)
		if err != nil {
			s.logSSEError(route, "load latest event sequence", err)
			s.writeInternal(route)
			return
		}
		cursor = latest
	case 1:
		raw := strings.TrimSpace(lastEventValues[0])
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			writeEventCursorProblem(route)
			return
		}
		exists, err := s.events.SequenceExists(route.req.Context(), workspaceID, parsed)
		if err != nil {
			s.logSSEError(route, "verify last event ID", err)
			s.writeInternal(route)
			return
		}
		if !exists {
			writeEventCursorProblem(route)
			return
		}
		cursor = parsed
	default:
		writeEventCursorProblem(route)
		return
	}

	route.resp.Header().Set("Content-Type", "text/event-stream")
	route.resp.Header().Set("Cache-Control", "no-cache, no-transform")
	route.resp.Header().Set("X-Accel-Buffering", "no")
	route.resp.Header().Set("X-Content-Type-Options", "nosniff")
	route.resp.WriteHeader(http.StatusOK)
	if _, err := route.resp.Write([]byte(": connected\n\n")); err != nil {
		return
	}
	flusher.Flush()

	ctx := route.req.Context()
	pollTimer := time.NewTimer(s.ssePoll)
	defer pollTimer.Stop()
	keepAliveTimer := time.NewTimer(s.sseKeepAlive)
	defer keepAliveTimer.Stop()

	for {
		events, err := s.events.ListEventsAfter(ctx, workspaceID, cursor, defaultSSEBatchSize)
		if err != nil {
			s.logSSEError(route, "read outbox events", err)
			return
		}
		if len(events) > 0 {
			for _, event := range events {
				if err := writeSSEEvent(route.resp, event); err != nil {
					return
				}
				cursor = event.Sequence
			}
			flusher.Flush()
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-pollTimer.C:
			pollTimer.Reset(s.ssePoll)
		case <-keepAliveTimer.C:
			if _, err := route.resp.Write([]byte(": keepalive\n\n")); err != nil {
				return
			}
			flusher.Flush()
			keepAliveTimer.Reset(s.sseKeepAlive)
		}
	}
}

func writeSSEEvent(w http.ResponseWriter, event outbox.Event) error {
	payload := sseEvent{
		ID: event.ID.String(), Sequence: event.Sequence, Topic: event.Topic,
		AggregateType: event.AggregateType, AggregateID: event.AggregateID,
		Payload:      append(json.RawMessage(nil), event.Payload...),
		OccurredAtMs: platform.UnixMillis(event.OccurredAt),
	}
	if event.WorkspaceID != nil {
		payload.WorkspaceID = event.WorkspaceID.String()
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var buffer bytes.Buffer
	buffer.WriteString("id: ")
	buffer.WriteString(strconv.FormatInt(event.Sequence, 10))
	buffer.WriteString("\nevent: ")
	buffer.WriteString(eventName(event.Topic))
	buffer.WriteString("\ndata: ")
	buffer.Write(encoded)
	buffer.WriteString("\n\n")
	_, err = w.Write(buffer.Bytes())
	return err
}

func eventName(topic string) string {
	if topic == "" || strings.ContainsAny(topic, "\r\n") {
		return "flanker.event"
	}
	return topic
}

func acceptsEventStream(r *http.Request) bool {
	values := r.Header.Values("Accept")
	if len(values) == 0 {
		return true
	}
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			mediaType := strings.TrimSpace(strings.SplitN(part, ";", 2)[0])
			if strings.EqualFold(mediaType, "text/event-stream") || mediaType == "*/*" {
				return true
			}
		}
	}
	return false
}

func writeEventCursorProblem(route routeContext) {
	writeProblem(route.resp, route.req, route.requestID, problemSpec{
		status: http.StatusBadRequest, code: gateway.CodeInvalidCursor,
		title: "Invalid event cursor", detail: "Last-Event-ID must identify a committed event in this workspace",
		field: "Last-Event-ID", fieldCode: "invalid_cursor",
	})
}

func (s *Server) logSSEError(route routeContext, message string, err error) {
	if s.logger == nil {
		return
	}
	s.logger.Error(message, "request_id", route.requestID, "workspace_id", route.workspace.String(), "error", err)
}
