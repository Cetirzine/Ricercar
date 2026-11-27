package swarm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ricercar/internal/agent"
	"ricercar/internal/engine"
)

// A scripted swarm: every role answers from a script, so the whole protocol runs end to end
// (planning, literature, a round with double verification and a repair turn, audit, isolated lemma
// check, process review, consolidation with one failed audit) without any model.
func TestSwarmEndToEnd(t *testing.T) {
	ws := t.TempDir()
	discoverModels = func(context.Context) []agent.ModelOption {
		return []agent.ModelOption{
			{Ref: "fake/deep", Kernel: "fake", Model: "deep", Tier: "frontier", Vendor: "a"},
			{Ref: "fake/other", Kernel: "fake", Model: "other", Tier: "frontier", Vendor: "b"},
			{Ref: "fake/quick", Kernel: "fake", Model: "quick", Tier: "fast", Vendor: "c"},
		}
	}
	var mu sync.Mutex
	calls := map[string]int{}
	var seen []string
	runAgent = func(ctx context.Context, req agent.Request, emit func(agent.Event)) (*agent.Result, error) {
		role := ""
		for _, r := range []string{"Coordinator (orchestrator)", "Literature reviewer", "Summarizer", "Investigator", "Solo verifier", "Cross verifier",
			"Auditor", "Lemma verifier (isolated)", "Process advisor", "Comparator", "Formal writer", "Final auditor", "Narrator"} {
			if strings.Contains(req.System, "\n# "+r+"\n") {
				role = r
			}
		}
		mu.Lock()
		calls[role]++
		n := calls[role]
		seen = append(seen, role+" "+req.Ref.String())
		mu.Unlock()
		write := func(name, body string) string {
			p := filepath.Join(req.Cwd, name)
			_ = os.WriteFile(p, []byte(body), 0o644)
			return p
		}
		emit(agent.Event{Kind: "tool", Tool: "literature_search", Input: "{}"})
		emit(agent.Event{Kind: "tool_done", Tool: "python", Text: "result 0.42"})
		ans := ""
		switch role {
		case "Coordinator (orchestrator)":
			switch {
			case strings.Contains(req.Prompt, "This is the start of the run"):
				ans = `{"title":"Test inquiry","domain":"computational","budget_calls":80,"max_rounds":3,"max_provers":4,"literature":[{"topic":"background","model":"fake/quick"}],"reason":"small"}`
			case calls[role] == 2:
				ans = `{"action":"open","directions":[{"claim":"x is 0.42","kind":"experiment","investigators":["fake/deep","fake/other"]}],"models":{"summarizer":"fake/quick","cross_verifier":"fake/other"},"reason":"start"}`
			default:
				ans = `{"action":"consolidate","models":{"writer":"fake/deep","final_auditor":"fake/other","comparator":"fake/deep"},"reason":"accepted"}`
			}
		case "Literature reviewer":
			ans = fmt.Sprintf(`{"notes":[{"title":"Background","content_file":%q,"sources":["doi:10.1000/x"]}]}`, write("lit.md", "Known: x ≈ 0.4 (doi:10.1000/x)."))
		case "Summarizer":
			ans = fmt.Sprintf(`{"briefing_file":%q}`, write("brief.md", "Target: x."))
		case "Investigator":
			if n == 1 { // first answer breaks the contract: the engine refuses, the agent is asked again
				ans = `{"target_claim":"x is 0.42","method":"m"}`
			} else {
				code := write("run.py", "import numpy as np\nprint(0.42)\n")
				ans = fmt.Sprintf(`{"target_claim":"x is 0.42","method":"computed","status":"complete","body_file":%q,"artifacts":[%q],"reproduce":"python run.py","board":"candidate written"}`,
					write("cand.md", "We computed x = 0.42 (p = 0.42)."), code)
			}
		case "Solo verifier":
			if strings.Contains(req.Prompt, "-p1 ") {
				ans = `{"verdict":"pass","reproduction":{"attempted":true,"matched":true,"method":"rerun"},"confirmed_fragments":[{"statement":"the computation is correct"}]}`
			} else {
				ans = `{"verdict":"fail","objections":[{"location":"§2","issue":"wrong data","severity":"major"}]}`
			}
		case "Cross verifier":
			ans = `{"verdicts":[{"slot_id":"r1-d1-p1","verdict":"pass","reproduction":{"attempted":true,"matched":true}},{"slot_id":"r1-d1-p2","verdict":"pass","reproduction":{"attempted":true,"matched":true}}],"ranking":["r1-d1-p1","r1-d1-p2"]}`
		case "Auditor":
			ans = fmt.Sprintf(`{"lemmas":[{"statement":"x = 0.42 under setup S","proof_file":%q,"source_slot":"r1-d1-p1"}]}`, write("L.md", "Re-run run.py."))
		case "Lemma verifier (isolated)":
			ans = `{"verdict":"pass"}`
		case "Process advisor":
			ans = `{"for_investigators":"Fix seeds.","observations":["r1-d1-p2 used the wrong data file"]}`
		case "Comparator":
			ans = `{"slot_id":"r1-d1-p1","reason":"only accepted"}`
		case "Formal writer":
			ans = fmt.Sprintf(`{"manuscript_file":%q}`, write("ms.md", fmt.Sprintf("# x = 0.42 (v%d)", n)))
		case "Final auditor":
			if n == 1 {
				ans = `{"verdict":"fail","objections":[{"issue":"notation undefined","severity":"major"}]}`
			} else {
				ans = `{"verdict":"pass"}`
			}
		default:
			ans = `{"overview":"ok"}`
		}
		text := "Done.\n```json\n" + ans + "\n```"
		emit(agent.Event{Kind: "text", Text: text})
		return &agent.Result{Text: text, SessionID: "s1"}, nil
	}
	defer func() { runAgent = agent.Run }()

	var emitted int
	var emu sync.Mutex
	hub := NewHub(func() Settings { return Settings{Workspace: ws, Parallel: 3} }, func(string, any) { emu.Lock(); emitted++; emu.Unlock() })
	sw, err := hub.Create(CreateArgs{Question: "What is x?"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		sw.mu.Lock()
		status, e := sw.Status, sw.Error
		sw.mu.Unlock()
		if status == "done" || status == "failed" || status == "stopped" {
			if status != "done" {
				t.Fatalf("status %s: %s\nboard: %v", status, e, sw.Board)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out in status %s, stage %s; calls %v", status, sw.Stage, calls)
		}
		time.Sleep(20 * time.Millisecond)
	}
	snap, err := hub.Snapshot(sw.Dir)
	if err != nil {
		t.Fatal(err)
	}
	st := snap.Engine.State
	if st.Phase != "done" || len(st.Rounds) != 1 || len(st.Rounds[0].Accepted) != 1 || st.Rounds[0].Accepted[0] != "r1-d1-p1" {
		t.Fatalf("engine: phase %s rounds %+v", st.Phase, st.Rounds)
	}
	if len(st.Final.Audits) != 2 || st.Final.Manuscript.Version != 2 {
		t.Fatalf("audits %+v", st.Final.Audits)
	}
	if calls["Investigator"] != 3 { // two slots, one repair turn
		t.Fatalf("investigator calls %d", calls["Investigator"])
	}
	if len(snap.Swarm.Contested) != 1 || snap.Swarm.Contested[0].Slot != "r1-d1-p2" {
		t.Fatalf("contested %+v", snap.Swarm.Contested)
	}
	if snap.Chain["broken"] != 0 || snap.Chain["entries"] < 20 {
		t.Fatalf("provenance chain %v", snap.Chain)
	}
	var lv *Member
	for _, m := range snap.Swarm.Members {
		if m.Role == "solo_verifier" && m.Assignment == "r1-d1-p1" {
			lv = m
		}
	}
	if lv == nil || lv.Ref == "fake/deep" {
		t.Fatalf("the solo verifier of a fake/deep candidate must run on another model, got %+v", lv)
	}
	if _, err := os.Stat(filepath.Join(ws, ".ricercar", "LESSONS.md")); err != nil {
		t.Fatal("lessons not written")
	}
	led, _ := engine.Open(sw.Dir)
	l, _ := led.LoadLedger()
	if len(l.Lemmas) != 1 || l.Lemmas[0].Status != "verified" {
		t.Fatalf("ledger %+v", l.Lemmas)
	}
	if emitted == 0 {
		t.Fatal("no events emitted")
	}
	// Tampering with the provenance log breaks the chain.
	p := filepath.Join(sw.Dir, "provenance.jsonl")
	b, _ := os.ReadFile(p)
	_ = os.WriteFile(p, []byte(strings.Replace(string(b), "Investigator", "investigator", 1)), 0o644)
	b2, _ := os.ReadFile(p)
	if string(b2) != string(b) {
		if _, broken := VerifyProvenance(sw.Dir); broken == 0 {
			t.Fatal("tampering not detected")
		}
	}
	b3 := strings.Replace(string(b), `"start"`, `"begin"`, 1)
	_ = os.WriteFile(p, []byte(b3), 0o644)
	if _, broken := VerifyProvenance(sw.Dir); broken == 0 {
		t.Fatal("tampering not detected")
	}
}

func TestExtractJSON(t *testing.T) {
	for _, s := range []string{"x ```json\n{\"a\":1}\n```", "text {\"a\": {\"b\": 2}} trailing", "```\n{\"a\":1}\n```"} {
		if _, err := ExtractJSON(s); err != nil {
			t.Fatalf("%q: %v", s, err)
		}
	}
	if _, err := ExtractJSON("no json here"); err == nil {
		t.Fatal("expected an error")
	}
}
