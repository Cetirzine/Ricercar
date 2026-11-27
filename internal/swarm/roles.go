package swarm

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ricercar/internal/agent"
	"ricercar/internal/engine"
)

// ---------- the coordinator's decisions ----------

// digest is the protocol state the orchestrator decides from.
func (sw *Swarm) digest(st *engine.State) string {
	var b strings.Builder
	led, _ := sw.run.LoadLedger()
	rec, _ := sw.run.Record()
	fmt.Fprintf(&b, "## Problem\n\n%s\n\n", truncate(sw.run.Problem(), 6000))
	c := st.Config
	fmt.Fprintf(&b, "## Run\n\nphase %s · domain %s · priority %s · rounds %d/%d · calls %d/%d · max investigator slots per round %d\n",
		st.Phase, c.Domain, c.Priority, len(st.Rounds), c.MaxRounds, st.CallsUsed, c.BudgetCalls, c.MaxProvers)
	if c.SingleModel != "" {
		fmt.Fprintf(&b, "The person asked for one model for every agent: %s\n", c.SingleModel)
	}
	if len(c.Pins) > 0 {
		pins, _ := json.Marshal(c.Pins)
		fmt.Fprintf(&b, "Pinned by the person (role → model): %s\n", pins)
	}
	strengths := engine.Strengths(st)
	if len(st.Directions) > 0 {
		b.WriteString("\n## Directions\n\n")
		for _, d := range st.Directions {
			n, acc, rej := 0, 0, 0
			var objs []string
			for _, e := range rec {
				if e.DirectionID != d.ID {
					continue
				}
				n++
				switch e.Outcome {
				case "accepted":
					acc++
				case "rejected":
					rej++
					for _, o := range e.Objections {
						if o.Severity != "minor" && len(objs) < 3 {
							objs = append(objs, fmt.Sprintf("[%s/%s %s] %s", e.Slot, o.By, o.Severity, truncate(o.Issue, 180)))
						}
					}
				}
			}
			fmt.Fprintf(&b, "- %s (%s, %s): %s\n  attempts %d, accepted %d, rejected %d, Bradley–Terry strength %.2f", d.ID, d.Kind, d.Status, truncate(d.Claim, 400), n, acc, rej, strengths[d.ID])
			if d.BestScore != nil {
				fmt.Fprintf(&b, ", best verified score %g", *d.BestScore)
			}
			b.WriteString("\n")
			for _, o := range objs {
				b.WriteString("  objection " + o + "\n")
			}
		}
	}
	if led != nil {
		var v, x []string
		for _, l := range led.Lemmas {
			if l.Status == "verified" {
				v = append(v, l.ID+": "+truncate(l.Statement, 200))
			}
		}
		for _, e := range led.Excluded {
			x = append(x, e.ID+": "+truncate(e.Claim, 200))
		}
		fmt.Fprintf(&b, "\n## Ledger\n\nverified lemmas: %d\n%s\nexcluded: %d\n%s\n", len(v), bullet(v), len(x), bullet(x))
	}
	var accepted []string
	for _, rd := range st.Rounds {
		accepted = append(accepted, rd.Accepted...)
	}
	fmt.Fprintf(&b, "\naccepted candidates so far: %s\n", strings.Join(accepted, ", "))
	sw.mu.Lock()
	contested := append([]Contest(nil), sw.Contested...)
	msgs := append([]string(nil), sw.Messages...)
	sw.mu.Unlock()
	if len(contested) > 0 {
		b.WriteString("contested (the two verifiers disagreed): ")
		for _, c := range contested {
			b.WriteString(fmt.Sprintf("%s (solo %s, cross %s); ", c.Slot, c.Solo, c.Cross))
		}
		b.WriteString("\n")
	}
	if ins, err := os.ReadFile(sw.run.P.Instructions()); err == nil {
		fmt.Fprintf(&b, "\n## Standing instructions (process advisor)\n\n%s\n", truncate(string(ins), 4000))
	}
	b.WriteString("\n## Models you may use (ref · name · catalog tier/vendor)\n\n")
	sw.mu.Lock()
	for _, m := range sw.models {
		fmt.Fprintf(&b, "- %s · %s · %s/%s\n", m.Ref, m.Display, orDash(m.Tier), orDash(m.Vendor))
	}
	sw.mu.Unlock()
	stats := engine.ModelStats(st, rec)
	if len(stats) > 0 {
		sb, _ := json.Marshal(stats)
		fmt.Fprintf(&b, "\nPer-model outcomes in this run: %s\n", sb)
	}
	cat := agent.Catalog()
	cb, _ := json.Marshal(map[string]any{"avoid": cat["avoid"], "roles": cat["roles"]})
	fmt.Fprintf(&b, "\nModel advice (not rules): %s\n", cb)
	if len(msgs) > 0 {
		b.WriteString("\n## Messages from the person (honour them)\n\n" + bullet(msgs) + "\n")
	}
	return b.String()
}

func bullet(l []string) string {
	if len(l) == 0 {
		return "(none)"
	}
	return "- " + strings.Join(l, "\n- ")
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// decide asks the orchestrator for one JSON decision.
func (sw *Swarm) decide(ctx context.Context, kind, question string, st *engine.State) (map[string]any, error) {
	sw.mu.Lock()
	n := 0
	for _, m := range sw.Members {
		if m.Role == "orchestrator" {
			n++
		}
	}
	coord := sw.Coordinator
	sw.mu.Unlock()
	var out map[string]any
	_, err := sw.spawn(ctx, job{role: "orchestrator", id: fmt.Sprintf("coord-%d", n+1), assignment: kind, purpose: "decision: " + kind, round: len(st.Rounds),
		ref: coord, noTools: true,
		prompt: "Decide from the protocol facts below. Do not use tools; answer at once.\n\n" + sw.digest(st) + "\n\n## Decision\n\n" + question,
		accept: func(a map[string]any, _ *Member) error { out = a; return nil }})
	if err == nil {
		sw.mu.Lock()
		sw.Messages = nil // delivered
		sw.saveLocked()
		sw.mu.Unlock()
	}
	return out, err
}

func (sw *Swarm) planRun(ctx context.Context, st *engine.State) error {
	sw.setStage("Planning the inquiry")
	q := `This is the start of the run. Size it from the problem's difficulty and the models and quota available, and choose the opening literature searches.
Answer with:
{"title": "a short title (≤ 70 characters)", "domain": "mathematics|computational|empirical|theoretical|general",
 "budget_calls": <agent calls for the whole run; the paper reports O(100)–O(1000)>, "max_rounds": <n>, "max_provers": <investigator slots per round>,
 "priority": "quality|balanced|economy",
 "literature": [{"topic": "one non-overlapping topic: setting and definitions, named papers and conjectures, known results and barriers, data sources", "model": "<model ref>"}],
 "reason": "one or two sentences"}
Give 1–3 literature topics.`
	d, err := sw.decide(ctx, "plan_run", q, st)
	if err != nil {
		return sw.fatal(err)
	}
	la := engine.LimitArgs{BudgetCalls: num(d, "budget_calls"), MaxRounds: num(d, "max_rounds"), MaxProvers: num(d, "max_provers"),
		Priority: str(d, "priority"), Domain: str(d, "domain"), Reason: orStr(str(d, "reason"), "initial sizing")}
	if st.Config.Priority != "balanced" && st.Config.Priority != "" {
		la.Priority = "" // the person's choice stays
	}
	if err := sw.run.SetLimits(la); err != nil {
		sw.post("engine", "engine", "Sizing refused ("+err.Error()+"); keeping the defaults.")
	}
	if t := str(d, "title"); t != "" {
		sw.mu.Lock()
		sw.Title = truncate(t, 90)
		sw.mu.Unlock()
	}
	sw.post("coordinator", "decision", "Plan: "+orStr(str(d, "reason"), "run sized."))
	topics := decode[[]struct {
		Topic string `json:"topic"`
		Model string `json:"model"`
	}](d, "literature")
	if len(topics) == 0 {
		topics = append(topics, struct {
			Topic string `json:"topic"`
			Model string `json:"model"`
		}{Topic: "the problem's setting, definitions, the works it names, known results and barriers"})
	}
	if len(topics) > 4 {
		topics = topics[:4]
	}
	sw.setStage("Literature review")
	type lit struct{ topic, model string }
	var items []*engine.Slot // reuse the parallel helper with synthetic items
	tasks := map[string]lit{}
	for i, t := range topics {
		id := fmt.Sprintf("lit-%d", i+1)
		items = append(items, &engine.Slot{ID: id})
		tasks[id] = lit{t.Topic, t.Model}
	}
	err = sw.parallel(ctx, items, func(s *engine.Slot) error {
		t := tasks[s.ID]
		return sw.literature(ctx, st, s.ID, t.topic, t.model)
	})
	if err != nil {
		return err
	}
	sw.mu.Lock()
	sw.Planned = true
	sw.saveLocked()
	sw.mu.Unlock()
	return nil
}

func (sw *Swarm) literature(ctx context.Context, st *engine.State, id, topic, model string) error {
	if !sw.available(model) {
		model = sw.model("literature", id, "", nil)
	}
	_, err := sw.spawn(ctx, job{role: "literature", id: id, assignment: id, purpose: "literature: " + truncate(topic, 120), round: len(st.Rounds), ref: model,
		prompt: fmt.Sprintf("Your topic: %s\n\nRead %s first.", topic, sw.run.P.Problem()),
		accept: func(a map[string]any, m *Member) error {
			notes, _ := a["notes"].([]any)
			if len(notes) == 0 {
				return &engine.Error{Msg: "notes must list at least one note"}
			}
			for _, x := range notes {
				n, _ := x.(map[string]any)
				content, err := text(n, "content")
				if err != nil {
					return err
				}
				if _, err := sw.run.AddLiterature(str(n, "title"), content, strs(n, "sources"), m.ID+" ("+m.Ref+")"); err != nil {
					return err
				}
			}
			return nil
		}})
	if err != nil && !engine.IsProtocol(err) && ctx.Err() == nil {
		sw.post("engine", "error", id+" could not complete: "+truncate(err.Error(), 300)+" — continuing without it.")
	}
	return nil
}

func (sw *Swarm) planRound(ctx context.Context, st *engine.State) error {
	sw.setStage("The coordinator is deciding")
	n := len(st.Rounds) + 1
	exhausted := len(st.Rounds) >= st.Config.MaxRounds || st.CallsUsed >= st.Config.BudgetCalls
	accepted := false
	for _, rd := range st.Rounds {
		if len(rd.Accepted) > 0 {
			accepted = true
		}
	}
	q := fmt.Sprintf(`Decide what happens next (round %d would be next).
- "open": open a round. Directions: a precise claim to establish or refute, or kind counterexample / repair / finalize / hypothesis / experiment / optimize / replicate; reuse an existing direction by id. Spread at most max_provers investigator slots by the problem's explicit asks, the ledger, the Bradley–Terry strengths and the advisor's allocation advice. Name a model for every investigator (diverse), and for this round's summarizer, solo and cross verifiers, auditor, lemma verifier and advisor.
- "literature": a targeted search first, when attempts fail at the same step in two rounds.
- "consolidate": a candidate was accepted and the avenues the problem asks for are exhausted, or the limits leave no room.
- "stop": the limits are reached with nothing accepted.
Optionally record dead ends ("exclusions") — only with a verified lemma id or an accepted slot id as evidence.
Answer with:
{"action": "open|literature|consolidate|stop",
 "directions": [{"id": "existing id, or omit", "claim": "for a new direction", "kind": "...", "investigators": ["<model ref>", ...]}],
 "models": {"summarizer": "<ref>", "solo_verifier": "<ref>", "cross_verifier": "<ref>", "auditor": "<ref>", "lemma_verifier": "<ref>", "advisor": "<ref>", "comparator": "<ref>", "writer": "<ref>", "final_auditor": "<ref>", "literature": "<ref>"},
 "literature": [{"topic": "..."}],
 "limits": {"budget_calls": <optional resize>, "max_rounds": <optional>},
 "exclusions": [{"claim": "...", "reason": "...", "evidence": "L3 or r2-d1-p1", "direction_id": "d1"}],
 "reason": "one or two sentences of protocol facts"}`, n)
	if exhausted {
		q += "\n\nThe round or call limit is reached: choose consolidate (if something was accepted) or stop, or resize the limits with a reason if the person's wishes or the quota allow it."
	}
	d, err := sw.decide(ctx, "plan_round", q, st)
	if err != nil {
		return sw.fatal(err)
	}
	for _, x := range decode[[]struct {
		Claim, Reason, Evidence string
		DirectionID             string `json:"direction_id"`
	}](d, "exclusions") {
		if e, err := sw.run.MarkExcluded(x.Claim, x.Reason, x.Evidence, x.DirectionID); err == nil {
			sw.post("engine", "engine", fmt.Sprintf("Dead end recorded %s: %s (evidence %s)", e.ID, truncate(x.Claim, 200), x.Evidence))
		} else {
			sw.post("engine", "engine", "Exclusion refused: "+err.Error())
		}
	}
	if lim, ok := d["limits"].(map[string]any); ok && (num(lim, "budget_calls") > 0 || num(lim, "max_rounds") > 0) {
		if err := sw.run.SetLimits(engine.LimitArgs{BudgetCalls: num(lim, "budget_calls"), MaxRounds: num(lim, "max_rounds"), Reason: orStr(str(d, "reason"), "resize")}); err != nil {
			sw.post("engine", "engine", "Resize refused: "+err.Error())
		}
	}
	if mm, ok := d["models"].(map[string]any); ok {
		sw.mu.Lock()
		for role, v := range mm {
			if s, ok := v.(string); ok {
				sw.Plan[role] = s
			}
		}
		sw.saveLocked()
		sw.mu.Unlock()
	}
	reason := orStr(str(d, "reason"), "")
	action := str(d, "action")
	switch action {
	case "literature":
		topics := decode[[]struct {
			Topic string `json:"topic"`
		}](d, "literature")
		if len(topics) == 0 {
			return sw.fatal(fmt.Errorf("the coordinator chose a literature search without a topic"))
		}
		sw.post("coordinator", "decision", "Targeted literature search: "+reason)
		sw.setStage("Targeted literature search")
		for i, t := range topics {
			if i >= 2 {
				break
			}
			_ = sw.literature(ctx, st, fmt.Sprintf("lit-r%d-%d", n, i+1), t.Topic, sw.Plan["literature"])
		}
		return nil
	case "consolidate":
		if !accepted {
			sw.post("engine", "engine", "Consolidation needs an accepted candidate; asking again.")
			sw.mu.Lock()
			sw.Messages = append(sw.Messages, "(engine) Nothing has been accepted yet, so consolidation is not possible: open a round or stop.")
			sw.mu.Unlock()
			return nil
		}
		if _, err := sw.run.BeginConsolidation(); err != nil {
			return sw.fatal(err)
		}
		sw.post("coordinator", "decision", "Consolidation: "+reason)
		return nil
	case "stop":
		sw.post("coordinator", "decision", "Stop: "+reason)
		return sw.run.Stop(orStr(reason, "the coordinator stopped the run"))
	}
	// open
	dirs := decode[[]struct {
		ID            string   `json:"id"`
		Claim         string   `json:"claim"`
		Kind          string   `json:"kind"`
		Investigators []string `json:"investigators"`
		Provers       int      `json:"provers"`
	}](d, "directions")
	if len(dirs) == 0 {
		return sw.fatal(fmt.Errorf("the coordinator opened a round without directions"))
	}
	var specs []engine.DirectionSpec
	for _, x := range dirs {
		k := len(x.Investigators)
		if k == 0 {
			k = max(1, x.Provers)
		}
		specs = append(specs, engine.DirectionSpec{ID: x.ID, Claim: x.Claim, Kind: x.Kind, Provers: k})
	}
	round, slots, err := sw.run.OpenRound(specs, reason)
	if err != nil {
		// Tell the coordinator why and let it decide again.
		sw.post("engine", "engine", "Round refused: "+err.Error())
		sw.mu.Lock()
		sw.Messages = append(sw.Messages, "(engine) Your last decision was refused: "+err.Error())
		sw.mu.Unlock()
		return nil
	}
	// Investigator models per slot, in the order given.
	sw.mu.Lock()
	i := 0
	for _, x := range dirs {
		for _, ref := range x.Investigators {
			if i < len(slots) {
				sw.Plan[slots[i].SlotID] = ref
			}
			i++
		}
		if len(x.Investigators) == 0 {
			i += max(1, x.Provers)
		}
	}
	sw.saveLocked()
	sw.mu.Unlock()
	var names []string
	for _, s := range slots {
		names = append(names, s.SlotID)
	}
	sw.post("coordinator", "decision", fmt.Sprintf("Round %s opened with %d slot(s) (%s). %s", roman(round), len(slots), strings.Join(names, ", "), reason))
	return nil
}

func num(a map[string]any, k string) int {
	if f, ok := a[k].(float64); ok {
		return int(f)
	}
	return 0
}

func orStr(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

func (sw *Swarm) fatal(err error) error {
	if engine.IsProtocol(err) {
		return err
	}
	return &fatalError{err}
}

// ---------- the round ----------

func (sw *Swarm) direction(st *engine.State, id string) *engine.Direction {
	for _, d := range st.Directions {
		if d.ID == id {
			return d
		}
	}
	return &engine.Direction{ID: id}
}

func (sw *Swarm) summarize(ctx context.Context, st *engine.State, rd *engine.Round, s *engine.Slot) error {
	d := sw.direction(st, s.DirectionID)
	id := "sum-" + s.ID
	prompt := fmt.Sprintf(`Write the briefing for slot %s (round %d).
Direction %s (%s): %s

Read: %s, the literature notes in %s, %s, %s and the record %s (attempts for %s first).`,
		s.ID, rd.N, d.ID, d.Kind, d.Claim, sw.run.P.Problem(), sw.run.P.LitDir(), sw.run.P.Ledger(), sw.run.P.Instructions(), sw.run.P.Record(), d.ID)
	_, err := sw.spawn(ctx, job{role: "summarizer", id: id, assignment: s.ID, purpose: "briefing for " + s.ID, round: rd.N,
		ref: sw.model("summarizer", "summarizer", "", nil), prompt: prompt,
		accept: func(a map[string]any, _ *Member) error {
			t, err := text(a, "briefing")
			if err != nil {
				return err
			}
			_, err = sw.run.SubmitBriefing(s.ID, t)
			return err
		}})
	if err != nil {
		return sw.slotFailed(s.ID, "no briefing: "+err.Error(), err)
	}
	return nil
}

func (sw *Swarm) slotFailed(slot, reason string, err error) error {
	if ctx := err; ctx != nil && strings.Contains(err.Error(), "context canceled") {
		return err
	}
	if e := sw.run.AbandonSlot(slot, truncate(reason, 1800)); e != nil {
		sw.post("engine", "error", slot+": "+e.Error())
	} else {
		sw.post("engine", "engine", slot+" abandoned: "+truncate(reason, 300))
	}
	return nil
}

func (sw *Swarm) investigate(ctx context.Context, st *engine.State, rd *engine.Round, s *engine.Slot) error {
	d := sw.direction(st, s.DirectionID)
	prompt := fmt.Sprintf(`You are investigator %s (round %d).
Direction %s (%s): %s

Your briefing: %s
Also read %s and %s.`, s.ID, rd.N, d.ID, d.Kind, d.Claim, sw.run.P.Briefing(rd.N, s.ID), sw.run.P.Problem(), sw.run.P.Instructions())
	if d.Kind == "optimize" {
		prompt += "\n\nThis is an optimize direction: report the evaluator's number as `score` (higher is better unless the problem says otherwise, in which case report the negated value and say so), and give the command that recomputes it."
	}
	_, err := sw.spawn(ctx, job{role: "investigator", id: "inv-" + s.ID, assignment: s.ID, purpose: "investigates " + d.ID, round: rd.N,
		ref: sw.model("investigator", s.ID, "", nil), prompt: prompt, links: []string{"sum-" + s.ID},
		accept: func(a map[string]any, _ *Member) error {
			body, err := text(a, "body")
			if err != nil {
				return err
			}
			var score *float64
			if f, ok := a["score"].(float64); ok {
				score = &f
			}
			arts := strs(a, "artifacts")
			if _, err := sw.run.SubmitDraft(engine.DraftArgs{SlotID: s.ID, TargetClaim: str(a, "target_claim"), Method: str(a, "method"), Body: body,
				Status: str(a, "status"), Artifacts: arts, Reproduce: str(a, "reproduce"), Score: score}); err != nil {
				return err
			}
			sigs := sw.codeSignals(s.ID, arts, body)
			sw.mu.Lock()
			sw.Signals[s.ID] = append(sw.Signals[s.ID], sigs...)
			sw.mu.Unlock()
			for _, sg := range sigs {
				if sg.Severity >= 3 {
					sw.post("engine", "signal", s.ID+": "+sg.String())
				}
			}
			return nil
		}})
	if err != nil {
		return sw.slotFailed(s.ID, "no candidate: "+err.Error(), err)
	}
	return nil
}

func (sw *Swarm) investigatorRef(slot string) string {
	sw.mu.Lock()
	defer sw.mu.Unlock()
	for i := len(sw.Members) - 1; i >= 0; i-- {
		m := sw.Members[i]
		if m.Role == "investigator" && m.Assignment == slot && m.Status == "done" {
			return m.Ref
		}
	}
	return ""
}

func (sw *Swarm) soloVerify(ctx context.Context, st *engine.State, rd *engine.Round, s *engine.Slot) error {
	d := sw.direction(st, s.DirectionID)
	inv := sw.investigatorRef(s.ID)
	ref := sw.model("solo_verifier", "solo-"+s.ID, sw.vendorOf(inv), nil)
	if ref == inv { // never the investigator's own model when another is available
		if alt := sw.pick("solo_verifier", sw.vendorOf(inv), map[string]int{inv: 100}); alt != "" {
			ref = alt
		}
	}
	comp := ""
	if s.Computational {
		comp = "\nThis candidate is computational: reproduce it in your own directory (copy, re-run; re-implement the key computation from the description where you can) before you pass it."
	}
	prompt := fmt.Sprintf(`Verify candidate %s (round %d).
Direction %s (%s): %s
Candidate: %s
Its files (if any) are under %s.
Also read %s and the verifier section of %s. Do not read the briefing or the other candidates.%s

%s`, s.ID, rd.N, d.ID, d.Kind, d.Claim, sw.run.P.Draft(rd.N, s.ID), filepath.Join(sw.Dir, "agents", "inv-"+s.ID), sw.run.P.Problem(), sw.run.P.Instructions(), comp, sw.signalsText(s.ID))
	_, err := sw.spawn(ctx, job{role: "solo_verifier", id: "solo-" + s.ID, assignment: s.ID, purpose: "verifies " + s.ID, round: rd.N, ref: ref, prompt: prompt,
		links: []string{"inv-" + s.ID},
		accept: func(a map[string]any, _ *Member) error {
			return sw.run.SubmitSoloVerdict(engine.SoloArgs{SlotID: s.ID, Verdict: str(a, "verdict"), Objections: objections(a), ConfirmedFragments: fragments(a),
				CitationsChecked: strs(a, "citations_checked"), Reproduction: decodePtr[engine.Reproduction](a, "reproduction"), Checklist: strs(a, "checklist")})
		}})
	if err != nil && ctx.Err() == nil {
		// No silent pass: a review that could not be done is a failing verdict, stated as such.
		sw.post("engine", "engine", fmt.Sprintf("%s: the solo review could not be completed (%s); recorded as unreviewed, which fails the candidate.", s.ID, truncate(err.Error(), 200)))
		if e := sw.run.SubmitSoloVerdict(engine.SoloArgs{SlotID: s.ID, Verdict: "fail", Objections: []engine.Objection{{Location: "review", Issue: "unreviewed: the solo verification could not be completed (" + truncate(err.Error(), 300) + ")", Severity: "major"}}}); e != nil {
			sw.post("engine", "error", e.Error())
		}
	}
	return nil
}

func decodePtr[T any](a map[string]any, k string) *T {
	if _, ok := a[k]; !ok {
		return nil
	}
	v := decode[T](a, k)
	return &v
}

func (sw *Swarm) crossVerify(ctx context.Context, st *engine.State, rd *engine.Round) error {
	var list []string
	var links []string
	vendors := map[string]int{}
	for _, s := range rd.Slots {
		if !s.Draft {
			continue
		}
		comp := ""
		if s.Computational {
			comp = " (computational: reproduce before passing)"
		}
		list = append(list, fmt.Sprintf("- %s (direction %s): %s%s; its files: %s\n  %s", s.ID, s.DirectionID, sw.run.P.Draft(rd.N, s.ID), comp,
			filepath.Join(sw.Dir, "agents", "inv-"+s.ID), strings.ReplaceAll(sw.signalsText(s.ID), "\n", "\n  ")))
		links = append(links, "inv-"+s.ID)
		vendors[sw.vendorOf(sw.investigatorRef(s.ID))]++
	}
	major, best := "", 0
	for v, c := range vendors {
		if c > best {
			major, best = v, c
		}
	}
	var dirs []string
	for _, d := range st.Directions {
		dirs = append(dirs, fmt.Sprintf("%s (%s): %s", d.ID, d.Kind, truncate(d.Claim, 500)))
	}
	prompt := fmt.Sprintf(`Cross-verify all candidates of round %d, side by side.
Directions:
%s

Candidates:
%s

Also read %s and the verifier section of %s. Do not read the solo verdicts.`, rd.N, bullet(dirs), strings.Join(list, "\n"), sw.run.P.Problem(), sw.run.P.Instructions())
	_, err := sw.spawn(ctx, job{role: "cross_verifier", id: fmt.Sprintf("cross-r%d", rd.N), assignment: fmt.Sprintf("r%d", rd.N), purpose: fmt.Sprintf("cross-verifies round %d", rd.N),
		round: rd.N, ref: sw.model("cross_verifier", "cross_verifier", major, nil), prompt: prompt, links: links,
		accept: func(a map[string]any, _ *Member) error {
			var entries []engine.CrossEntry
			l, _ := a["verdicts"].([]any)
			for _, x := range l {
				v, _ := x.(map[string]any)
				entries = append(entries, engine.CrossEntry{SlotID: str(v, "slot_id"), Verdict: str(v, "verdict"), Objections: objections(v),
					ConfirmedFragments: fragments(v), Reproduction: decodePtr[engine.Reproduction](v, "reproduction")})
			}
			return sw.run.SubmitCrossVerdict(engine.CrossArgs{Verdicts: entries, SharedBlindSpots: strs(a, "shared_blind_spots"), Ranking: strs(a, "ranking")})
		}})
	if err != nil && ctx.Err() == nil {
		sw.post("engine", "engine", fmt.Sprintf("Round %d: the cross review could not be completed (%s); every candidate is recorded as unreviewed, which fails it.", rd.N, truncate(err.Error(), 200)))
		var entries []engine.CrossEntry
		for _, s := range rd.Slots {
			if s.Draft {
				entries = append(entries, engine.CrossEntry{SlotID: s.ID, Verdict: "fail", Objections: []engine.Objection{{Location: "review", Issue: "unreviewed: the cross verification could not be completed", Severity: "major"}}})
			}
		}
		if e := sw.run.SubmitCrossVerdict(engine.CrossArgs{Verdicts: entries}); e != nil {
			return sw.fatal(e)
		}
	}
	return nil
}

// afterClose reports the round, and marks candidates the two verifiers disagreed on as contested
// (SieveSci: disagreements that do not settle are shown to the person).
func (sw *Swarm) afterClose(n int, res *engine.CloseResult) {
	rec, _ := sw.run.Record()
	sw.mu.Lock()
	sw.Fragments = res.Fragments
	var contested []Contest
	for _, e := range rec {
		if e.Round == n && e.Solo != "" && e.Cross != "" && e.Solo != e.Cross {
			why := ""
			for _, o := range e.Objections {
				if o.Severity != "minor" {
					why = o.By + ": " + truncate(o.Issue, 200)
					break
				}
			}
			contested = append(contested, Contest{Slot: e.Slot, Round: n, Solo: e.Solo, Cross: e.Cross, Reason: why})
		}
	}
	sw.Contested = append(sw.Contested, contested...)
	sw.saveLocked()
	sw.mu.Unlock()
	acc := "none"
	if len(res.Accepted) > 0 {
		acc = strings.Join(res.Accepted, ", ")
	}
	sw.post("engine", "engine", fmt.Sprintf("Round %s closed. Accepted (passed both verifiers): %s. Confirmed fragments for the auditor: %d.", roman(n), acc, len(res.Fragments)))
	for _, b := range res.BlindSpot {
		sw.post("engine", "engine", "Shared blind spot: "+truncate(b, 300))
	}
	for _, c := range contested {
		sw.post("engine", "contested", fmt.Sprintf("%s is contested: solo %s, cross %s. %s", c.Slot, c.Solo, c.Cross, c.Reason))
	}
}

func (sw *Swarm) audit(ctx context.Context, st *engine.State, rd *engine.Round) error {
	sw.mu.Lock()
	fr, _ := json.MarshalIndent(sw.Fragments, "", " ")
	sw.mu.Unlock()
	prompt := fmt.Sprintf(`Audit round %d. Verdicts: %s. Candidates: %s. Accepted: %s.
Confirmed fragments reported by the verifiers:
%s

Current ledger: %s`, rd.N, filepath.Join(sw.run.P.Round(rd.N), "verdicts"), filepath.Join(sw.run.P.Round(rd.N), "drafts"), strings.Join(rd.Accepted, ", "), fr, sw.run.P.Ledger())
	_, err := sw.spawn(ctx, job{role: "auditor", id: fmt.Sprintf("aud-r%d", rd.N), assignment: fmt.Sprintf("r%d", rd.N), purpose: fmt.Sprintf("extracts lemmas from round %d", rd.N),
		round: rd.N, ref: sw.model("auditor", "auditor", "", nil), prompt: prompt, links: []string{fmt.Sprintf("cross-r%d", rd.N)},
		accept: func(a map[string]any, _ *Member) error {
			var specs []engine.LemmaSpec
			l, _ := a["lemmas"].([]any)
			for _, x := range l {
				v, _ := x.(map[string]any)
				proof, err := text(v, "proof")
				if err != nil {
					return err
				}
				specs = append(specs, engine.LemmaSpec{Statement: str(v, "statement"), Proof: proof, SourceSlot: str(v, "source_slot"), DependsOn: strs(v, "depends_on")})
			}
			ids, err := sw.run.ProposeLemmas(specs)
			if err == nil && len(ids) > 0 {
				sw.post("engine", "engine", "Lemmas proposed for isolated verification: "+strings.Join(ids, ", "))
			}
			return err
		}})
	if err != nil && ctx.Err() == nil {
		sw.post("engine", "engine", fmt.Sprintf("Round %d: the audit could not be completed (%s); no lemmas enter the ledger from this round.", rd.N, truncate(err.Error(), 200)))
		if _, e := sw.run.ProposeLemmas(nil); e != nil {
			return sw.fatal(e)
		}
	}
	return nil
}

func (sw *Swarm) verifyLemma(ctx context.Context, st *engine.State, l *engine.Lemma, ledger *engine.Ledger) error {
	var deps []string
	for _, d := range l.DependsOn {
		deps = append(deps, sw.run.P.Lemma(d))
	}
	prompt := fmt.Sprintf("Verify lemma %s in isolation: %s\nVerified lemmas it depends on: %s\nDo not read the candidate it came from.", l.ID, l.Path, bullet(deps))
	_, err := sw.spawn(ctx, job{role: "lemma_verifier", id: "lv-" + l.ID, assignment: l.ID, purpose: "isolated check of " + l.ID, round: l.Round,
		ref: sw.model("lemma_verifier", "lemma_verifier", "", nil), prompt: prompt, links: []string{fmt.Sprintf("aud-r%d", l.Round)},
		accept: func(a map[string]any, _ *Member) error {
			if err := sw.run.LemmaVerdict(l.ID, str(a, "verdict"), objections(a)); err != nil {
				return err
			}
			sw.post("engine", "engine", fmt.Sprintf("%s %s.", l.ID, map[bool]string{true: "verified: enters the ledger", false: "rejected"}[str(a, "verdict") == "pass"]))
			return nil
		}})
	if err != nil && ctx.Err() == nil {
		_ = sw.run.LemmaVerdict(l.ID, "fail", []engine.Objection{{Issue: "unreviewed: the isolated verification could not be completed", Severity: "major"}})
		sw.post("engine", "engine", l.ID+": isolated verification could not be completed; rejected (no silent pass).")
	}
	return nil
}

func (sw *Swarm) advise(ctx context.Context, st *engine.State, rd *engine.Round) error {
	prompt := fmt.Sprintf("Review the process after round %d. Read %s, %s, every verdict under %s, %s and %s.",
		rd.N, sw.run.P.Log(), sw.run.P.Record(), filepath.Join(sw.Dir, "rounds"), sw.run.P.Ledger(), sw.run.P.Instructions())
	_, err := sw.spawn(ctx, job{role: "advisor", id: fmt.Sprintf("adv-r%d", rd.N), assignment: fmt.Sprintf("r%d", rd.N), purpose: fmt.Sprintf("process review after round %d", rd.N),
		round: rd.N, ref: sw.model("advisor", "advisor", "", nil), prompt: prompt, links: []string{fmt.Sprintf("cross-r%d", rd.N)},
		accept: func(a map[string]any, _ *Member) error {
			ia := engine.InstructionArgs{ForProvers: str(a, "for_investigators"), ForVerifiers: str(a, "for_verifiers"), AllocationAdvice: str(a, "allocation_advice"), Observations: strs(a, "observations")}
			if err := sw.run.SetInstructions(ia); err != nil {
				return err
			}
			sw.lessons(ia.Observations)
			return nil
		}})
	if err != nil && ctx.Err() == nil {
		sw.post("engine", "engine", fmt.Sprintf("Round %d: the process review could not be completed (%s); standing instructions unchanged.", rd.N, truncate(err.Error(), 200)))
		if e := sw.run.SetInstructions(engine.InstructionArgs{Observations: []string{"process review unavailable this round"}}); e != nil {
			return sw.fatal(e)
		}
	}
	return nil
}

// lessons keeps the advisor's process observations across runs of a workspace (SieveSci's
// governed long-term memory: only process facts, from one role, bounded in size).
func (sw *Swarm) lessons(obs []string) {
	if len(obs) == 0 {
		return
	}
	p := filepath.Join(sw.hub.Settings().Workspace, ".ricercar", "LESSONS.md")
	b, _ := os.ReadFile(p)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = []string{"# Process lessons (written by process advisors; process only, never results)"}
	}
	lines = append(lines, "", "## "+sw.Title)
	for _, o := range obs {
		lines = append(lines, "- "+truncate(strings.ReplaceAll(o, "\n", " "), 400))
	}
	if len(lines) > 400 {
		lines = append(lines[:1], lines[len(lines)-399:]...)
	}
	_ = os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// narrate refreshes the Overview: a deterministic one always; an LLM narrator when enabled.
func (sw *Swarm) narrate(ctx context.Context, final bool) {
	st, err := sw.run.Load()
	if err != nil {
		return
	}
	led, _ := sw.run.LoadLedger()
	verified := 0
	if led != nil {
		for _, l := range led.Lemmas {
			if l.Status == "verified" {
				verified++
			}
		}
	}
	var acc []string
	for _, rd := range st.Rounds {
		acc = append(acc, rd.Accepted...)
	}
	ov := fmt.Sprintf("%s. %d round(s) run, %d direction(s) explored, %d candidate(s) accepted by both verifiers, %d lemma(s) in the ledger.",
		map[string]string{"literature": "Surveying the literature", "rounds": "Investigating", "consolidation": "Consolidating the verified result", "done": "Complete: the manuscript passed its final audit", "stopped": "Stopped"}[st.Phase],
		len(st.Rounds), len(st.Directions), len(acc), verified)
	sw.mu.Lock()
	sw.Overview, sw.OverviewBy = ov, ""
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitSwarm()
	if !sw.hub.Settings().Narrate || ctx.Err() != nil {
		return
	}
	_, _ = sw.spawn(ctx, job{role: "narrator", id: fmt.Sprintf("nar-%d", len(st.Rounds)) + map[bool]string{true: "-final", false: ""}[final], assignment: "overview", purpose: "overview",
		round: len(st.Rounds), ref: sw.model("narrator", "narrator", "", nil), noTools: true, prompt: "Write the Overview from this status:\n\n" + sw.digest(st),
		accept: func(a map[string]any, _ *Member) error {
			if o := str(a, "overview"); o != "" {
				sw.mu.Lock()
				sw.Overview, sw.OverviewBy = o, "narrator"
				sw.saveLocked()
				sw.mu.Unlock()
				sw.emitSwarm()
			}
			return nil
		}})
}

// ---------- consolidation ----------

func (sw *Swarm) consolidate(ctx context.Context, st *engine.State) error {
	var cands []string
	var links []string
	for _, rd := range st.Rounds {
		for _, id := range rd.Accepted {
			cands = append(cands, fmt.Sprintf("%s: %s (verdicts in %s)", id, sw.run.P.Draft(rd.N, id), filepath.Join(sw.run.P.Round(rd.N), "verdicts")))
			links = append(links, "inv-"+id)
		}
	}
	sort.Strings(cands)
	if st.Final.Choice == nil {
		sw.setStage("Consolidation · comparison")
		_, err := sw.spawn(ctx, job{role: "comparator", id: "cmp", assignment: "final", purpose: "chooses the strongest verified result", round: len(st.Rounds),
			ref: sw.model("comparator", "comparator", "", nil), links: links,
			prompt: fmt.Sprintf("Accepted candidates:\n%s\n\nProblem: %s", bullet(cands), sw.run.P.Problem()),
			accept: func(a map[string]any, _ *Member) error { return sw.run.SelectBest(str(a, "slot_id"), str(a, "reason")) }})
		if err != nil {
			return sw.fatal(err)
		}
		st2, _ := sw.run.Load()
		sw.post("engine", "engine", "Chosen for the manuscript: "+st2.Final.Choice.SlotID+". "+truncate(st2.Final.Choice.Reason, 300))
		return nil
	}
	m := st.Final.Manuscript
	n := len(st.Final.Audits)
	needWriter := m == nil || (n > 0 && st.Final.Audits[n-1].Verdict == "fail" && st.Final.Audits[n-1].Version == m.Version)
	if needWriter {
		if n >= 3 {
			return sw.run.Stop("the manuscript failed its final audit three times; the verified candidate and the audits are kept")
		}
		v := 1
		rev := ""
		if m != nil {
			v = m.Version + 1
			rev = fmt.Sprintf("\nThis is a revision: address every objection in %s.", filepath.Join(sw.run.P.FinalDir(), fmt.Sprintf("audit-v%d.json", m.Version)))
		}
		sw.setStage(fmt.Sprintf("Consolidation · manuscript v%d", v))
		_, err := sw.spawn(ctx, job{role: "writer", id: fmt.Sprintf("wri-v%d", v), assignment: fmt.Sprintf("v%d", v), purpose: "writes the manuscript", round: len(st.Rounds),
			ref: sw.model("writer", "writer", "", nil), links: []string{"cmp", "inv-" + st.Final.Choice.SlotID},
			prompt: fmt.Sprintf("Chosen result: %s (reason: %s). Its files: %s. Ledger: %s. Literature: %s. Problem: %s.%s",
				st.Final.Choice.DraftPath, st.Final.Choice.Reason, filepath.Join(sw.Dir, "agents", "inv-"+st.Final.Choice.SlotID), sw.run.P.Ledger(), sw.run.P.LitDir(), sw.run.P.Problem(), rev),
			accept: func(a map[string]any, _ *Member) error {
				t, err := text(a, "manuscript")
				if err != nil {
					return err
				}
				_, err = sw.run.SubmitManuscript(t)
				return err
			}})
		if err != nil {
			return sw.fatal(err)
		}
		return nil
	}
	sw.setStage(fmt.Sprintf("Consolidation · final audit of v%d", m.Version))
	_, err := sw.spawn(ctx, job{role: "final_auditor", id: fmt.Sprintf("fa-v%d", m.Version), assignment: fmt.Sprintf("v%d", m.Version), purpose: "final audit", round: len(st.Rounds),
		ref: sw.model("final_auditor", "final_auditor", sw.vendorOf(sw.model("writer", "writer", "", nil)), nil), links: []string{fmt.Sprintf("wri-v%d", m.Version)},
		prompt: fmt.Sprintf("Manuscript: %s\nAccepted candidate: %s (files in %s)\nLedger: %s\nLiterature: %s",
			m.Path, st.Final.Choice.DraftPath, filepath.Join(sw.Dir, "agents", "inv-"+st.Final.Choice.SlotID), sw.run.P.Ledger(), sw.run.P.LitDir()),
		accept: func(a map[string]any, _ *Member) error {
			ph, err := sw.run.SubmitAudit(str(a, "verdict"), objections(a))
			if err == nil {
				if ph == "done" {
					sw.post("engine", "engine", fmt.Sprintf("Manuscript v%d passed its final audit. The inquiry is complete.", m.Version))
				} else {
					sw.post("engine", "engine", fmt.Sprintf("Manuscript v%d failed its final audit; back to the writer.", m.Version))
				}
			}
			return err
		}})
	if err != nil {
		return sw.fatal(err)
	}
	return nil
}
