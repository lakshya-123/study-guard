//go:build windows && sgtest

package main

import "studyguard/agent"

// The screenshot test build (go build -tags sgtest) turns on the scenario hooks (agent/testhooks_sgtest.go).
func init() { agent.TestHooksOn = true }
