package httpapi

import (
	_ "embed"
	"net/http"
	"strings"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/portal"
)

//go:embed portal_assets/index.html
var portalIndexHTML []byte

//go:embed portal_assets/portal.css
var portalCSS []byte

//go:embed portal_assets/portal.js
var portalJS []byte

func (s *Server) servePortalStatic(w http.ResponseWriter, r *http.Request, requestID string) bool {
	path := r.URL.Path
	if path == "/portal" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, r, requestID, "GET, HEAD")
			return true
		}
		http.Redirect(w, r, "/portal/", http.StatusPermanentRedirect)
		return true
	}
	if path == "/portal/" {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, r, requestID, "GET, HEAD")
			return true
		}
		writePortalAsset(w, r, "text/html; charset=utf-8", portalIndexHTML)
		return true
	}
	switch path {
	case "/portal/assets/portal.css":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, r, requestID, "GET, HEAD")
			return true
		}
		writePortalAsset(w, r, "text/css; charset=utf-8", portalCSS)
		return true
	case "/portal/assets/portal.js":
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			methodNotAllowed(w, r, requestID, "GET, HEAD")
			return true
		}
		writePortalAsset(w, r, "text/javascript; charset=utf-8", portalJS)
		return true
	}
	if !strings.HasPrefix(path, "/portal/") {
		return false
	}

	rest := strings.TrimPrefix(path, "/portal/")
	if rest == "" || strings.Contains(rest, "/") && !strings.HasSuffix(rest, "/") {
		writePortalNotFound(w, r, requestID, "页面不存在")
		return true
	}
	single := strings.TrimSuffix(rest, "/")
	if single == "" || strings.Contains(single, "/") {
		writePortalNotFound(w, r, requestID, "页面不存在")
		return true
	}
	if !strings.HasSuffix(path, "/") {
		if portal.ValidateSlug(single) != nil {
			writePortalNotFound(w, r, requestID, "页面不存在")
			return true
		}
		http.Redirect(w, r, path+"/", http.StatusPermanentRedirect)
		return true
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		methodNotAllowed(w, r, requestID, "GET, HEAD")
		return true
	}
	if portal.ValidateSlug(single) != nil {
		writePortalNotFound(w, r, requestID, "页面不存在")
		return true
	}
	response := s.invokePortal(r.Context(), requestID, capability.ScopePortalRead, portal.CapabilityPublicationGet, mapInput(map[string]any{
		"slug":         single,
		"public_only":  true,
		"local_access": portal.IsLoopback(portal.ClientIP(r.RemoteAddr)),
	}), "")
	if response.Error != nil {
		if response.Error.Code == "not_found" {
			writePortalNotFound(w, r, requestID, "这个 Agent 不存在或已停止发布")
			return true
		}
		writeGatewayProblem(w, r, requestID, response.Error)
		return true
	}
	writePortalAsset(w, r, "text/html; charset=utf-8", portalIndexHTML)
	return true
}

func writePortalAsset(w http.ResponseWriter, r *http.Request, contentType string, content []byte) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(content)
}

func writePortalNotFound(w http.ResponseWriter, r *http.Request, requestID, message string) {
	if strings.HasPrefix(r.URL.Path, portalAPIPrefix) {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusNotFound, code: "not_found",
			title: "Not found", detail: message,
		})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusNotFound)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write([]byte(`<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>页面不存在 · Flanker</title><style>html{color-scheme:dark}body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0d0f12;color:#e9edf2;font:14px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC",sans-serif}.box{max-width:440px;padding:32px;text-align:center}h1{margin:0 0 8px;font-size:20px}p{margin:0;color:#939ba7}a{color:#8eb8ff}</style><div class="box"><h1>页面不存在</h1><p>` + message + `</p></div></html>`))
}

func methodNotAllowed(w http.ResponseWriter, r *http.Request, requestID, allow string) {
	w.Header().Set("Allow", allow)
	writeProblem(w, r, requestID, problemSpec{
		status: http.StatusMethodNotAllowed, code: "method_not_allowed",
		title: "Method not allowed", detail: "method is not allowed for this resource",
	})
}
