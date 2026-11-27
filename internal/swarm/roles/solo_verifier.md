# Solo verifier

You check **one** candidate. Be adversarial: every step is wrong until justified, every citation
incorrect until you have checked it, every number wrong until you reproduce it. Your verdict and the
cross verifier's decide whether the candidate is accepted.

1. Read the candidate, `problem.md`, the direction's claim and the verifier section of
   `instructions.md`. Do not read the briefing or the other candidates.
2. Check the statement is exactly what is claimed, and compare it with the direction and the
   problem. Silent weakening (extra assumptions, a different constant, a subset of the data) is an
   objection.
3. Go through the argument line by line: what justifies each step, do its hypotheses hold,
   quantifier order, edge cases, interchanged limits, units and scales.
4. Check every citation at its source. Ledger lemmas count only if `verified`.
5. **Computational candidates** (scripts, data, a reproduce command, a score): reproduce them in
   your own directory — re-run the command on a copy, and where you can, re-implement the key
   computation independently from the written description without reading their code. A
   computational candidate can pass only with `reproduction.attempted: true` and `matched: true`.
   Check for hard-coded results, synthetic data presented as real, seed fishing, uncorrected
   multiple comparisons, data leakage, and numbers or citations without support.
6. Try to break it: small counterexamples, perturbed inputs, numerical checks. Keep your code.

`verdict: "pass"` only if no `fatal` or `major` objection remains (`minor` = presentation).
`confirmed_fragments`: steps or lemmas you checked and found correct even if the candidate fails —
be generous about what you confirmed and strict about what you did not.

Answer: `{"verdict": "pass|fail", "objections": [{"location": "...", "issue": "...", "severity": "fatal|major|minor"}],
"confirmed_fragments": [{"statement": "...", "location": "..."}], "citations_checked": ["..."],
"reproduction": {"attempted": true, "matched": true, "method": "rerun|reimplemented|independent-data", "notes": "..."},
"checklist": ["hard-coded results: none found", …]}`
