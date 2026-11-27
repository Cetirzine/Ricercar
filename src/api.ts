// One transport for both homes of the page: the MyGo window (bound Go service, events) and a
// browser talking to `ricercar serve` (POST /api/<Method>, server-sent events).
import { call as mygoCall, isMyGo, on as mygoOn } from "mygo-runtime";
import type { Card, Info, KernelStatus, Preferences, Settings, Snapshot } from "./types";

const inApp = (() => { try { return isMyGo(); } catch { return false; } })();

function token(): string {
  const t = new URLSearchParams(location.search).get("t");
  try {
    if (t) sessionStorage.setItem("ricercar-token", t);
    return t ?? sessionStorage.getItem("ricercar-token") ?? "";
  } catch { return t ?? ""; }
}

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (inApp) return mygoCall<T>("Ricercar." + method, ...args);
  const r = await fetch("/api/" + method, {
    method: "POST", headers: { "Content-Type": "application/json", "X-Ricercar-Token": token() }, body: JSON.stringify(args),
  });
  let body: { result?: T; error?: string } = {};
  try { body = await r.json(); } catch { /* not JSON */ }
  if (!r.ok) throw new Error(body.error ?? `HTTP ${r.status}`);
  return body.result as T;
}

// Go encodes empty slices as null: make every list a list once, here.
function normalize(s: Snapshot): Snapshot {
  const a = <T,>(x: T[] | null | undefined): T[] => x ?? [];
  const sw = s.swarm;
  sw.members = a(sw.members).map((m) => ({ ...m, steps: a(m.steps), links: a(m.links) }));
  sw.board = a(sw.board);
  sw.contested = a(sw.contested);
  sw.signals = sw.signals ?? {};
  sw.grounding = sw.grounding ?? {};
  sw.plan = sw.plan ?? {};
  const e = s.engine;
  e.record = a(e.record).map((r) => ({ ...r, objections: a(r.objections) }));
  e.ledger = { lemmas: a(e.ledger?.lemmas).map((l) => ({ ...l, depends_on: a(l.depends_on), objections: a(l.objections) })), excluded: a(e.ledger?.excluded) };
  e.strengths = e.strengths ?? {};
  const st = e.state;
  st.directions = a(st.directions);
  st.rounds = a(st.rounds).map((r) => ({ ...r, slots: a(r.slots), accepted: a(r.accepted), directions: a(r.directions) }));
  st.final = { ...st.final, audits: a(st.final?.audits) };
  st.config = { ...st.config, pins: st.config?.pins ?? {} };
  return s;
}

export function normalizeMember(m: import("./types").Member) {
  return { ...m, steps: m.steps ?? [], links: m.links ?? [] };
}

export type EventKind = "swarm" | "member" | "post";
export interface AppEvent { kind: EventKind; data: any }

export function subscribe(fn: (e: AppEvent) => void): () => void {
  if (inApp) return mygoOn<AppEvent>("ricercar", fn);
  let es: EventSource | null = null;
  let closed = false;
  const open = () => {
    es = new EventSource("/api/events?t=" + encodeURIComponent(token()));
    es.onmessage = (m) => { try { fn(JSON.parse(m.data)); } catch { /* ignore */ } };
    es.onerror = () => { es?.close(); if (!closed) setTimeout(open, 2000); };
  };
  open();
  return () => { closed = true; es?.close(); };
}

export const api = {
  inApp,
  info: () => call<Info>("Info"),
  settings: () => call<Settings>("GetSettings"),
  saveSettings: (p: Preferences) => call<Settings>("SaveSettings", p),
  setKey: (provider: string, value: string) => call<Settings>("SetKey", provider, value),
  kernels: (refresh: boolean) => call<KernelStatus[]>("Kernels", refresh),
  pickWorkspace: () => call<string>("PickWorkspace"),
  reveal: (path: string) => call<void>("Reveal", path),
  runs: () => call<Card[] | null>("Runs").then((r) => r ?? []),
  create: (a: { question: string; title?: string; domain?: string; single_model?: string; priority?: string; start_at?: string }) => call<Card>("Create", a),
  snapshot: (dir: string) => call<Snapshot>("Snapshot", dir).then(normalize),
  readFile: (dir: string, path: string) => call<string>("ReadFile", dir, path),
  start: (dir: string) => call<void>("Start", dir),
  pause: (dir: string) => call<void>("Pause", dir),
  stop: (dir: string, reason: string) => call<void>("Stop", dir, reason),
  post: (dir: string, text: string, to: string) => call<void>("Post", dir, text, to),
  setConcurrency: (dir: string, n: number) => call<void>("SetConcurrency", dir, n),
  schedule: (dir: string, at: string) => call<void>("Schedule", dir, at),
  export: (dir: string) => call<string>("Export", dir),
  testSearch: (q: string) => call<import("./types").SearchReport>("TestSearch", q),
  refine: (q: string) => call<{ question: string; notes: string[] | null; model: string }>("Refine", q),
};
