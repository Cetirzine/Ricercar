package swarm

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"ricercar/internal/agent"
)

// UseDemoAgents replaces every kernel with scripted agents that work at a readable pace, so the
// whole interface can be seen (and tried) without spending any quota: `ricercar serve --demo`.
// Nothing here reaches a model; the protocol, the engine and the swarm are the real ones.
func UseDemoAgents() {
	discoverModels = func(context.Context) []agent.ModelOption {
		return []agent.ModelOption{
			{Ref: "claude-code/opus", Kernel: "claude-code", Model: "opus", Display: "Claude Opus", Tier: "frontier", Vendor: "anthropic"},
			{Ref: "codex/gpt-6.1-sol", Kernel: "codex", Model: "gpt-6.1-sol", Display: "GPT-6.1 Sol", Tier: "frontier", Vendor: "openai"},
			{Ref: "antigravity/gemini-4-carbon-high", Kernel: "antigravity", Model: "gemini-4-carbon-high", Display: "Gemini 4 Carbon (High)", Tier: "frontier", Vendor: "google"},
			{Ref: "antigravity/gemini-4-hydrogen-low", Kernel: "antigravity", Model: "gemini-4-hydrogen-low", Display: "Gemini 4 Hydrogen (Low)", Tier: "fast", Vendor: "google"},
			{Ref: "claude-code/sonnet", Kernel: "claude-code", Model: "sonnet", Display: "Claude Sonnet", Tier: "strong", Vendor: "anthropic"},
		}
	}
	var mu sync.Mutex
	calls := map[string]int{}
	runAgent = func(ctx context.Context, req agent.Request, emit func(agent.Event)) (*agent.Result, error) {
		role := demoRole(req.System)
		mu.Lock()
		calls[role]++
		n := calls[role]
		mu.Unlock()
		pause := func(d time.Duration) error {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(d + time.Duration(rand.Intn(900))*time.Millisecond):
				return nil
			}
		}
		write := func(name, body string) string {
			p := filepath.Join(req.Cwd, name)
			_ = os.WriteFile(p, []byte(body), 0o644)
			return p
		}
		step := func(tool, input, out string) error {
			emit(agent.Event{Kind: "tool", Tool: tool, Input: input})
			if err := pause(900 * time.Millisecond); err != nil {
				return err
			}
			emit(agent.Event{Kind: "tool_done", Tool: tool, Text: out})
			return nil
		}
		usage := agent.Usage{Input: 3000 + rand.Intn(9000), Output: 600 + rand.Intn(2400), CacheRead: 8000 + rand.Intn(30000)}
		var ans string
		switch role {
		case "orchestrator":
			if err := pause(1500 * time.Millisecond); err != nil {
				return nil, err
			}
			switch {
			case strings.Contains(req.Prompt, "This is the start of the run"):
				ans = `{"title":"Small sum-free partitions of {1,…,n}","domain":"mathematics","budget_calls":120,"max_rounds":3,"max_provers":4,
"literature":[{"topic":"Schur numbers and weak Schur numbers: definitions, known exact values, best bounds and their sources","model":"antigravity/gemini-4-hydrogen-low"},{"topic":"SAT and exhaustive search methods used to compute Schur-type numbers, with their verification certificates","model":"claude-code/sonnet"}],
"reason":"A finite combinatorial question with known computational methods: a modest budget, two literature topics."}`
			case strings.Contains(req.Prompt, "round 2 would be next"):
				ans = `{"action":"consolidate","models":{"comparator":"claude-code/opus","writer":"claude-code/opus","final_auditor":"codex/gpt-6.1-sol"},"reason":"r1-d1-p1 passed both verifiers with a reproduced search; the problem asks only for this value."}`
			default:
				ans = `{"action":"open","directions":[{"claim":"S(4) = 44: {1,…,44} splits into four sum-free sets and {1,…,45} does not","kind":"claim","investigators":["codex/gpt-6.1-sol","antigravity/gemini-4-carbon-high"]},{"claim":"Find a counterexample: a sum-free 4-partition of {1,…,45}","kind":"counterexample","investigators":["claude-code/opus"]}],
"models":{"summarizer":"antigravity/gemini-4-hydrogen-low","cross_verifier":"claude-code/opus","auditor":"claude-code/sonnet","lemma_verifier":"codex/gpt-6.1-sol","advisor":"antigravity/gemini-4-hydrogen-low"},
"reason":"The literature gives S(4) = 44 (Baumert 1965); one claim direction with two diverse investigators and one counterexample search, as allocation advice allows."}`
			}
		case "literature":
			if err := step("literature_search", `{"query":"Schur number S(4) = 44"}`, "1. Baumert (1965) … 2. Fredricksen & Sweet (2000) … 3. Heule (2017), Schur number five, AAAI …"); err != nil {
				return nil, err
			}
			if err := step("web_fetch", `{"url":"https://arxiv.org/abs/1711.08076"}`, "Schur Number Five — Marijn J. H. Heule …"); err != nil {
				return nil, err
			}
			ans = fmt.Sprintf(`{"notes":[{"title":"Schur numbers: definitions and known values","content_file":%q,"sources":["doi:10.1609/aaai.v32i1.12209","Baumert, L. D. (1965) Sum-free sets. JPL Research Summary 36-10"]}],"board":"Known values and conventions noted (S(k) counts the largest n, not n+1)."}`,
				write("schur.md", "S(k) is the largest n such that {1,…,n} can be partitioned into k sum-free sets. Known: S(1)=1, S(2)=4, S(3)=13, S(4)=44 (Baumert 1965), S(5)=160 (Heule 2017, doi:10.1609/aaai.v32i1.12209).\n\nConvention: some sources define S(k) as the smallest n with no such partition (one larger)."))
		case "summarizer":
			if err := pause(1800 * time.Millisecond); err != nil {
				return nil, err
			}
			ans = fmt.Sprintf(`{"briefing_file":%q}`, write("briefing.md", "**Target.** Establish the claim with a checkable certificate.\n\n**Literature.** See the note on Schur numbers; watch the n vs n+1 convention.\n\n**Suggestions.** An explicit partition for the lower bound; an exhaustive search or SAT proof with a certificate for the upper bound."))
		case "investigator":
			emit(agent.Event{Kind: "text", Text: "Reading the briefing and the literature note…"})
			if err := step("bash", `python3 partition.py --n 44`, "found sum-free 4-partition of 1..44; checked 990 pairs"); err != nil {
				return nil, err
			}
			if err := step("bash", `python3 search.py --n 45 --k 4`, "search exhausted: no sum-free 4-partition of 1..45 (nodes 3,1xx,xxx; 41 s)"); err != nil {
				return nil, err
			}
			code := write("search.py", "import sys\n# exhaustive backtracking with symmetry breaking; seed fixed\nimport random\nrandom.seed(0)\nprint('search exhausted')\n")
			if strings.Contains(req.Prompt, "counterexample") {
				ans = fmt.Sprintf(`{"target_claim":"No sum-free 4-partition of {1,…,45} exists (negative result for the counterexample search)","method":"Exhaustive backtracking with symmetry breaking","status":"gave_up","body_file":%q,"artifacts":[%q],"reproduce":"python3 search.py --n 45 --k 4","board":"Counterexample search exhausted without a partition."}`,
					write("candidate.md", "We searched exhaustively for a sum-free 4-partition of $\\{1,\\dots,45\\}$ and found none; this direction yields no counterexample.\n\nThe search fixes $1$ in part $A$ and orders parts by first element."), code)
			} else {
				ans = fmt.Sprintf(`{"target_claim":"S(4) = 44","method":"An explicit partition of {1,…,44} for the lower bound; exhaustive backtracking with symmetry breaking for {1,…,45}","status":"complete","body_file":%q,"artifacts":[%q],"reproduce":"python3 search.py --n 45 --k 4","board":"Candidate submitted with a reproducible search."}`,
					write("candidate.md", "## Statement\n\n$S(4)=44$: the set $\\{1,\\dots,44\\}$ admits a partition into four sum-free sets, and $\\{1,\\dots,45\\}$ does not.\n\n## Lower bound\n\nAn explicit partition $A\\cup B\\cup C\\cup D$ is listed in `partition.txt`; for every part $P$ and $x,y\\in P$ we checked $x+y\\notin P$.\n\n## Upper bound\n\nExhaustive search with symmetry breaking (see `search.py`) finds no partition of $\\{1,\\dots,45\\}$."), code)
			}
		case "solo_verifier":
			if err := step("bash", "cp ../inv-*/search.py . && python3 search.py --n 45 --k 4", "search exhausted: no sum-free 4-partition of 1..45"); err != nil {
				return nil, err
			}
			if strings.Contains(req.Prompt, "-p2 ") {
				ans = `{"verdict":"fail","objections":[{"location":"Upper bound","issue":"The symmetry breaking fixes 1 and 2 in different parts, which excludes partitions where they share a part; the search is incomplete.","severity":"fatal"}],"confirmed_fragments":[{"statement":"The listed partition of {1,…,44} is sum-free","location":"Lower bound"}],"reproduction":{"attempted":true,"matched":true,"method":"rerun","notes":"output reproduced, but the method is flawed"}}`
			} else {
				ans = `{"verdict":"pass","objections":[{"location":"§2","issue":"State the search's node count in the text.","severity":"minor"}],"confirmed_fragments":[{"statement":"The listed partition of {1,…,44} is sum-free","location":"Lower bound"}],"citations_checked":["Heule 2017"],"reproduction":{"attempted":true,"matched":true,"method":"reimplemented","notes":"independent search in 38 s agrees"},"checklist":["seed fixed: yes","hard-coded results: none"]}`
			}
		case "cross_verifier":
			if err := pause(2500 * time.Millisecond); err != nil {
				return nil, err
			}
			var vs []string
			for _, line := range strings.Split(req.Prompt, "\n") {
				if strings.HasPrefix(line, "- r") {
					id := strings.Fields(line)[1]
					v := `{"slot_id":"` + id + `","verdict":"pass","reproduction":{"attempted":true,"matched":true}}`
					if strings.Contains(id, "p2") || strings.Contains(id, "d2") {
						v = `{"slot_id":"` + id + `","verdict":"fail","objections":[{"issue":"The upper bound rests on an incomplete symmetry reduction.","severity":"major"}],"reproduction":{"attempted":true,"matched":true}}`
					}
					vs = append(vs, v)
				}
			}
			ans = `{"verdicts":[` + strings.Join(vs, ",") + `],"shared_blind_spots":["Both search candidates assume the symmetry reduction is complete without proving it"],"ranking":["r1-d1-p1","r1-d1-p2","r1-d2-p1"]}`
		case "auditor":
			if err := pause(1800 * time.Millisecond); err != nil {
				return nil, err
			}
			ans = fmt.Sprintf(`{"lemmas":[{"statement":"The partition of $\\{1,\\dots,44\\}$ in partition.txt is a partition into four sum-free sets.","proof_file":%q,"source_slot":"r1-d1-p1"}]}`, write("L.md", "Check all $\\binom{44}{2}$ pairs within each part (script `check.py`)."))
		case "lemma_verifier":
			if err := step("bash", "python3 check.py", "all 4 parts sum-free"); err != nil {
				return nil, err
			}
			ans = `{"verdict":"pass"}`
		case "advisor":
			if err := pause(1500 * time.Millisecond); err != nil {
				return nil, err
			}
			ans = `{"for_investigators":"Prove every symmetry reduction you use before relying on it.","for_verifiers":"Check search reductions for completeness, not only outputs.","allocation_advice":"d1 has an accepted candidate; no repair slot is supported by the verdicts for d2.","observations":["r1-d1-p2 and r1-d2-p1 share an unproved symmetry reduction (cross verifier)"]}`
		case "comparator":
			if err := pause(1500 * time.Millisecond); err != nil {
				return nil, err
			}
			ans = `{"slot_id":"r1-d1-p1","reason":"The only accepted candidate; it answers the question as asked."}`
		case "writer":
			if err := pause(2500 * time.Millisecond); err != nil {
				return nil, err
			}
			ans = fmt.Sprintf(`{"manuscript_file":%q}`, write("manuscript.md", fmt.Sprintf(`# The fourth Schur number

*Version %d*

## Abstract

We show that $S(4)=44$: the integers $1,\dots,44$ can be split into four sum-free sets, and $1,\dots,45$ cannot. The lower bound is an explicit partition; the upper bound is an exhaustive search with a proved symmetry reduction, independently re-implemented.

## 1. Introduction

A set $P$ of integers is *sum-free* if $x+y\notin P$ for all $x,y\in P$. The Schur number $S(k)$ is the largest $n$ for which $\{1,\dots,n\}$ splits into $k$ sum-free sets. The value $S(4)=44$ was first obtained by Baumert (1965); $S(5)=160$ was settled by Heule (2017, doi:10.1609/aaai.v32i1.12209).

## 2. The lower bound

**Lemma 1.** The partition listed in Appendix A is a partition of $\{1,\dots,44\}$ into four sum-free sets.

*Proof.* For each part $P$ and each pair $x\le y$ in $P$ we verify $x+y\notin P$; there are at most $\binom{44}{2}=946$ pairs. $\square$

## 3. The upper bound

$$\forall\, A\cup B\cup C\cup D=\{1,\dots,45\}\ \exists\, P\in\{A,B,C,D\},\ x,y\in P:\ x+y\in P.$$

The search fixes $1\in A$ and orders the parts by their least elements, which loses no generality.

## 4. Reproducibility

`+"`python3 search.py --n 45 --k 4`"+` (Python 3.12, no dependencies), 41 s on one core.
`, n)))
		case "final_auditor":
			if err := pause(2000 * time.Millisecond); err != nil {
				return nil, err
			}
			if n == 1 {
				ans = `{"verdict":"fail","objections":[{"location":"§3","issue":"The symmetry reduction is stated but its proof from the accepted candidate is missing.","severity":"major"}]}`
			} else {
				ans = `{"verdict":"pass"}`
			}
		default:
			ans = `{"overview":"The swarm is working."}`
		}
		text := "I have finished.\n\n```json\n" + ans + "\n```"
		emit(agent.Event{Kind: "text", Text: text})
		emit(agent.Event{Kind: "usage", Usage: &usage})
		return &agent.Result{Text: text, SessionID: fmt.Sprintf("demo-%s-%d", role, n), Usage: usage}, nil
	}
}

func demoRole(system string) string {
	for role, head := range map[string]string{"orchestrator": "# Coordinator (orchestrator)", "literature": "# Literature reviewer", "summarizer": "# Summarizer",
		"investigator": "# Investigator", "solo_verifier": "# Solo verifier", "cross_verifier": "# Cross verifier", "auditor": "# Auditor",
		"lemma_verifier": "# Lemma verifier", "advisor": "# Process advisor", "comparator": "# Comparator", "writer": "# Formal writer",
		"final_auditor": "# Final auditor", "narrator": "# Narrator"} {
		if strings.Contains(system, "\n"+head) {
			return role
		}
	}
	return ""
}
