//go:build sgtest

package server

import (
	"errors"
	"net/http"
	"strings"
)

// TestControl answers /api/test/<op> in the screenshot test build. The agent sets it (agent/testhooks_sgtest.go).
// method is GET or POST; body is the decoded JSON body of a POST (empty for GET).
var TestControl func(op, method string, body map[string]any) (any, error)

// testRoutes: /api/test/<op>, outside the usual API wrapper so it still answers while another account
// "holds" the data (the paused scenario). Only for local scripts: a request with an Origin (a web page) is refused.
func (s *Server) testRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/api/test/", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodPost {
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		if TestControl == nil {
			writeJSON(w, nil, errors.New("test hooks are not running yet"))
			return
		}
		body := map[string]any{}
		if r.Method == http.MethodPost {
			if err := readBody(r, &body, maxAPIBody); err != nil {
				writeJSON(w, nil, err)
				return
			}
		}
		out, err := TestControl(strings.TrimPrefix(r.URL.Path, "/api/test/"), r.Method, body)
		writeJSON(w, out, err)
	})
}
