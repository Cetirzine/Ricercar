package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Live smoke test of the CLI drivers: one tiny turn per kernel listed in RICERCAR_LIVE
// (e.g. RICERCAR_LIVE=claude-code/haiku,codex/gpt-6-luna). It spends a few tokens, so it only runs
// when asked: go test ./internal/agent -run Live -v
func TestLive(t *testing.T) {
	spec := os.Getenv("RICERCAR_LIVE")
	if spec == "" {
		t.Skip("set RICERCAR_LIVE=kernel/model[,…] to run")
	}
	for _, r := range strings.Split(spec, ",") {
		ref := ParseRef(r)
		t.Run(ref.String(), func(t *testing.T) {
			var events int
			res, err := Run(context.Background(), Request{Ref: ref, Cwd: t.TempDir(), NoTools: true, Timeout: 3 * time.Minute,
				System: "Answer exactly as asked.", Prompt: "Reply with only this fenced block:\n```json\n{\"ok\": true}\n```"},
				func(Event) { events++ })
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(res.Text, `"ok"`) {
				t.Fatalf("unexpected reply: %q", res.Text)
			}
			t.Logf("session %s, %d events, usage %+v", res.SessionID, events, res.Usage)
		})
	}
}
