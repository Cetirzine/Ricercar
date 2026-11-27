package science

import (
	"context"
	"os"
	"testing"
)

// Which engines answer on this network: RICERCAR_LIVE_SEARCH=1 go test ./internal/science -run LiveSearch -v
func TestLiveSearch(t *testing.T) {
	if os.Getenv("RICERCAR_LIVE_SEARCH") == "" {
		t.Skip("set RICERCAR_LIVE_SEARCH=1")
	}
	ctx := context.Background()
	t.Logf("region %s, engines %v", Region(ctx), Engines(ctx))
	for _, id := range []string{"bing", "duckduckgo"} {
		rs, err := engines[id].search(ctx, "Schur number S(5) 160", 5)
		t.Logf("%s: %d results, err %v", id, len(rs), err)
		if len(rs) > 0 {
			t.Logf("  first: %s — %s", rs[0].Title, rs[0].URL)
		}
	}
	rs, errs := WebSearch(ctx, "Schur number S(5) 160", 5)
	t.Logf("merged: %d results, errors %v", len(rs), errs)
	if out, err := Fetch(ctx, "https://arxiv.org/abs/1711.08076"); err == nil {
		t.Logf("fetch ok: %.120q", out)
	} else {
		t.Logf("fetch: %v", err)
	}
}
