package swarm

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Features after ZCode 4.0: idle-time starts, live concurrency, keep-awake, and a shareable
// report of a run.

// SetConcurrency changes how many agents a run uses at once, while it works.
func (h *Hub) SetConcurrency(dir string, n int) error {
	sw, err := h.Get(dir)
	if err != nil {
		return err
	}
	if n < 1 || n > 32 {
		return fmt.Errorf("concurrency must be between 1 and 32")
	}
	sw.mu.Lock()
	sw.Concurrency = n
	if sw.lim != nil {
		sw.lim.set(n)
	}
	sw.saveLocked()
	sw.mu.Unlock()
	sw.emitSwarm()
	sw.post("coordinator", "decision", fmt.Sprintf("Concurrency set to %d agent(s) at once.", n))
	return nil
}

// Schedule sets (or, with an empty time, clears) an idle-time start for a run that is not working.
func (h *Hub) Schedule(dir, at string) error {
	sw, err := h.Get(dir)
	if err != nil {
		return err
	}
	sw.mu.Lock()
	defer sw.mu.Unlock()
	if sw.cancel != nil {
		return fmt.Errorf("the run is already working")
	}
	if at == "" {
		sw.StartAt = ""
		if sw.Status == "scheduled" {
			sw.Status = "idle"
		}
		sw.saveLocked()
		return nil
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return fmt.Errorf("the start time must be RFC 3339")
	}
	sw.StartAt, sw.Status = t.UTC().Format(time.RFC3339), "scheduled"
	sw.saveLocked()
	return nil
}

// RunScheduler starts scheduled runs when their time comes. Call it once.
func (h *Hub) RunScheduler() {
	go func() {
		for range time.Tick(20 * time.Second) {
			for _, c := range h.List() {
				sw, err := h.Get(c.Dir)
				if err != nil {
					continue
				}
				sw.mu.Lock()
				due := sw.Status == "scheduled" && sw.StartAt != "" && sw.cancel == nil
				if due {
					t, err := time.Parse(time.RFC3339, sw.StartAt)
					due = err == nil && !time.Now().Before(t)
				}
				if due {
					sw.StartAt = ""
				}
				sw.mu.Unlock()
				if due {
					sw.post("coordinator", "decision", "Scheduled start reached.")
					_ = h.Start(c.Dir)
				}
			}
		}
	}()
}

// awakeCheck holds the computer awake while any swarm works, and lets it sleep after.
func (h *Hub) awakeCheck() {
	if h.KeepAwake == nil {
		return
	}
	h.mu.Lock()
	busy := false
	for _, sw := range h.swarms {
		sw.mu.Lock()
		if sw.cancel != nil {
			busy = true
		}
		sw.mu.Unlock()
	}
	switch {
	case busy && h.awake == nil:
		h.awake = h.KeepAwake("Ricercar swarm at work")
	case !busy && h.awake != nil:
		h.awake()
		h.awake = nil
	}
	h.mu.Unlock()
}

// Export writes a self-contained report of the run (report.md in the run directory): the
// question, the overview, the result, the ledger, every attempt with its verdicts, the board, and
// a provenance appendix with the chain's head hash.
func (h *Hub) Export(dir string) (string, error) {
	snap, err := h.Snapshot(dir)
	if err != nil {
		return "", err
	}
	sw, st, led := snap.Swarm, snap.Engine.State, snap.Engine.Ledger
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n_Ricercar report · %s · phase %s_\n\n", st.Title, time.Now().Format("2006-01-02 15:04"), st.Phase)
	run, _ := h.Get(dir)
	fmt.Fprintf(&b, "## Question\n\n%s\n\n## Overview\n\n%s\n\n", run.run.Problem(), sw.Overview)
	if m, err := os.ReadFile(filepath.Join(dir, "final", "manuscript.md")); err == nil {
		audit := "not audited"
		if n := len(st.Final.Audits); n > 0 {
			audit = fmt.Sprintf("final audit of v%d: %s", st.Final.Audits[n-1].Version, st.Final.Audits[n-1].Verdict)
		}
		fmt.Fprintf(&b, "## Result (%s)\n\n%s\n\n", audit, string(m))
	}
	b.WriteString("## Ledger\n\n")
	for _, l := range led.Lemmas {
		fmt.Fprintf(&b, "- **%s** (%s, round %d): %s\n", l.ID, l.Status, l.Round, l.Statement)
	}
	for _, x := range led.Excluded {
		fmt.Fprintf(&b, "- ~~%s~~ — excluded (%s): %s\n", x.Claim, x.Evidence, x.Reason)
	}
	b.WriteString("\n## Attempts\n\n| Round | Slot | Outcome | Solo | Cross | Investigator | Method |\n|---|---|---|---|---|---|---|\n")
	for _, e := range snap.Engine.Record {
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", roman(e.Round), e.Slot, e.Outcome, e.Solo, e.Cross, e.ProverModel, strings.ReplaceAll(truncate(e.Method, 160), "|", "/"))
	}
	if len(sw.Contested) > 0 {
		b.WriteString("\n## Contested\n\n")
		for _, c := range sw.Contested {
			fmt.Fprintf(&b, "- %s: solo %s, cross %s. %s\n", c.Slot, c.Solo, c.Cross, c.Reason)
		}
	}
	b.WriteString("\n## Board\n\n")
	for _, p := range sw.Board {
		fmt.Fprintf(&b, "- %s **%s**: %s\n", p.At[:min(16, len(p.At))], p.From, strings.ReplaceAll(p.Text, "\n", " "))
	}
	byModel := map[string][3]int{}
	for _, m := range sw.Members {
		u := byModel[m.Ref]
		u[0] += m.Usage.Input + m.Usage.CacheRead
		u[1] += m.Usage.Output
		u[2] += m.Usage.CacheRead
		byModel[m.Ref] = u
	}
	var refs []string
	for r := range byModel {
		refs = append(refs, r)
	}
	sort.Strings(refs)
	b.WriteString("\n## Provenance\n\n| Model | Input tokens | Output tokens | Cache hits |\n|---|---|---|---|\n")
	for _, r := range refs {
		u := byModel[r]
		hit := 0.0
		if u[0] > 0 {
			hit = 100 * float64(u[2]) / float64(u[0])
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %.0f%% |\n", r, u[0], u[1], hit)
	}
	fmt.Fprintf(&b, "\nEvery agent step is in `provenance.jsonl`, a hash chain of %d entries (intact: %v). Files: `%s`.\n", snap.Chain["entries"], snap.Chain["broken"] == 0, dir)
	p := filepath.Join(dir, "report.md")
	return p, os.WriteFile(p, []byte(b.String()), 0o644)
}
