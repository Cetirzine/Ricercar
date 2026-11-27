import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { api } from "../api";
import { ago, clock, compact, duration, roleName, roman, t } from "../i18n";
import type { Member, Snapshot } from "../types";
import { Dot, Empty, Markdown, Ref, Segno } from "../ui";
import { Graph } from "./Graph";

type Tab = "overview" | "board" | "members" | "graph" | "ledger" | "record" | "manuscript" | "files";

export function RunView({ snap, onError, toast }: { snap: Snapshot; onError: (e: unknown) => void; toast: (s: string) => void }) {
  const [tab, setTab] = useState<Tab>("overview");
  const [member, setMember] = useState<Member | null>(null);
  const sw = snap.swarm, st = snap.engine.state;
  useEffect(() => { setTab("overview"); setMember(null); }, [sw.dir]);
  // Keep an open member drawer live.
  const liveMember = member ? sw.members.find((m) => m.id === member.id) ?? member : null;

  const working = ["running"].includes(sw.status);
  const canResume = ["idle", "paused", "interrupted", "failed", "needs_you", "scheduled"].includes(sw.status) && st.phase !== "done" && st.phase !== "stopped";

  const act = async (f: () => Promise<unknown>, done?: string) => {
    try { await f(); if (done) toast(done); } catch (e) { onError(e); }
  };

  const tabs: [Tab, string, number?][] = [
    ["overview", t("overview")],
    ["board", t("board"), sw.board.length],
    ["members", t("members"), sw.members.length],
    ["graph", t("graph")],
    ["ledger", t("ledger"), snap.engine.ledger.lemmas.filter((l) => l.status === "verified").length],
    ["record", t("record"), snap.engine.record.length],
    ["manuscript", t("manuscript")],
    ["files", t("files")],
  ];

  return (
    <div className="page">
      <header className="run-head">
        <div>
          <h1 className="run-title-big">{sw.title || st.title}</h1>
          <div className="run-stage"><Dot status={sw.status} /> <span>{t(sw.status)}</span>{sw.stage && <span>— {sw.stage}</span>}</div>
        </div>
        <div className="actions">
          {working && <button className="btn" onClick={() => act(() => api.pause(sw.dir))}>{t("pause")}</button>}
          {canResume && <button className="btn primary" onClick={() => act(() => api.start(sw.dir))}>{t("resume")}</button>}
          <button className="btn" onClick={() => act(async () => { const p = await api.export(sw.dir); toast(t("exported") + ": " + p); })}>{t("exportReport")}</button>
          {st.phase !== "done" && st.phase !== "stopped" && (
            <button className="btn danger" onClick={() => { if (confirm(t("stopConfirm"))) void act(() => api.stop(sw.dir, "")); }}>{t("stopRun")}</button>
          )}
        </div>
      </header>

      <PhaseTrack snap={snap} />

      <Tabs tabs={tabs} value={tab} onChange={setTab} />

      <div className="view" key={tab}>
        {tab === "overview" && <Overview snap={snap} open={setMember} onConcurrency={(n) => act(() => api.setConcurrency(sw.dir, n))} />}
        {tab === "board" && <Board snap={snap} onError={onError} />}
        {tab === "members" && <Members snap={snap} open={setMember} />}
        {tab === "graph" && <Graph snap={snap} open={setMember} />}
        {tab === "ledger" && <Ledger snap={snap} />}
        {tab === "record" && <RecordView snap={snap} />}
        {tab === "manuscript" && <Manuscript snap={snap} onError={onError} />}
        {tab === "files" && <Files snap={snap} onError={onError} />}
      </div>
      {liveMember && <MemberDrawer m={liveMember} snap={snap} close={() => setMember(null)} />}
    </div>
  );
}

function Tabs({ tabs, value, onChange }: { tabs: [Tab, string, number?][]; value: Tab; onChange: (t: Tab) => void }) {
  const ref = useRef<HTMLDivElement>(null);
  const [ink, setInk] = useState({ left: 0, width: 0 });
  useLayoutEffect(() => {
    const el = ref.current?.querySelector<HTMLElement>(`[data-tab="${value}"]`);
    if (el) setInk({ left: el.offsetLeft, width: el.offsetWidth });
  }, [value, tabs.map((x) => x[2]).join()]);
  return (
    <div className="tabs" role="tablist" ref={ref}>
      {tabs.map(([id, label, n]) => (
        <button key={id} data-tab={id} role="tab" aria-selected={value === id} className="tab" onClick={() => onChange(id)}>
          {label}{n ? <span className="count">{n}</span> : null}
        </button>
      ))}
      <span className="tab-ink" style={{ left: ink.left, width: ink.width }} />
    </div>
  );
}

/** The phases as measures of a staff: literature, rounds, consolidation. Rounds are noteheads under
 * boxed rehearsal marks; the played part of the staff is inked; a finished inquiry ends on a final
 * double barline. */
function PhaseTrack({ snap }: { snap: Snapshot }) {
  const st = snap.engine.state;
  const [a, b] = [0.26, 0.76]; // barlines: end of literature, end of rounds
  const slots = Math.max(st.config.max_rounds, st.rounds.length, 1);
  const roundX = (n: number) => a + ((b - a) * (n - 0.5)) / slots;
  const done = st.phase === "done";
  let played = 0;
  if (st.phase === "literature") played = a * 0.55;
  else if (st.phase === "rounds" || (st.phase === "stopped" && !st.final.manuscript)) played = st.rounds.length ? roundX(st.rounds.length) + 0.02 : a;
  else if (st.phase === "consolidation" || st.phase === "stopped") played = b + (1 - b) * 0.5;
  else if (done) played = 1;
  const ys = [4, 12, 20, 28, 36];
  const label = (x: number) => ({ left: `${x * 100}%` });
  return (
    <div className="staff" aria-label={t(st.phase === "done" ? "done" : st.phase)}>
      <div style={{ position: "relative", height: 22 }}>
        <span className="staff-segno" style={{ left: `calc(${a * 100}% + 16px)` }} title="𝄋"><Segno /></span>
        {st.rounds.map((r) => (
          <span key={r.n} className="numeral" style={{ position: "absolute", bottom: 4, transform: "translateX(-50%)", ...label(roundX(r.n)) }}>{roman(r.n)}</span>
        ))}
      </div>
      <div style={{ position: "relative" }}>
        <svg viewBox="0 0 1000 40" preserveAspectRatio="none" style={{ height: 40 }} key={snap.swarm.dir + st.phase + st.rounds.length}>
          {ys.map((y) => <line key={"h" + y} className="line" x1="0" x2="1000" y1={y} y2={y} vectorEffect="non-scaling-stroke" />)}
          {played > 0 && ys.map((y, i) => (
            <line key={"p" + y} className="line played" x1="0" x2={played * 1000} y1={y} y2={y} vectorEffect="non-scaling-stroke"
              pathLength={2400} style={{ animationDelay: `${i * 70}ms` }} />
          ))}
          <line className="bar" x1="0.5" x2="0.5" y1="4" y2="36" vectorEffect="non-scaling-stroke" />
          {[a, b].map((x) => <line key={x} className={"bar" + (played >= x ? "" : " future")} x1={x * 1000} x2={x * 1000} y1="4" y2="36" vectorEffect="non-scaling-stroke" />)}
          {done ? (
            <>
              <line className="bar" x1="992" x2="992" y1="4" y2="36" vectorEffect="non-scaling-stroke" />
              <line className="final" x1="998.5" x2="998.5" y1="4" y2="36" vectorEffect="non-scaling-stroke" />
            </>
          ) : <line className="bar future" x1="999.5" x2="999.5" y1="4" y2="36" vectorEffect="non-scaling-stroke" />}
        </svg>
        {st.rounds.map((r) => {
          const open = r.status === "open";
          const accepted = r.accepted.length > 0;
          return (
            <span key={r.n} title={`${roman(r.n)}: ${r.accepted.length}/${r.slots.length}`} style={{
              position: "absolute", top: accepted ? 8 - 4.5 : 16 - 4.5, ...label(roundX(r.n)), transform: "translateX(-50%) rotate(-20deg)",
              width: 12, height: 9, borderRadius: "50%",
              background: open ? "var(--blue)" : accepted ? "var(--ink)" : "transparent",
              boxShadow: open || accepted ? "none" : "inset 0 0 0 1.2px var(--ink)",
              animation: open ? "breathe 3.2s ease-in-out infinite" : undefined,
            }} />
          );
        })}
      </div>
      <div className="staff-labels" style={{ gridTemplateColumns: `${a * 100}% ${(b - a) * 100}% 1fr` }}>
        <span className={st.phase !== "literature" ? "reached" : ""} style={{ paddingLeft: 2 }}>{t("literature")}</span>
        <span className={st.rounds.length ? "reached" : ""} style={{ paddingLeft: 10 }}>{t("rounds")}</span>
        <span className={st.phase === "consolidation" || done ? "reached" : ""} style={{ paddingLeft: 10 }}>{done ? t("done") : t("consolidation")}</span>
      </div>
    </div>
  );
}

function slotState(snap: Snapshot, roundN: number, id: string): "accepted" | "rejected" | "pending" {
  const r = snap.engine.state.rounds.find((x) => x.n === roundN);
  if (r?.accepted.includes(id)) return "accepted";
  const rec = snap.engine.record.find((e) => e.slot === id);
  if (rec) return rec.outcome === "accepted" ? "accepted" : "rejected";
  return "pending";
}

function Overview({ snap, open, onConcurrency }: { snap: Snapshot; open: (m: Member) => void; onConcurrency: (n: number) => void }) {
  const sw = snap.swarm, st = snap.engine.state;
  const live = sw.members.filter((m) => m.status === "running");
  const used = st.calls_used, total = st.config.budget_calls;
  const tokens = sw.members.reduce((a, m) => a + m.usage.input + m.usage.output + m.usage.cache_read, 0);
  const cached = sw.members.reduce((a, m) => a + m.usage.cache_read, 0);
  const inTok = sw.members.reduce((a, m) => a + m.usage.input + m.usage.cache_read, 0);
  const [conc, setConc] = useState(sw.concurrency || 4);
  useEffect(() => setConc(sw.concurrency || 4), [sw.concurrency]);
  return (
    <div className="ov">
      <div>
        {sw.error && <div className="notice">{sw.error}</div>}
        {sw.status === "scheduled" && sw.start_at && <div className="notice brass">{t("scheduled")}: {new Date(sw.start_at).toLocaleString()}</div>}
        {sw.contested.length > 0 && (
          <div className="notice brass">{t("contested")}: {sw.contested.map((c) => `${c.slot} (${t("solo")} ${t(c.solo === "pass" ? "passWord" : "failWord")}, ${t("cross")} ${t(c.cross === "pass" ? "passWord" : "failWord")})`).join("; ")}</div>
        )}
        <p className="narrative">{sw.overview_by === "narrator" && sw.overview ? sw.overview : summary(snap)}</p>
        {st.phase !== "done" && st.phase !== "stopped" && <div className="next">{t("next")}: {snap.engine.next}</div>}
        <h3 className="section-title">{t("rounds")}</h3>
        {st.rounds.length === 0 ? <Empty>{t("noRecord")}</Empty> : (
          <ol className="chronicle">
            {st.rounds.map((r) => (
              <li key={r.n}>
                <span className="numeral">{roman(r.n)}</span>
                <div>
                  <div className="serif">{r.directions.map((d) => st.directions.find((x) => x.id === d)?.claim ?? d).join(" / ")}</div>
                  {r.note && <div className="small muted italic serif">{r.note}</div>}
                  <div className="slots">
                    {r.slots.map((s) => {
                      const state = s.abandoned ? "rejected" : slotState(snap, r.n, s.id);
                      return <span key={s.id} className={"slot-chip " + state} title={s.target_claim ?? s.abandoned ?? ""}>{s.id.replace(/^r\d+-/, "")}</span>;
                    })}
                  </div>
                </div>
              </li>
            ))}
          </ol>
        )}
        {st.directions.length > 0 && (
          <>
            <h3 className="section-title" style={{ marginTop: 36 }}>{t("directions")}</h3>
            <table className="table">
              <thead><tr><th>{t("directions")}</th><th>{t("strength")}</th></tr></thead>
              <tbody>
                {st.directions.map((d) => (
                  <tr key={d.id}>
                    <td><b>{d.id}</b> <span className="muted italic serif">{d.kind} · {d.status}</span><div className="serif">{d.claim}</div></td>
                    <td className="num">{((snap.engine.strengths[d.id] ?? 0) * 100).toFixed(0)}%</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </>
        )}
      </div>
      <aside className="facts">
        <div className="fact">
          <h4>{t("budget")}</h4>
          <div className="big-num">{used} <span className="muted small">/ {total}</span></div>
          <div className="gauge"><span style={{ width: `${Math.min(100, (100 * used) / Math.max(1, total))}%` }} /></div>
          <div className="small muted">{t("rounds")} {st.rounds.length} / {st.config.max_rounds} — {t(st.config.priority)}</div>
        </div>
        <div className="fact">
          <h4>{t("running")}</h4>
          {live.length === 0 ? <div className="small muted">{t("idle")}</div> : (
            <ul className="live">
              {live.map((m) => (
                <li key={m.id} onClick={() => open(m)} style={{ cursor: "pointer" }}>
                  <Dot status="running" />
                  <div><span className="who">{roleName(m.role)}</span> <span className="muted small">{m.assignment}</span><div><Ref value={m.ref} /></div></div>
                </li>
              ))}
            </ul>
          )}
          <label className="field row" style={{ marginTop: 14 }}>
            <span className="small muted">{t("concurrency")}</span>
            <input type="range" min={1} max={12} value={conc} onChange={(e) => setConc(Number(e.target.value))} onMouseUp={() => onConcurrency(conc)} onKeyUp={() => onConcurrency(conc)} style={{ flex: 1, accentColor: "var(--brass)" }} />
            <span className="small" style={{ fontVariantNumeric: "tabular-nums", width: 18 }}>{conc}</span>
          </label>
        </div>
        <div className="fact">
          <h4>{t("usage")}</h4>
          <div className="big-num">{compact(tokens)}</div>
          <div className="small muted">{t("tokens")} — {t("cacheHits")} {inTok ? Math.round((100 * cached) / inTok) : 0}%</div>
        </div>
        <div className="fact">
          <h4>{t("chain")}</h4>
          <div className="small">{snap.chain.entries} — <span className={snap.chain.broken ? "status-word rejected" : "status-word verified"}>{snap.chain.broken ? t("broken") : t("intact")}</span></div>
          <div className="small muted" style={{ marginTop: 6 }}>{t("coordinator")}: <Ref value={sw.coordinator || "—"} /></div>
        </div>
      </aside>
    </div>
  );
}

/** The overview in the reader's language, from the engine's facts. */
function summary(snap: Snapshot): string {
  const st = snap.engine.state;
  const accepted = st.rounds.reduce((a, r) => a + r.accepted.length, 0);
  const verified = snap.engine.ledger.lemmas.filter((l) => l.status === "verified").length;
  const zh = t("done") === "完成";
  const phase: Record<string, [string, string]> = {
    literature: ["The swarm is surveying the literature", "蜂群正在检索文献"],
    rounds: ["The swarm is investigating", "蜂群正在研究"],
    consolidation: ["The verified result is being written up and audited", "正在把通过验证的结果写成文稿并终审"],
    done: ["Complete: the manuscript passed its final audit", "已完成：文稿通过了终审"],
    stopped: ["Stopped", "已停止"],
  };
  const p = (phase[st.phase] ?? ["", ""])[zh ? 1 : 0];
  if (zh) return `${p}。已进行 ${st.rounds.length} 轮，探索 ${st.directions.length} 个方向；${accepted} 个候选通过了两位验证者，台账中有 ${verified} 条已验证引理。`;
  const pl = (n: number, w: string) => `${n} ${w}${n === 1 ? "" : "s"}`;
  return `${p}. ${pl(st.rounds.length, "round")} so far across ${pl(st.directions.length, "direction")}; ${pl(accepted, "candidate")} passed both verifiers, and the ledger holds ${pl(verified, "verified lemma")}.`;
}

function fromName(f: string) {
  if (f === "you") return t("you");
  if (f === "engine") return t("engine");
  if (f === "coordinator") return t("coordinator");
  return f;
}

function Board({ snap, onError }: { snap: Snapshot; onError: (e: unknown) => void }) {
  const [text, setText] = useState("");
  const end = useRef<HTMLDivElement>(null);
  const posts = snap.swarm.board;
  useEffect(() => { end.current?.scrollIntoView({ block: "end", behavior: "smooth" }); }, [posts.length]);
  const send = async () => {
    if (!text.trim()) return;
    try { await api.post(snap.swarm.dir, text.trim(), "all"); setText(""); } catch (e) { onError(e); }
  };
  return (
    <div>
      {posts.length === 0 ? <Empty>{t("noBoard")}</Empty> : (
        <ol className="minutes">
          {posts.map((p) => (
            <li key={p.id} className={"minute " + p.kind}>
              <time dateTime={p.at}>{clock(p.at)}</time>
              <div className="body"><span className="from">{fromName(p.from)}</span>{p.text}</div>
            </li>
          ))}
        </ol>
      )}
      <div ref={end} />
      <div className="composer">
        <input value={text} onChange={(e) => setText(e.target.value)} placeholder={t("writeToCoordinator")} onKeyDown={(e) => { if (e.key === "Enter") void send(); }} />
        <button className="btn primary" onClick={send} disabled={!text.trim()}>{t("send")}</button>
      </div>
    </div>
  );
}

function Members({ snap, open }: { snap: Snapshot; open: (m: Member) => void }) {
  const ms = snap.swarm.members;
  const byModel = useMemo(() => {
    const m = new Map<string, { n: number; inp: number; out: number; cache: number }>();
    for (const x of ms) {
      const v = m.get(x.ref) ?? { n: 0, inp: 0, out: 0, cache: 0 };
      v.n++; v.inp += x.usage.input + x.usage.cache_read; v.out += x.usage.output; v.cache += x.usage.cache_read;
      m.set(x.ref, v);
    }
    return [...m.entries()].sort((a, b) => b[1].n - a[1].n);
  }, [ms]);
  if (ms.length === 0) return <Empty>{t("noMembers")}</Empty>;
  return (
    <>
      <table className="table">
        <thead><tr><th></th><th>{t("role")}</th><th>{t("members")}</th><th>{t("model")}</th><th className="num">{t("tokens")}</th><th className="num">⏱</th></tr></thead>
        <tbody>
          {[...ms].reverse().map((m) => (
            <tr key={m.id} className="clickable" onClick={() => open(m)}>
              <td style={{ width: 18 }}><Dot status={m.status} /></td>
              <td>{roleName(m.role)}<div className="small muted">{m.round ? `${t("rounds")} ${roman(m.round)}` : ""}</div></td>
              <td><b>{m.id}</b><div className="small muted">{m.purpose}</div>{m.error && <div className="small" style={{ color: "var(--oxblood)" }}>{m.error.slice(0, 160)}</div>}</td>
              <td><Ref value={m.ref} /></td>
              <td className="num">{compact(m.usage.input + m.usage.output + m.usage.cache_read)}</td>
              <td className="num">{duration(m.started, m.ended)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <h3 className="section-title" style={{ marginTop: 40 }}>{t("usage")}</h3>
      <table className="table">
        <thead><tr><th>{t("model")}</th><th className="num">{t("members")}</th><th className="num">In</th><th className="num">Out</th><th className="num">{t("cacheHits")}</th></tr></thead>
        <tbody>
          {byModel.map(([ref, v]) => (
            <tr key={ref}><td><Ref value={ref} /></td><td className="num">{v.n}</td><td className="num">{compact(v.inp)}</td><td className="num">{compact(v.out)}</td><td className="num">{v.inp ? Math.round((100 * v.cache) / v.inp) : 0}%</td></tr>
          ))}
        </tbody>
      </table>
    </>
  );
}

function MemberDrawer({ m, snap, close }: { m: Member; snap: Snapshot; close: () => void }) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => { if (e.key === "Escape") close(); };
    window.addEventListener("keydown", k);
    return () => window.removeEventListener("keydown", k);
  }, [close]);
  const sigs = snap.swarm.signals[m.assignment] ?? snap.swarm.signals[m.id] ?? [];
  return (
    <>
      <div className="drawer-backdrop" onClick={close} />
      <aside className="drawer" role="dialog" aria-label={m.id}>
        <button className="btn quiet close" onClick={close} aria-label="Close">✕</button>
        <h2>{roleName(m.role)}</h2>
        <div className="muted serif italic" style={{ marginBottom: 6 }}>{m.id} — {m.purpose}</div>
        <div className="small" style={{ marginBottom: 20 }}><Dot status={m.status} /> {t(m.status === "done" ? "doneShort" : m.status)} — <Ref value={m.ref} /> — {duration(m.started, m.ended)} — {compact(m.usage.input + m.usage.output + m.usage.cache_read)} {t("tokens")}</div>
        {m.error && <div className="notice">{m.error}</div>}
        {sigs.length > 0 && (
          <div className="notice brass">
            <b>{t("signals")}</b>
            <ul style={{ margin: "6px 0 0", paddingLeft: 18 }}>{sigs.map((s, i) => <li key={i} className="small">{s.detail}{s.location ? ` (${s.location})` : ""}</li>)}</ul>
          </div>
        )}
        <h3 className="section-title" style={{ fontSize: 18 }}>{t("steps")}</h3>
        {m.steps.length === 0 ? <div className="small muted">—</div> : (
          <ul className="steps">
            {m.steps.map((s, i) => (
              <li key={i} className={s.is_error ? "err" : ""}>
                <span className="tool">{s.tool || s.kind}</span>{s.receipt && <span className="muted small"> {s.receipt}</span>}
                {s.text && <div><code>{s.text}</code></div>}
              </li>
            ))}
          </ul>
        )}
        {m.reply && (
          <>
            <h3 className="section-title" style={{ fontSize: 18, marginTop: 26 }}>{t("reply")}</h3>
            <Markdown text={m.reply} />
          </>
        )}
        <div style={{ marginTop: 24 }}><button className="btn" onClick={() => api.reveal(m.dir).catch(() => {})}>{t("reveal")}</button></div>
      </aside>
    </>
  );
}

function Ledger({ snap }: { snap: Snapshot }) {
  const { lemmas, excluded } = snap.engine.ledger;
  if (lemmas.length === 0 && excluded.length === 0) return <Empty>{t("noLedger")}</Empty>;
  return (
    <ul className="lemmas">
      {lemmas.map((l) => (
        <li key={l.id} className={"lemma " + l.status}>
          <span className="lemma-id">{l.id}</span>
          <div>
            <div className="statement"><Markdown text={l.statement} className="" /></div>
            <div className={"status-word " + l.status}>{t(l.status)} — {t("rounds")} {roman(l.round)}{l.source_slot ? `, ${l.source_slot}` : ""}{l.depends_on.length ? ` — ${l.depends_on.join(", ")}` : ""}</div>
            {l.objections?.map((o, i) => <div key={i} className="objection"><b>{o.severity}</b> {o.location} {o.issue}</div>)}
          </div>
        </li>
      ))}
      {excluded.map((x) => (
        <li key={x.id} className="lemma excluded">
          <span className="lemma-id">{x.id}</span>
          <div>
            <div className="statement">{x.claim}</div>
            <div className="status-word excluded">{t("excluded")} — {x.evidence}: {x.reason}</div>
          </div>
        </li>
      ))}
    </ul>
  );
}

function RecordView({ snap }: { snap: Snapshot }) {
  const rec = snap.engine.record;
  if (rec.length === 0) return <Empty>{t("noRecord")}</Empty>;
  const dirs = snap.engine.state.directions;
  return (
    <>
      {dirs.map((d) => {
        const at = rec.filter((e) => e.direction_id === d.id);
        if (at.length === 0) return null;
        return (
          <section key={d.id} className="direction-block">
            <h3>{d.id} — {d.claim}</h3>
            <div className="kind">{d.kind} · {d.status}{d.best_score != null ? ` · ${d.best_score}` : ""}</div>
            <table className="table" style={{ marginTop: 10 }}>
              <thead><tr><th>{t("rounds")}</th><th>Slot</th><th>{t("solo")}</th><th>{t("cross")}</th><th>{t("model")}</th><th>Method</th></tr></thead>
              <tbody>
                {at.map((e) => (
                  <tr key={e.slot}>
                    <td className="serif">{roman(e.round)}</td>
                    <td><b>{e.slot.replace(/^r\d+-/, "")}</b><div className={"status-word " + (e.outcome === "accepted" ? "verified" : "rejected")}>{t(e.outcome === "accepted" ? "accepted" : e.outcome === "no_draft" ? "noDraft" : "rejectedShort")}</div></td>
                    <td><span className={"verdict " + (e.solo ?? "")}>{e.solo === "pass" ? "✓" : e.solo === "fail" ? "✗" : "—"}</span></td>
                    <td><span className={"verdict " + (e.cross ?? "")}>{e.cross === "pass" ? "✓" : e.cross === "fail" ? "✗" : "—"}</span></td>
                    <td><Ref value={e.prover_model || "—"} /></td>
                    <td className="small">{e.method ?? e.reason}{e.objections?.filter((o) => o.severity !== "minor").slice(0, 3).map((o, i) => <div key={i} className="objection"><b>{o.by} · {o.severity}</b> {o.issue}</div>)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        );
      })}
    </>
  );
}

function Manuscript({ snap, onError }: { snap: Snapshot; onError: (e: unknown) => void }) {
  const [text, setText] = useState<string | null>(null);
  const m = snap.engine.state.final.manuscript;
  useEffect(() => {
    setText(null);
    if (m) api.readFile(snap.swarm.dir, m.path).then(setText).catch(onError);
  }, [m?.version, snap.swarm.dir]);
  if (!m) return <Empty>{t("noManuscript")}</Empty>;
  const audits = snap.engine.state.final.audits;
  const last = audits[audits.length - 1];
  return (
    <div>
      <div className="small muted serif italic" style={{ marginBottom: 22 }}>v{m.version}{last ? ` — ${last.verdict === "pass" ? t("verified") : t("rejected")} (v${last.version})` : ""}</div>
      {text == null ? <div className="muted">…</div> : <Markdown text={text} />}
    </div>
  );
}

const fileOrder = ["problem.md", "instructions.md", "notebook.md", "report.md", "ledger.json", "record.jsonl", "log.jsonl", "provenance.jsonl"];

function Files({ snap, onError }: { snap: Snapshot; onError: (e: unknown) => void }) {
  const st = snap.engine.state;
  const list = useMemo(() => {
    const out: string[] = [...fileOrder];
    for (const r of st.rounds) for (const s of r.slots) {
      out.push(`rounds/r${r.n}/briefings/${s.id}.md`);
      if (s.draft) out.push(`rounds/r${r.n}/drafts/${s.id}.md`, `rounds/r${r.n}/verdicts/${s.id}.solo.json`);
    }
    for (const r of st.rounds) if (r.cross) out.push(`rounds/r${r.n}/verdicts/cross.json`);
    for (const l of snap.engine.ledger.lemmas) out.push(`ledger/${l.id}.md`);
    return out;
  }, [st, snap.engine.ledger.lemmas.length]);
  const [sel, setSel] = useState("problem.md");
  const [text, setText] = useState("");
  useEffect(() => {
    api.readFile(snap.swarm.dir, sel).then(setText).catch((e) => { setText(""); if (!String(e).includes("no such file")) onError(e); });
  }, [sel, snap.swarm.dir]);
  return (
    <div className="files">
      <ul className="file-list">
        {list.map((f) => <li key={f}><button aria-current={sel === f} onClick={() => setSel(f)} title={f}>{f}</button></li>)}
      </ul>
      <div>
        {sel.endsWith(".md") ? <Markdown text={text} /> : <pre className="pre">{text}</pre>}
        <div style={{ marginTop: 16 }}><span className="small muted">{ago(st.updated)}</span></div>
      </div>
    </div>
  );
}
