import { useCallback, useEffect, useRef, useState } from "react";
import { api, normalizeMember, subscribe } from "./api";
import { ago, language, roman, setLanguage, t } from "./i18n";
import type { Card, Info, KernelStatus, Member, Post, Settings, Snapshot } from "./types";
import { Dot, Segno } from "./ui";
import { NewInquiry } from "./views/NewInquiry";
import { RunView } from "./views/Run";
import { SettingsView } from "./views/Settings";

type Route = { kind: "new" } | { kind: "run"; dir: string } | { kind: "settings" };

function applyTheme(a: string) {
  const r = document.documentElement;
  if (a === "light" || a === "dark") r.dataset.theme = a; else delete r.dataset.theme;
}

export function App() {
  const [info, setInfo] = useState<Info | null>(null);
  const [settings, setSettings] = useState<Settings | null>(null);
  const [kernels, setKernels] = useState<KernelStatus[] | null>(null);
  const [runs, setRuns] = useState<Card[]>([]);
  const [route, setRoute] = useState<Route>({ kind: "new" });
  const [snap, setSnap] = useState<Snapshot | null>(null);
  const [toastMsg, setToast] = useState<{ text: string; err: boolean } | null>(null);
  const [, setLang] = useState(language());
  const routeRef = useRef(route);
  routeRef.current = route;

  const toast = useCallback((text: string, err = false) => {
    setToast({ text, err });
    window.setTimeout(() => setToast((x) => (x?.text === text ? null : x)), err ? 7000 : 3200);
  }, []);
  const onError = useCallback((e: unknown) => toast(e instanceof Error ? e.message : String(e), true), [toast]);

  const loadRuns = useCallback(() => api.runs().then(setRuns).catch(onError), [onError]);
  const loadKernels = useCallback((refresh: boolean) => api.kernels(refresh).then(setKernels).catch(onError), [onError]);

  useEffect(() => {
    api.info().then(setInfo).catch(onError);
    api.settings().then((s) => { setSettings(s); setLanguage(s.language); setLang(language()); applyTheme(s.appearance); }).catch(onError);
    void loadRuns();
    void loadKernels(false);
  }, []);

  // Snapshot of the open run; events patch it, and a debounced refetch keeps the engine state true.
  const refetch = useRef<number>(0);
  const reload = useCallback((dir: string) => {
    window.clearTimeout(refetch.current);
    refetch.current = window.setTimeout(() => {
      api.snapshot(dir).then((s) => { if (routeRef.current.kind === "run" && routeRef.current.dir === dir) setSnap(s); }).catch(() => {});
    }, 250);
  }, []);

  useEffect(() => {
    if (route.kind !== "run") { setSnap(null); return; }
    setSnap(null);
    api.snapshot(route.dir).then(setSnap).catch(onError);
    const id = window.setInterval(() => reload(route.dir), 6000);
    return () => window.clearInterval(id);
  }, [route]);

  useEffect(() => subscribe((e) => {
    const r = routeRef.current;
    if (e.kind === "swarm") {
      const c = e.data as Card;
      setRuns((rs) => { const i = rs.findIndex((x) => x.dir === c.dir); if (i < 0) return [c, ...rs]; const n = [...rs]; n[i] = c; return n; });
      if (r.kind === "run" && r.dir === c.dir) reload(c.dir);
    } else if (e.kind === "member") {
      const { dir } = e.data as { dir: string };
      const member = normalizeMember((e.data as { member: Member }).member);
      if (r.kind === "run" && r.dir === dir) {
        setSnap((s) => {
          if (!s) return s;
          const ms = [...s.swarm.members];
          const i = ms.findIndex((m) => m.id === member.id);
          if (i < 0) ms.push(member); else ms[i] = member;
          return { ...s, swarm: { ...s.swarm, members: ms } };
        });
        if (member.status !== "running") reload(dir);
      }
    } else if (e.kind === "post") {
      const { dir, post } = e.data as { dir: string; post: Post };
      if (r.kind === "run" && r.dir === dir) {
        setSnap((s) => (s && !s.swarm.board.some((p) => p.id === post.id) ? { ...s, swarm: { ...s.swarm, board: [...s.swarm.board, post] } } : s));
        reload(dir);
      }
    }
  }), [reload]);

  const models = (kernels ?? []).filter((k) => k.ready).flatMap((k) => k.models);
  const allowed = new Set(settings?.kernels ?? []);
  const usable = models.filter((m) => allowed.size === 0 || allowed.has(m.kernel));

  return (
    <div className="shell">
      <nav className="panel" aria-label={t("inquiries")}>
        <div className="brand">
          <Segno className="brand-segno" />
          <div className="brand-name">Ricercar{language() === "zh" && <span className="brand-zh">求索</span>}</div>
        </div>
        <button className="new-btn" onClick={() => setRoute({ kind: "new" })}><span>{t("newInquiry")}</span><span className="plus">+</span></button>
        <div className="panel-heading">{t("inquiries")}</div>
        <div className="runs">
          {runs.length === 0 && <div className="panel-empty">{t("noInquiries")}</div>}
          {runs.map((r) => (
            <button key={r.dir} className="run-item" aria-current={route.kind === "run" && route.dir === r.dir} onClick={() => setRoute({ kind: "run", dir: r.dir })}>
              <Dot status={r.running > 0 ? "running" : r.status} />
              <span className="run-title">{r.title}</span>
              <span className="run-meta">{t(r.status)}{r.rounds ? ` — ${roman(r.rounds)}` : ""} — {ago(r.updated)}</span>
            </button>
          ))}
        </div>
        <div className="panel-foot">
          <button className="panel-link" aria-current={route.kind === "settings"} onClick={() => setRoute({ kind: "settings" })}>
            <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.2" aria-hidden="true"><circle cx="8" cy="8" r="2.3" /><path d="M8 1.5v2M8 12.5v2M1.5 8h2M12.5 8h2M3.4 3.4l1.4 1.4M11.2 11.2l1.4 1.4M3.4 12.6l1.4-1.4M11.2 4.8l1.4-1.4" /></svg>
            {t("settings")}
          </button>
          <div className="version">Ricercar {info?.version ?? ""}</div>
        </div>
      </nav>
      <main className="main">
        <div className="titlebar" />
        {route.kind === "new" && (
          <NewInquiry models={usable} settings={settings} onError={onError}
            onCreated={(c) => { void loadRuns(); setRoute({ kind: "run", dir: c.dir }); }} />
        )}
        {route.kind === "run" && (snap ? <RunView snap={snap} onError={onError} toast={toast} /> : <div className="page muted serif italic">…</div>)}
        {route.kind === "settings" && settings && (
          <SettingsView settings={settings} kernels={kernels} web={!!info?.web}
            refreshKernels={() => { setKernels(null); void loadKernels(true); }}
            onSaved={(s) => { setSettings(s); setLanguage(s.language); setLang(language()); applyTheme(s.appearance); void loadKernels(false); }}
            onError={onError} toast={toast} />
        )}
      </main>
      {toastMsg && <div className={"toast" + (toastMsg.err ? " err" : "")} role="status">{toastMsg.text}</div>}
    </div>
  );
}
