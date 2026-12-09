package api

import (
	"net/http"
	"strings"

	"github.com/EndoTheDev/omega/core"
)

// handleModuleOrSPA is the catch-all the fixed shell handlers fall through to. A module
// root belongs to the capsule mux. Everything else is either the app or a missed API
// route, and the two must not trade answers: a reader that asks for JSON gets a 404
// naming the path, never the page (an HTML body is a parse error, not data).
func (s *Server) handleModuleOrSPA(w http.ResponseWriter, r *http.Request) {
	modmux, roots := s.ModuleMux()
	if modmux != nil {
		seg := ""
		if rest, ok := strings.CutPrefix(r.URL.Path, "/"); ok && rest != "" {
			seg, _, _ = strings.Cut(rest, "/")
			seg = "/" + seg
		}
		if roots[seg] { // module-rooted: the capsule mux answers, missing = 404
			modmux.ServeHTTP(w, r)
			return
		}
	}
	if wantsJSON(r) && !assetLike(r.URL.Path) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no route: " + r.URL.Path})
		return
	}
	spaHandler(webuiFS).ServeHTTP(w, r)
}

// wantsJSON reads the request's own declaration. A browser navigation sends text/html;
// fetch() defaults to */* (a page), so only a client that names JSON is answered JSON.
func wantsJSON(r *http.Request) bool {
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "application/json") && !strings.Contains(accept, "text/html")
}

// moduleRouter builds the capsule mux and the route-root set. The
// routes arrive already tenant-checked and cross-claim-checked by the
// registry (RegisterRoute), so re-registration here cannot panic: one
// pattern, one owner in the ledger, deduped before the mux sees it.
func moduleRouter(routes []core.ModuleRoute) (*http.ServeMux, map[string]bool) {
	mux := http.NewServeMux()
	roots := map[string]bool{}
	seen := map[string]bool{}
	for _, rt := range routes {
		if seen[rt.Pattern] {
			continue
		}
		seen[rt.Pattern] = true
		pattern, handler := rt.Pattern, rt.Handler
		mux.HandleFunc(pattern, handler)
		p := pattern
		if i := strings.IndexByte(p, ' '); i > 0 && !strings.ContainsAny(p[:i], "/{") {
			p = p[i+1:] // strip the "GET " method prefix
		}
		rest := strings.TrimPrefix(p, "/")
		if rest == "" {
			continue
		}
		root := "/" + rest
		if i := strings.IndexByte(rest, '/'); i >= 0 {
			root = "/" + rest[:i]
		}
		roots[root] = true
	}
	return mux, roots
}
