// Shapes of what the Go service returns (internal/app, internal/swarm, internal/engine).

export interface Usage { input: number; output: number; cache_read: number; cache_write: number }

export interface Card {
  dir: string; run_id: string; title: string; status: string; stage: string; overview: string
  phase: string; rounds: number; members: number; running: number; updated: string; usage: Usage
}

export interface Step { at: string; kind: string; tool?: string; text: string; receipt?: string; is_error?: boolean }

export interface Member {
  id: string; role: string; ref: string; assignment: string; purpose: string; round: number
  status: string; started?: string; ended?: string; usage: Usage; session?: string; error?: string
  reply?: string; steps: Step[]; links?: string[]; dir: string; searched: boolean
}

export interface Post { id: number; at: string; from: string; to?: string; kind: string; text: string }
export interface Contest { slot: string; round: number; solo: string; cross: string; reason: string }
export interface Signal { kind: string; severity: number; detail: string; location?: string }

export interface Swarm {
  run_id: string; dir: string; title: string; status: string; stage: string; overview: string; overview_by?: string
  coordinator: string; members: Member[]; board: Post[]; contested: Contest[]
  signals: Record<string, Signal[]>; grounding: Record<string, { unresolved_citations?: string[]; unretrieved_identifiers?: string[]; unsupported_numbers?: string[] }>
  plan: Record<string, string>; error?: string; started: string; updated: string; usage: Usage
  concurrency: number; start_at?: string
}

export interface Objection { location: string; issue: string; severity: string; by?: string }
export interface Direction { id: string; claim: string; kind: string; status: string; opened_round: number; accepted?: string[]; best_score?: number }
export interface Slot { id: string; direction_id: string; briefing: boolean; draft: boolean; solo?: string; abandoned?: string; target_claim?: string; method?: string; claimed_status?: string; computational?: boolean; score?: number }
export interface Round { n: number; status: string; opened: string; closed?: string; note?: string; directions: string[]; slots: Slot[]; cross: boolean; audit_done: boolean; accepted: string[] }
export interface State {
  run_id: string; title: string; created: string; updated: string; phase: string; calls_used: number
  config: { max_rounds: number; max_provers: number; budget_calls: number; priority: string; domain: string; pins: Record<string, string>; single_model: string }
  directions: Direction[]; rounds: Round[]; instructions_version: number; stop_reason?: string
  final: { choice: { slot_id: string; round: number; draft_path: string; reason: string } | null; manuscript: { version: number; path: string } | null; audits: { version: number; verdict: string; objections: Objection[] }[] }
}
export interface Lemma { id: string; statement: string; depends_on: string[]; source_slot: string; round: number; status: string; path: string; objections?: Objection[] }
export interface Excluded { id: string; claim: string; reason: string; evidence: string; direction_id: string }
export interface RecordEntry {
  round: number; slot: string; direction_id: string; target_claim?: string; method?: string; claimed_status?: string
  prover_model: string; solo_model?: string; cross_model?: string; solo?: string; cross?: string; outcome: string
  reason?: string; objections?: Objection[]; draft_path?: string; score?: number
}
export interface Snapshot {
  swarm: Swarm
  engine: { state: State; ledger: { lemmas: Lemma[]; excluded: Excluded[] }; record: RecordEntry[]; strengths: Record<string, number>; next: string; dir: string }
  chain: { entries: number; broken: number }
}

export interface ModelOption { ref: string; kernel: string; model: string; display: string; family?: string; vendor?: string; tier?: string; efforts?: string[]; context?: number }
export interface KernelStatus { id: string; name: string; kind: "cli" | "api"; ready: boolean; path?: string; note?: string; models: ModelOption[]; checked_at: string }
export interface Provider { id: string; name: string; protocol: string; base_url: string; key_env: string; context?: number; custom?: boolean }

export interface Preferences {
  workspace: string; coordinator: string; parallel: number; priority: string; pins: Record<string, string> | null
  kernels: string[] | null; narrate: boolean; timeout_minutes: number; language: string; appearance: string; providers: Provider[] | null
  search: { region: string; searxng: string; engines: string[] | null }; proxy: string
}
export interface WebResult { title: string; url: string; snippet: string; site?: string; date?: string; engine: string }
export interface SearchReport { region: string; engines: string[] | null; results: WebResult[] | null; errors: string[] | null }
export interface Settings extends Preferences { keys: Record<string, boolean>; catalog_path: string; data_dir: string }
export interface Info { name: string; version: string; platform: string; web: boolean }
