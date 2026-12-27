package httpapi

import (
	"encoding/json"
	"net/http"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/translation"
)

var translationFields = fieldSet(
	"segments", "source_lang", "target_lang", "domain", "glossary", "phonetic", "preserve",
)

func (s *Server) handleCreateTranslation(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, translationFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, nil)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, translation.CapabilityTranslate, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	runID, ok := responseID(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("Location", apiPrefix+"/agent-runs/"+runID)
	writeJSON(route.resp, http.StatusAccepted, route.requestID, response.Data)
}

func (s *Server) handleGetAgentRun(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{"run_id": route.agentRunID.String()})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, agent.CapabilityRunGet, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	var run agent.RunDTO
	if err := json.Unmarshal(response.Data, &run); err != nil {
		s.writeInternal(route)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}
