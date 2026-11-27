import { useEffect, useState } from "react";
import { api } from "../api";
import { ago, t } from "../i18n";
import type { KernelStatus, Preferences, Provider, SearchReport, Settings } from "../types";

export function SettingsView({ settings, kernels, refreshKernels, onSaved, onError, toast, web }: {
  settings: Settings; kernels: KernelStatus[] | null; refreshKernels: () => void; onSaved: (s: Settings) => void
  onError: (e: unknown) => void; toast: (s: string) => void; web: boolean
}) {
  const [p, setP] = useState<Preferences>(settings);
  useEffect(() => setP(settings), [settings]);
  const set = <K extends keyof Preferences>(k: K, v: Preferences[K]) => setP((x) => ({ ...x, [k]: v }));
  const save = async (next = p) => {
    try { onSaved(await api.saveSettings(next)); toast(t("saved")); } catch (e) { onError(e); }
  };
  const models = (kernels ?? []).filter((k) => k.ready).flatMap((k) => k.models);
  const allowed = new Set(p.kernels ?? []);

  return (
    <div className="page settings view">
      <h1>{t("settings")}</h1>

      <section>
        <h3 className="section-title">{t("kernels")}</h3>
        <p className="section-sub">{t("kernelsLead")}</p>
        <button className="btn" onClick={refreshKernels}>{t("refresh")}</button>
        {kernels == null ? <p className="muted">…</p> : kernels.map((k) => (
          <div className="kernel" key={k.id}>
            <div>
              <span className="kernel-name">{k.name}</span>{" "}
              <span className={"status-word " + (k.ready ? "verified" : "rejected")}>{k.ready ? t("ready") : t("notReady")}</span>
              <div className="small muted">{k.kind === "cli" ? (k.path ?? k.note) : k.note ?? ""}{k.ready && k.kind === "cli" && k.note ? ` — ${k.note}` : ""}</div>
            </div>
            <label className="field row small">
              <input type="checkbox" checked={allowed.size === 0 || allowed.has(k.id)} disabled={!k.ready}
                onChange={(e) => {
                  const all = new Set(allowed.size === 0 ? kernels.filter((x) => x.ready).map((x) => x.id) : allowed);
                  if (e.target.checked) all.add(k.id); else all.delete(k.id);
                  const list = kernels.filter((x) => x.ready).every((x) => all.has(x.id)) ? [] : [...all];
                  const next = { ...p, kernels: list };
                  setP(next); void save(next);
                }} />
              {t("allowedKernels")}
            </label>
            {k.models.length > 0 && (
              <div className="kernel-models">{k.models.map((m) => <span key={m.ref} className={"model-chip " + (m.tier ?? "")} title={m.ref}>{m.display}</span>)}</div>
            )}
          </div>
        ))}
        {kernels && kernels[0] && <p className="small muted">{ago(kernels[0].checked_at)}</p>}
      </section>

      <section>
        <h3 className="section-title">{t("preferences")}</h3>
        <div className="grid-form">
          <label className="field" style={{ gridColumn: "1 / -1" }}>{t("workspace")}
            <div style={{ display: "flex", gap: 8 }}>
              <input type="text" style={{ flex: 1 }} value={p.workspace} onChange={(e) => set("workspace", e.target.value)} onBlur={() => save()} />
              {!web && <button className="btn" onClick={async () => { try { const d = await api.pickWorkspace(); if (d) { const next = { ...p, workspace: d }; setP(next); await save(next); } } catch (e) { onError(e); } }}>{t("choose")}</button>}
            </div>
          </label>
          <label className="field">{t("coordinatorModel")}
            <select value={p.coordinator} onChange={(e) => { const next = { ...p, coordinator: e.target.value }; setP(next); void save(next); }}>
              <option value="">{t("coordinatorAuto")}</option>
              {models.map((m) => <option key={m.ref} value={m.ref}>{m.display} — {m.kernel}</option>)}
            </select>
          </label>
          <label className="field">{t("priority")}
            <select value={p.priority} onChange={(e) => { const next = { ...p, priority: e.target.value }; setP(next); void save(next); }}>
              <option value="quality">{t("quality")}</option><option value="balanced">{t("balanced")}</option><option value="economy">{t("economy")}</option>
            </select>
          </label>
          <label className="field">{t("parallel")}
            <input type="number" min={1} max={32} value={p.parallel} onChange={(e) => set("parallel", Number(e.target.value))} onBlur={() => save()} />
          </label>
          <label className="field">{t("timeout")}
            <input type="number" min={5} max={720} value={p.timeout_minutes} onChange={(e) => set("timeout_minutes", Number(e.target.value))} onBlur={() => save()} />
          </label>
          <label className="field">{t("language")}
            <select value={p.language} onChange={(e) => { const next = { ...p, language: e.target.value }; setP(next); void save(next); }}>
              <option value="">{t("system")}</option><option value="zh">简体中文</option><option value="en">English</option>
            </select>
          </label>
          <label className="field">{t("appearance")}
            <select value={p.appearance} onChange={(e) => { const next = { ...p, appearance: e.target.value }; setP(next); void save(next); }}>
              <option value="system">{t("system")}</option><option value="light">{t("light")}</option><option value="dark">{t("dark")}</option>
            </select>
          </label>
          <label className="field row" style={{ gridColumn: "1 / -1" }}>
            <input type="checkbox" checked={p.narrate} onChange={(e) => { const next = { ...p, narrate: e.target.checked }; setP(next); void save(next); }} />
            {t("narrate")}
          </label>
        </div>
      </section>

      <section>
        <h3 className="section-title">{t("webSearch")}</h3>
        <p className="section-sub">{t("webSearchLead")}</p>
        <WebSearch p={p} setP={setP} save={save} settings={settings} onSaved={onSaved} onError={onError} toast={toast} />
      </section>

      <section>
        <h3 className="section-title">{t("apiKeys")}</h3>
        <p className="section-sub">{t("deepseekHelper")}</p>
        <Keys settings={settings} kernels={kernels} onSaved={onSaved} onError={onError} toast={toast} />
        <CustomEndpoints p={p} save={(next) => { setP(next); void save(next); }} />
      </section>

      <section>
        <h3 className="section-title">{t("catalog")}</h3>
        <p className="section-sub">{t("catalogLead")}</p>
        <div className="small"><code>{settings.catalog_path}</code></div>
        {!web && <button className="btn" style={{ marginTop: 10 }} onClick={() => api.reveal(settings.catalog_path).catch(onError)}>{t("reveal")}</button>}
      </section>
    </div>
  );
}

function Keys({ settings, kernels, onSaved, onError, toast }: { settings: Settings; kernels: KernelStatus[] | null; onSaved: (s: Settings) => void; onError: (e: unknown) => void; toast: (s: string) => void }) {
  const apis = (kernels ?? []).filter((k) => k.kind === "api");
  const [vals, setVals] = useState<Record<string, string>>({});
  return (
    <div>
      {apis.map((k) => (
        <div className="key-row" key={k.id}>
          <div>{k.name}<div className={"status-word " + (settings.keys[k.id] ? "verified" : "")}>{settings.keys[k.id] ? t("keySaved") : t("keyMissing")}</div></div>
          <input type="password" autoComplete="off" placeholder="sk-…" value={vals[k.id] ?? ""} onChange={(e) => setVals((v) => ({ ...v, [k.id]: e.target.value }))} />
          <button className="btn" disabled={!vals[k.id]} onClick={async () => { try { onSaved(await api.setKey(k.id, vals[k.id] ?? "")); setVals((v) => ({ ...v, [k.id]: "" })); toast(t("saved")); } catch (e) { onError(e); } }}>{t("save")}</button>
          <button className="btn quiet" disabled={!settings.keys[k.id]} onClick={async () => { try { onSaved(await api.setKey(k.id, "")); } catch (e) { onError(e); } }}>{t("remove")}</button>
        </div>
      ))}
    </div>
  );
}

function CustomEndpoints({ p, save }: { p: Preferences; save: (p: Preferences) => void }) {
  const list = p.providers ?? [];
  const [draft, setDraft] = useState<Provider>({ id: "", name: "", protocol: "openai", base_url: "", key_env: "" });
  return (
    <div style={{ marginTop: 22 }}>
      {list.map((x) => (
        <div className="key-row" key={x.id}>
          <div>{x.name || x.id}<div className="small muted">{x.protocol}</div></div>
          <div className="small">{x.base_url}</div>
          <span />
          <button className="btn quiet" onClick={() => save({ ...p, providers: list.filter((y) => y.id !== x.id) })}>{t("remove")}</button>
        </div>
      ))}
      <div className="grid-form">
        <label className="field">id<input type="text" value={draft.id} onChange={(e) => setDraft({ ...draft, id: e.target.value })} placeholder="my-relay" /></label>
        <label className="field">Base URL<input type="text" value={draft.base_url} onChange={(e) => setDraft({ ...draft, base_url: e.target.value })} placeholder="https://…/v1" /></label>
        <label className="field">Protocol
          <select value={draft.protocol} onChange={(e) => setDraft({ ...draft, protocol: e.target.value })}><option value="openai">OpenAI</option><option value="anthropic">Anthropic</option></select>
        </label>
        <label className="field">&nbsp;<button className="btn" disabled={!draft.id || !draft.base_url} onClick={() => { save({ ...p, providers: [...list, { ...draft, name: draft.name || draft.id }] }); setDraft({ id: "", name: "", protocol: "openai", base_url: "", key_env: "" }); }}>+ Endpoint</button></label>
      </div>
    </div>
  );
}

const searchKeys: [string, string][] = [["deepseek", "DeepSeek"], ["bocha", "博查 Bocha"], ["brave", "Brave Search"], ["tavily", "Tavily"]];

function WebSearch({ p, setP, save, settings, onSaved, onError, toast }: {
  p: Preferences; setP: (p: Preferences) => void; save: (p?: Preferences) => Promise<void>; settings: Settings
  onSaved: (s: Settings) => void; onError: (e: unknown) => void; toast: (s: string) => void
}) {
  const search = p.search ?? { region: "auto", searxng: "", engines: null };
  const [report, setReport] = useState<SearchReport | null>(null);
  const [busy, setBusy] = useState(false);
  const [vals, setVals] = useState<Record<string, string>>({});
  const setSearch = (patch: Partial<Preferences["search"]>) => setP({ ...p, search: { ...search, ...patch } });
  return (
    <div>
      <div className="grid-form">
        <label className="field">{t("region")}
          <select value={search.region || "auto"} onChange={(e) => { const next = { ...p, search: { ...search, region: e.target.value } }; setP(next); void save(next); }}>
            <option value="auto">{t("regionAuto")}</option><option value="cn">{t("regionCn")}</option><option value="global">{t("regionGlobal")}</option>
          </select>
        </label>
        <label className="field">{t("searxng")}
          <input type="text" placeholder="https://searx.example.org" value={search.searxng ?? ""} onChange={(e) => setSearch({ searxng: e.target.value })} onBlur={() => save()} />
        </label>
        <label className="field" style={{ gridColumn: "1 / -1" }}>{t("proxy")}
          <input type="text" placeholder={t("proxyHint")} value={p.proxy ?? ""} onChange={(e) => setP({ ...p, proxy: e.target.value })} onBlur={() => save()} />
        </label>
      </div>
      <div style={{ marginTop: 18 }}>
        {searchKeys.map(([id, name]) => (
          <div className="key-row" key={id}>
            <div>{name}<div className={"status-word " + (settings.keys[id] ? "verified" : "")}>{settings.keys[id] ? t("keySaved") : t("keyMissing")}</div></div>
            <input type="password" autoComplete="off" placeholder="sk-…" value={vals[id] ?? ""} onChange={(e) => setVals((v) => ({ ...v, [id]: e.target.value }))} />
            <button className="btn" disabled={!vals[id]} onClick={async () => { try { onSaved(await api.setKey(id, vals[id] ?? "")); setVals((v) => ({ ...v, [id]: "" })); toast(t("saved")); } catch (e) { onError(e); } }}>{t("save")}</button>
            <button className="btn quiet" disabled={!settings.keys[id]} onClick={async () => { try { onSaved(await api.setKey(id, "")); } catch (e) { onError(e); } }}>{t("remove")}</button>
          </div>
        ))}
      </div>
      <div style={{ marginTop: 18 }}>
        <button className="btn" disabled={busy} onClick={async () => { setBusy(true); try { setReport(await api.testSearch("")); } catch (e) { onError(e); } finally { setBusy(false); } }}>{busy ? t("testing") : t("testSearch")}</button>
      </div>
      {report && (
        <div className="view" style={{ marginTop: 16 }}>
          <div className="small muted serif italic">{t("region")}: {report.region === "cn" ? t("regionCn") : t("regionGlobal")} — {t("enginesUsed")}: {(report.engines ?? []).join(" → ") || "—"}</div>
          <ol className="small" style={{ paddingLeft: 18, marginTop: 10 }}>
            {(report.results ?? []).slice(0, 6).map((r) => (
              <li key={r.url} style={{ marginBottom: 6 }}><a href={r.url} target="_blank" rel="noreferrer">{r.title}</a> <span className="muted">— {r.engine}</span></li>
            ))}
          </ol>
          {(report.errors ?? []).map((e) => <div key={e} className="small" style={{ color: "var(--wine)" }}>{e}</div>)}
        </div>
      )}
    </div>
  );
}
