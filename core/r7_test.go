package core

import "testing"

// Round 6 review N1: the address Chrome shows as the title while a page loads is not a page title.
func TestLoadingTitle(t *testing.T) {
	url := "https://claude.ai/artifact/7f3c2a91-quant"
	for _, c := range []struct {
		title, url string
		want       bool
	}{
		{"claude.ai/artifact/7f3c2a91-quant", url, true},
		{"https://claude.ai/artifact/7f3c2a91-quant", url, true},
		{"claude.ai/artifact/7f3c2a91-quant", "", true},
		{"www.youtube.com/watch?v=Xq3j9", "", true},
		{"Profit and loss: 40 practice questions", url, false},
		{"Reserve Bank of India - Wikipedia", "", false},
		{"Notes", "", false},
		{"Untitled", url, false},
		{"", url, false},
	} {
		if got := loadingTitle(c.title, c.url); got != c.want {
			t.Errorf("loadingTitle(%q, %q) = %v, want %v", c.title, c.url, got, c.want)
		}
	}
}
