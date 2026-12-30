package httpapi

import (
	"net/http"

	"github.com/HouByte/flanker/internal/portal"
)

var (
	createPortalPublicationFields = fieldSet(
		"portal_name", "portal_desc", "slug", "prompt", "visibility",
		"model_binding_id", "reasoning_effort", "knowledge_dirs", "quick_links",
	)
	patchPortalPublicationFields = fieldSet(
		"portal_name", "portal_desc", "slug", "prompt", "visibility",
		"model_binding_id", "reasoning_effort", "knowledge_dirs", "quick_links",
	)
	listPortalPublicationQueryRules = map[string]queryRule{
		"limit":  {kind: queryInteger, bounded: true, min: 1, max: portal.MaxListLimit},
		"cursor": {kind: queryString},
	}
	listPortalQuestionQueryRules = map[string]queryRule{
		"publication_id": {kind: queryString},
		"limit":          {kind: queryInteger, bounded: true, min: 1, max: portal.MaxListLimit},
		"cursor":         {kind: queryString},
	}
	patchPortalSettingsFields = fieldSet("portal_name")
)

func (s *Server) handleListPortalPublications(route routeContext) {
	query, err := parseQuery(route.req, listPortalPublicationQueryRules)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, query)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, portal.CapabilityPublicationList, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleCreatePortalPublication(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, createPortalPublicationFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, nil)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, portal.CapabilityPublicationCreate, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	id, ok := responseID(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("Location", apiPrefix+"/portal-publications/"+id)
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusCreated, route.requestID, response.Data)
}

func (s *Server) handleGetPortalPublication(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"publication_id": route.portalPublicationID.String(),
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, portal.CapabilityPublicationGet, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handlePatchPortalPublication(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, patchPortalPublicationFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"publication_id":    route.portalPublicationID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, portal.CapabilityPublicationPatch, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleDeletePortalPublication(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"publication_id":    route.portalPublicationID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, portal.CapabilityPublicationDelete, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	route.resp.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListPortalQuestions(route routeContext) {
	query, err := parseQuery(route.req, listPortalQuestionQueryRules)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, query)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, portal.CapabilityQuestionList, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleGetPortalQuestion(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"question_id": route.portalQuestionID.String(),
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, portal.CapabilityQuestionGet, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleGetPortalSettings(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, nil)
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, portal.CapabilitySettingsGet, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handlePatchPortalSettings(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, patchPortalSettingsFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, portal.CapabilitySettingsPatch, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}
