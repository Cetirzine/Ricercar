import { useState } from "react";
import { api } from "../api";
import { t } from "../i18n";
import type { Card, ModelOption, Settings } from "../types";
import { Prelude } from "../ui";

export function NewInquiry({ models, settings, onCreated, onError }: {
  models: ModelOption[]; settings: Settings | null; onCreated: (c: Card) => void; onError: (e: unknown) => void;
}) {
  const [q, setQ] = useState("");
  const [busy, setBusy] = useState(false);
  const [refining, setRefining] = useState(false);
  const [refined, setRefined] = useState<{ question: string; notes: string[] | null } | null>(null);
  const [domain, setDomain] = useState("");
  const [priority, setPriority] = useState(settings?.priority ?? "balanced");
  const [single, setSingle] = useState("");
  const [when, setWhen] = useState<"now" | "at">("now");
  const [at, setAt] = useState("");

  const begin = async () => {
    if (!q.trim() || busy) return;
    setBusy(true);
    try {
      const start_at = when === "at" && at ? new Date(at).toISOString() : undefined;
      const card = await api.create({ question: q.trim(), domain: domain || undefined, single_model: single || undefined, priority, start_at });
      setQ("");
      setRefined(null);
      onCreated(card);
    } catch (e) { onError(e); } finally { setBusy(false); }
  };

  const refine = async () => {
    if (!q.trim()) return;
    setRefining(true);
    try { setRefined(await api.refine(q.trim())); } catch (e) { onError(e); } finally { setRefining(false); }
  };

  return (
    <div className="inquiry view">
      <Prelude />
      <h1>{t("askHeading")}</h1>
      <p className="lead">{t("askLead")}</p>
      <textarea
        className="question" value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("askPlaceholder")} autoFocus
        onKeyDown={(e) => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) void begin(); }}
        aria-label={t("askHeading")}
      />
      {refined && (
        <div className="refined">
          <p>{refined.question}</p>
          {refined.notes && refined.notes.length > 0 && (
            <ul className="small muted" style={{ margin: "0 0 12px", paddingLeft: 18 }}>{refined.notes.map((n, i) => <li key={i}>{n}</li>)}</ul>
          )}
          <div style={{ display: "flex", gap: 8 }}>
            <button className="btn primary" onClick={() => { setQ(refined.question); setRefined(null); }}>{t("useRefined")}</button>
            <button className="btn quiet" onClick={() => setRefined(null)}>{t("keepMine")}</button>
          </div>
        </div>
      )}
      <div className="inquiry-actions">
        <button className="btn quiet" onClick={refine} disabled={!q.trim() || refining}>{refining ? t("refining") : t("refine")}</button>
        <button className="btn primary" onClick={begin} disabled={!q.trim() || busy}>{t("begin")}</button>
      </div>
      <details className="opts">
        <summary>{t("options")}</summary>
        <div className="grid-form">
          <label className="field">{t("domain")}
            <select value={domain} onChange={(e) => setDomain(e.target.value)}>
              <option value="">{t("domainAuto")}</option>
              <option value="mathematics">{t("d_mathematics")}</option>
              <option value="computational">{t("d_computational")}</option>
              <option value="empirical">{t("d_empirical")}</option>
              <option value="theoretical">{t("d_theoretical")}</option>
              <option value="general">{t("general")}</option>
            </select>
          </label>
          <label className="field">{t("priority")}
            <select value={priority} onChange={(e) => setPriority(e.target.value)}>
              <option value="quality">{t("quality")}</option>
              <option value="balanced">{t("balanced")}</option>
              <option value="economy">{t("economy")}</option>
            </select>
          </label>
          <label className="field">{t("oneModel")}
            <select value={single} onChange={(e) => setSingle(e.target.value)}>
              <option value="">{t("oneModelNone")}</option>
              {models.map((m) => <option key={m.ref} value={m.ref}>{m.display} — {m.kernel}</option>)}
            </select>
          </label>
          <label className="field">{t("startWhen")}
            <select value={when} onChange={(e) => setWhen(e.target.value as "now" | "at")}>
              <option value="now">{t("startNow")}</option>
              <option value="at">{t("startAt")}</option>
            </select>
            {when === "at" && <input type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} />}
          </label>
        </div>
      </details>
    </div>
  );
}
