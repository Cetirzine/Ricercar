package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newRun(t *testing.T) *Run {
	t.Helper()
	r, _, err := Init(InitArgs{Workspace: t.TempDir(), Problem: "Is every even number > 2 a sum of two primes?", MaxProvers: 4})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, err error, sub string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), sub) {
		t.Fatalf("want error containing %q, got %v", sub, err)
	}
	if !IsProtocol(err) {
		t.Fatalf("want a protocol error, got %T", err)
	}
}

// One round with two slots on one direction; returns the slot ids.
func openRound(t *testing.T, r *Run, specs ...DirectionSpec) []SlotInfo {
	t.Helper()
	if len(specs) == 0 {
		specs = []DirectionSpec{{Claim: "Goldbach holds below 10^6", Kind: "experiment", Provers: 2}}
	}
	_, slots, err := r.OpenRound(specs, "")
	must(t, err)
	for _, s := range slots {
		_, err := r.SubmitBriefing(s.SlotID, "Read the problem.")
		must(t, err)
	}
	return slots
}

func TestDoubleVerification(t *testing.T) {
	r := newRun(t)
	slots := openRound(t, r)
	a, b := slots[0].SlotID, slots[1].SlotID
	_, err := r.SubmitDraft(DraftArgs{SlotID: a, TargetClaim: "x", Method: "m", Body: "proof"})
	must(t, err)
	wantErr(t, r.SubmitCrossVerdict(CrossArgs{Verdicts: []CrossEntry{{SlotID: a, Verdict: "pass"}}}), "candidates missing")
	_, err = r.SubmitDraft(DraftArgs{SlotID: b, TargetClaim: "x", Method: "m", Body: "proof"})
	must(t, err)
	_, err = r.SubmitDraft(DraftArgs{SlotID: b, TargetClaim: "x", Method: "m", Body: "again"})
	wantErr(t, err, "already has a candidate")
	wantErr(t, r.SubmitSoloVerdict(SoloArgs{SlotID: a, Verdict: "fail"}), "at least one objection")
	wantErr(t, r.SubmitSoloVerdict(SoloArgs{SlotID: a, Verdict: "pass", Objections: []Objection{{Issue: "gap", Severity: "major"}}}), "only carry minor")
	must(t, r.SubmitSoloVerdict(SoloArgs{SlotID: a, Verdict: "pass"}))
	must(t, r.SubmitSoloVerdict(SoloArgs{SlotID: b, Verdict: "pass"}))
	_, err = r.CloseRound()
	wantErr(t, err, "cross verifier has not judged")
	wantErr(t, r.SubmitCrossVerdict(CrossArgs{Verdicts: []CrossEntry{{SlotID: a, Verdict: "pass"}}}), "must judge every candidate")
	must(t, r.SubmitCrossVerdict(CrossArgs{Verdicts: []CrossEntry{{SlotID: a, Verdict: "pass"}, {SlotID: b, Verdict: "fail", Objections: []Objection{{Issue: "wrong"}}}}, Ranking: []string{a, b}}))
	res, err := r.CloseRound()
	must(t, err)
	if len(res.Accepted) != 1 || res.Accepted[0] != a {
		t.Fatalf("only the draft both verifiers passed is accepted, got %v", res.Accepted)
	}
	rec, _ := r.Record()
	if len(rec) != 2 || rec[1].Outcome != "rejected" || rec[1].Objections[0].By != "cross" {
		t.Fatalf("record: %+v", rec)
	}
}

func TestComputationalNeedsReproduction(t *testing.T) {
	r := newRun(t)
	slots := openRound(t, r, DirectionSpec{Claim: "c", Kind: "experiment", Provers: 1})
	a := slots[0].SlotID
	_, err := r.SubmitDraft(DraftArgs{SlotID: a, TargetClaim: "x", Method: "m", Body: "ran it", Reproduce: "python check.py"})
	must(t, err)
	wantErr(t, r.SubmitSoloVerdict(SoloArgs{SlotID: a, Verdict: "pass"}), "re-running or re-implementing")
	wantErr(t, r.SubmitSoloVerdict(SoloArgs{SlotID: a, Verdict: "pass", Reproduction: &Reproduction{Attempted: true, Matched: false}}), "did not match")
	must(t, r.SubmitSoloVerdict(SoloArgs{SlotID: a, Verdict: "pass", Reproduction: &Reproduction{Attempted: true, Matched: true, Method: "reimplemented"}}))
	wantErr(t, r.SubmitCrossVerdict(CrossArgs{Verdicts: []CrossEntry{{SlotID: a, Verdict: "pass"}}}), "computational")
}

func TestOptimizeNeedsScore(t *testing.T) {
	r := newRun(t)
	slots := openRound(t, r, DirectionSpec{Claim: "minimize the energy", Kind: "optimize", Provers: 1})
	_, err := r.SubmitDraft(DraftArgs{SlotID: slots[0].SlotID, TargetClaim: "x", Method: "m", Body: "b"})
	wantErr(t, err, "score")
	s := 3.5
	_, err = r.SubmitDraft(DraftArgs{SlotID: slots[0].SlotID, TargetClaim: "x", Method: "m", Body: "b", Score: &s})
	must(t, err)
}

func closeAccepted(t *testing.T, r *Run) string {
	t.Helper()
	slots := openRound(t, r, DirectionSpec{Claim: "c", Provers: 1})
	a := slots[0].SlotID
	_, err := r.SubmitDraft(DraftArgs{SlotID: a, TargetClaim: "x", Method: "m", Body: "b"})
	must(t, err)
	must(t, r.SubmitSoloVerdict(SoloArgs{SlotID: a, Verdict: "pass", ConfirmedFragments: []Fragment{{Statement: "Lemma A"}}}))
	must(t, r.SubmitCrossVerdict(CrossArgs{Verdicts: []CrossEntry{{SlotID: a, Verdict: "pass"}}}))
	res, err := r.CloseRound()
	must(t, err)
	if len(res.Fragments) != 1 {
		t.Fatalf("fragments: %+v", res.Fragments)
	}
	return a
}

func TestLedgerAndRoundOrder(t *testing.T) {
	r := newRun(t)
	closeAccepted(t, r)
	_, _, err := r.OpenRound([]DirectionSpec{{Claim: "next"}}, "")
	wantErr(t, err, "auditor has not processed")
	_, err = r.ProposeLemmas([]LemmaSpec{{Statement: "S", Proof: "P", DependsOn: []string{"L9"}}})
	wantErr(t, err, "not a verified ledger lemma")
	ids, err := r.ProposeLemmas([]LemmaSpec{{Statement: "S", Proof: "P"}})
	must(t, err)
	_, _, err = r.OpenRound([]DirectionSpec{{Claim: "next"}}, "")
	wantErr(t, err, "await isolated verification")
	must(t, r.LemmaVerdict(ids[0], "pass", nil))
	wantErr(t, r.LemmaVerdict(ids[0], "pass", nil), "already verified")
	_, _, err = r.OpenRound([]DirectionSpec{{Claim: "next"}}, "")
	wantErr(t, err, "process advisor")
	must(t, r.SetInstructions(InstructionArgs{ForProvers: "State hypotheses."}))
	_, _, err = r.OpenRound([]DirectionSpec{{Claim: "next"}}, "")
	must(t, err)
	b, _ := os.ReadFile(r.P.Lemma(ids[0]))
	if !strings.Contains(string(b), "(verified)") {
		t.Fatal("lemma file not marked verified")
	}
}

func TestExclusionNeedsEvidence(t *testing.T) {
	r := newRun(t)
	a := closeAccepted(t, r)
	_, err := r.MarkExcluded("bound 2", "refuted", "L1", "")
	wantErr(t, err, "verified evidence")
	e, err := r.MarkExcluded("bound 2", "refuted by the accepted counterexample", a, "d1")
	must(t, err)
	if e.ID != "X1" {
		t.Fatal(e.ID)
	}
	st, _ := r.Load()
	if st.direction("d1").Status != "excluded" {
		t.Fatal("direction not excluded")
	}
}

func TestConsolidation(t *testing.T) {
	r := newRun(t)
	a := closeAccepted(t, r)
	_, err := r.ProposeLemmas(nil)
	must(t, err)
	must(t, r.SetInstructions(InstructionArgs{}))
	c, err := r.BeginConsolidation()
	must(t, err)
	if len(c) != 1 {
		t.Fatal(c)
	}
	_, err = r.SubmitManuscript("m")
	wantErr(t, err, "comparator")
	must(t, r.SelectBest(a, "only one"))
	v, err := r.SubmitManuscript("# Theorem")
	must(t, err)
	_, err = r.SubmitManuscript("again")
	wantErr(t, err, "awaiting its final audit")
	ph, err := r.SubmitAudit("fail", []Objection{{Issue: "notation"}})
	must(t, err)
	if ph != "consolidation" {
		t.Fatal(ph)
	}
	v, err = r.SubmitManuscript("# Theorem v2")
	must(t, err)
	if v != 2 {
		t.Fatal(v)
	}
	ph, err = r.SubmitAudit("pass", nil)
	must(t, err)
	if ph != "done" {
		t.Fatal(ph)
	}
	if _, err := os.Stat(filepath.Join(r.P.FinalDir(), "manuscript-v1.md")); err != nil {
		t.Fatal(err)
	}
}

func TestPinsAndBudget(t *testing.T) {
	r, _, err := Init(InitArgs{Workspace: t.TempDir(), Problem: "p", Pins: map[string]string{"investigator": "opus"}, BudgetCalls: 10})
	must(t, err)
	_, _, err = r.Charge(ChargeArgs{Role: "investigator", Model: "sonnet"})
	wantErr(t, err, "pinned")
	for i := 0; i < 10; i++ {
		_, _, err = r.Charge(ChargeArgs{Role: "literature", Model: "haiku"})
		must(t, err)
	}
	_, _, err = r.OpenRound([]DirectionSpec{{Claim: "c"}}, "")
	wantErr(t, err, "budget")
}

func TestBradleyTerry(t *testing.T) {
	s := BradleyTerry([]string{"a", "b", "c"}, map[string]map[string]float64{"a": {"b": 3, "c": 3}, "b": {"c": 2}})
	if !(s["a"] > s["b"] && s["b"] > s["c"]) {
		t.Fatalf("order: %v", s)
	}
	sum := s["a"] + s["b"] + s["c"]
	if sum < 0.999 || sum > 1.001 {
		t.Fatal(sum)
	}
}
