//go:build !sgtest

package agent

// testHook does nothing in the real program. The screenshot test build (go build -tags sgtest) puts the
// agent into named states from here; see testhooks_sgtest.go.
func (a *Agent) testHook() {}
