//go:build !sgtest

package server

import "net/http"

// testRoutes adds nothing in the real program. The screenshot test build (go build -tags sgtest) adds
// /api/test/ here; see testhooks_sgtest.go.
func (s *Server) testRoutes(*http.ServeMux) {}
