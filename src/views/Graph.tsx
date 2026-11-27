import { useMemo } from "react";
import { roleName, roman, t } from "../i18n";
import type { Member, Snapshot } from "../types";
import { Empty } from "../ui";

// Columns follow the protocol from left to right; bands are rounds. Edges show who read or
// judged whose work (briefing → investigator, investigator → verifiers, round → auditor …).
const column: Record<string, number> = {
  orchestrator: 0, literature: 0, summarizer: 1, investigator: 2, solo_verifier: 3, cross_verifier: 4,
  auditor: 5, lemma_verifier: 5, advisor: 6, narrator: 6, comparator: 7, writer: 7, final_auditor: 7,
};
const colTitles = () => [t("roles_orchestrator") + " / " + t("literature"), t("roles_summarizer"), t("roles_investigator"), t("solo"), t("cross"), t("ledger"), t("roles_advisor"), t("manuscript")];

const labelWidth = (id: string) => Math.min(19, id.length) * 6.1;

const COL_W = 150, NODE_H = 34, BAND_PAD = 26, LEFT = 70, TOP = 46;

export function Graph({ snap, open }: { snap: Snapshot; open: (m: Member) => void }) {
  const ms = snap.swarm.members;
  const layout = useMemo(() => {
    const final = ms.some((m) => ["comparator", "writer", "final_auditor"].includes(m.role));
    const maxRound = Math.max(0, ...ms.map((m) => m.round));
    const band = (m: Member) => (["comparator", "writer", "final_auditor"].includes(m.role) ? maxRound + 1 : m.role === "orchestrator" || m.role === "literature" ? (m.round || 0) : m.round);
    const groups = new Map<string, Member[]>();
    for (const m of ms) {
      const k = band(m) + ":" + (column[m.role] ?? 0);
      const g = groups.get(k) ?? [];
      g.push(m);
      groups.set(k, g);
    }
    const bands = final ? maxRound + 2 : maxRound + 1;
    const heights: number[] = [];
    for (let b = 0; b < bands; b++) {
      let h = 1;
      for (let c = 0; c < 8; c++) h = Math.max(h, groups.get(b + ":" + c)?.length ?? 0);
      heights.push(h * NODE_H + BAND_PAD * 2);
    }
    // Rows line up across columns: a slot's summarizer, investigator and verifier share a row.
    const rank: Record<string, number> = { orchestrator: 0, literature: 1, auditor: 0, lemma_verifier: 1, comparator: 0, writer: 1, final_auditor: 2 };
    const key = (m: Member) => (rank[m.role] ?? 0) + "|" + (m.assignment || m.id).replace(/^r\d+-/, "") + "|" + m.id;
    for (const g of groups.values()) g.sort((a, b) => key(a).localeCompare(key(b)));
    const tops: number[] = [];
    heights.reduce((y, h, i) => { tops[i] = y; return y + h; }, TOP);
    const pos = new Map<string, { x: number; y: number; m: Member }>();
    for (const [k, g] of groups) {
      const [b, c] = k.split(":").map(Number) as [number, number];
      g.forEach((m, i) => pos.set(m.id, { x: LEFT + c * COL_W + 10, y: (tops[b] ?? TOP) + BAND_PAD + i * NODE_H + NODE_H / 2, m }));
    }
    const resolve = (id: string) => pos.get(id) ?? pos.get(id + "-b");
    const edges: { d: string; len: number; key: string; far: boolean }[] = [];
    for (const { x, y, m } of pos.values()) {
      for (const l of m.links ?? []) {
        const p = resolve(l);
        if (!p) continue;
        const x1 = p.x + 16 + labelWidth(p.m.id), y1 = p.y, x2 = x - 7, y2 = y;
        const mid = (x1 + x2) / 2;
        edges.push({ far: x - p.x > COL_W * 1.5, key: l + ">" + m.id, d: `M${x1},${y1} C${mid},${y1} ${mid},${y2} ${x2},${y2}`, len: Math.abs(x2 - x1) + Math.abs(y2 - y1) + 20 });
      }
    }
    const height = (tops[bands - 1] ?? TOP) + (heights[bands - 1] ?? 0) + 20;
    return { pos, edges, tops, heights, bands, final, height, maxRound };
  }, [ms]);

  if (ms.length === 0) return <Empty>{t("noMembers")}</Empty>;
  const width = LEFT + 8 * COL_W + 40;
  return (
    <div className="graph-wrap graph">
      <svg width={width} height={layout.height} role="img" aria-label={t("graph")}>
        {colTitles().map((c, i) => <text key={c} className="g-col" x={LEFT + i * COL_W + 4} y={26}>{c}</text>)}
        {Array.from({ length: layout.bands }, (_, b) => (
          <g key={b}>
            <line x1={20} x2={width - 20} y1={layout.tops[b]} y2={layout.tops[b]} stroke="var(--rule)" />
            <text className="g-row" x={24} y={(layout.tops[b] ?? 0) + 26}>{layout.final && b === layout.bands - 1 ? "∎" : b === 0 ? "·" : roman(b)}</text>
          </g>
        ))}
        {layout.edges.map((e) => <path key={e.key} className={"g-edge" + (e.far ? " far" : "")} d={e.d} style={{ ["--len" as string]: e.len }} />)}
        {[...layout.pos.values()].map(({ x, y, m }) => (
          <g key={m.id} className={"g-node " + m.status} transform={`translate(${x},${y})`} onClick={() => open(m)}>
            <title>{roleName(m.role)} — {m.id} — {m.ref}</title>
            <circle r={5.5} />
            <text x={11} y={4}>{m.id.length > 19 ? m.id.slice(0, 18) + "…" : m.id}</text>
          </g>
        ))}
      </svg>
    </div>
  );
}
