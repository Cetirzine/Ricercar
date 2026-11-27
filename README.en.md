<p align="center">
  <img src="resources/icon.png" width="128" alt="Ricercar">
</p>

<h1 align="center">Ricercar</h1>

<p align="center">
  <em>A team of agents works one scientific question the way the voices of a fugue work one subject, and a result is accepted only when two independent verifiers pass it.</em>
</p>

<p align="center">
  <a href="https://github.com/Cetirzine/Ricercar/releases/latest"><img src="https://img.shields.io/github/v/release/Cetirzine/Ricercar?color=2c3b55&label=release" alt="Release"></a>
  <a href="https://github.com/Cetirzine/Ricercar/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/Cetirzine/Ricercar/ci.yml?label=tests" alt="Tests"></a>
  <img src="https://img.shields.io/badge/macOS%20·%20Windows%20·%20Linux-1d1d1b" alt="macOS, Windows, Linux">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white" alt="Go 1.27">
  <a href="https://arxiv.org/abs/2609.40324"><img src="https://img.shields.io/badge/protocol-arXiv%3A2609.40324-84393a" alt="arXiv:2609.40324"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0-77776f" alt="Apache-2.0"></a>
</p>

<p align="center">
  <a href="README.md">简体中文</a> · English
</p>

<p align="center">
  <img src="docs/screenshots/run-overview.png" width="900" alt="Ricercar: the overview of an inquiry">
</p>

**Ricercar** is a scientific discovery app that runs on your machine. You write down a question: a conjecture, a measurement to reproduce, a quantity to optimise. A coordinator sizes the inquiry and builds a team from the models you already have: Claude Code, Codex, Antigravity, Gemini CLI, or any API. It then works through the [Cogentic protocol](https://arxiv.org/abs/2609.40324) round by round: literature, independent briefings, investigators in parallel, a solo and a cross verification, a ledger of verified lemmas, and a process review. The inquiry ends with a self-contained manuscript that has passed a final audit.

> A *ricercar* is the Renaissance and Baroque form whose name means "to search out" (Italian *ricercare*), the ancestor of the fugue: independent voices take up one subject and work it through in imitation. The icon is the **segno (𝄋)**, the sign *dal segno* sends a player back to, as every round of an inquiry returns to its start.

## Why Ricercar

- **Two gates for every result.** Each candidate is reviewed alone by one verifier, then alongside the round's other candidates by a cross verifier, and is accepted only if both pass it. A computational claim passes only if the verifier re-runs or re-implements it and the results match. A review that could not be done counts as a fail.
- **The protocol lives in code.** A state engine keeps every invariant of the paper: one candidate per slot, double verification, ledger admission only after an isolated check, dead ends recorded only on verified evidence, and a process review before each new round. A model that tries to skip a step cannot.
- **Your models, as they are.** Subscription CLIs (Claude Code, Codex, Antigravity, Gemini CLI) run headless without touching their sign-ins. API models run on a built-in agent kernel. The coordinator picks a model for every agent from what is actually available, with nothing hard-coded, and puts verifiers on a different vendor from the work they check where it can.
- **Oversight from [SieveSci](https://github.com/Cetirzine/SieveSci).** Deterministic integrity detectors catch:
  - hard-coded results, swallowed errors and seed fishing;
  - synthetic data passed off as measured, and uncorrected multiple tests;
  - "success" contradicted by a failed run, and numbers or citations found in no evidence.

  On SieveSci's planted-error corpus they catch 25 of 27 defects with no false alarm on 18 clean controls. Their findings are handed to the verifiers to rule on.
- **Web access inside and outside mainland China.** Search engines are ordered by the network you are on and run two at a time, with automatic fallback. Pages your network cannot reach are read server-side through DeepSeek.
- **A trace of every step.** A hash-chained provenance log (tampering shows), an automatic lab notebook and an exportable report, all as plain text files you can keep in git.

## Screenshots

<table>
  <tr>
    <td><img src="docs/screenshots/new-inquiry.png" alt="A new inquiry"></td>
    <td><img src="docs/screenshots/run-dark.png" alt="Dark appearance"></td>
  </tr>
  <tr>
    <td align="center"><sub>A new inquiry: the staff draws in and the segno is set at its start</sub></td>
    <td align="center"><sub>Dark appearance</sub></td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/run-graph.png" alt="Graph"></td>
    <td><img src="docs/screenshots/manuscript.png" alt="Manuscript"></td>
  </tr>
  <tr>
    <td align="center"><sub>The graph: who read and who judged whose work</sub></td>
    <td align="center"><sub>An audited manuscript, with LaTeX</sub></td>
  </tr>
</table>

## Architecture

<p align="center">
  <img src="docs/figure/ricercar_architecture.png" width="900" alt="Ricercar architecture">
</p>

A round runs an S-shaped path through six stages and returns to the segno for the next one. The figure is drawn in R ([docs/figure/architecture.R](docs/figure/architecture.R)) with the app's own typefaces, Newsreader and Hanken Grotesk (SIL OFL).

## Install

Download your system's package from [Releases](https://github.com/Cetirzine/Ricercar/releases/latest):

| System | File |
|---|---|
| macOS (Apple silicon and Intel) | `ricercar-<version>-macos-universal.dmg` |
| Windows (x64 / ARM64) | `ricercar-<version>-windows-amd64.zip` / `-arm64.zip` (portable: unzip and run `Ricercar.exe`) |
| Linux (x64 / ARM64) | `.deb`, `.rpm`, or `.tar.gz` (with `install.sh`, which installs for the current user) |

Each release carries `SHA256SUMS` to check your download.

The macOS build is ad-hoc signed and not notarized. If macOS refuses to open it, run once:

```bash
xattr -dr com.apple.quarantine /Applications/Ricercar.app
```

Linux needs GTK 3 and WebKitGTK 4.1 (Debian/Ubuntu: `sudo apt install libwebkit2gtk-4.1-0`). Windows 10 needs the [WebView2 Runtime](https://developer.microsoft.com/microsoft-edge/webview2/); Windows 11 includes it.

## Quick start

1. **Models.** One usable model is enough.
   - With a subscription: install [Claude Code](https://claude.com/claude-code), [Codex](https://github.com/openai/codex), Antigravity CLI or Gemini CLI, and sign in once in a terminal.
   - With API keys: add Anthropic, OpenAI, Gemini, DeepSeek, GLM or OpenRouter keys in Settings → API keys, or any OpenAI- or Anthropic-compatible endpoint.
2. **Workspace.** Settings → Workspace. Each inquiry is kept in `<workspace>/.ricercar/<run_id>/`.
3. **Write the question** and press *Begin inquiry*. *Refine the question* offers a sharper statement first. *Options* sets the field, the priority (quality, balanced, economy), one model for every agent, or a start time.
4. **Watch it work.** The tabs are Overview, Board (write to the coordinator at any time), Members, Graph, Ledger, Record, Manuscript and Files. You can change concurrency, pause, resume or stop at any time.

To see the interface and a whole inquiry without spending quota, use the demo, which runs scripted agents in a separate temporary workspace:

```bash
go run . serve --demo --web dist
```

## Models and kernels

| Kernel | How | Model list |
|---|---|---|
| Claude Code | official CLI, headless (subscription) | `opus`, `sonnet`, `haiku`, … |
| Codex CLI | `codex exec --json` (ChatGPT plan) | `codex debug models` |
| Antigravity CLI | `agy -p --output-format stream-json` (Google account) | `agy models` |
| Gemini CLI | `gemini -p -o stream-json` | default model |
| APIs | built-in kernel: tool loop, pruning by receipts, compaction near the limit, repeat-call guard, steering mid-turn | each provider's `/models` |

Capabilities are learned from use. If a model's endpoint refuses tool calls, Ricercar remembers this and lets **DeepSeek** (deepseek-flash with server-side web search and page reading) research first, handing the model a brief with sources. Advice cards live in `catalog.json` (Settings opens it); the coordinator treats them as advice, not rules.

## Web search

| Engine | Needs | Reachable |
|---|---|---|
| DeepSeek Search | DeepSeek key | inside and outside mainland China |
| Bocha | Bocha key | mainland China |
| Brave Search · Tavily | their keys | outside mainland China |
| SearXNG | your instance's URL | wherever it runs |
| Bing (cn.bing.com) | nothing | inside and outside mainland China |
| DuckDuckGo | nothing | outside mainland China |

The network is detected (or set by you); engines are ordered for it, run two at a time with interleaved results, and fall through on failure. Pages are read directly, then through DeepSeek Fetch, then Jina Reader. A proxy setting covers the app and the CLIs it starts. Literature goes through OpenAlex, arXiv, Crossref and Europe PMC. CLI agents get the same tools from the built-in MCP server (`ricercar mcp`).

## Build from source

Needs [Go](https://go.dev/dl/) 1.27.3+ and [Bun](https://bun.sh).

```bash
git clone https://github.com/Cetirzine/Ricercar.git && cd Ricercar
```

```bash
bun install
```

```bash
bun run dev      # develop: the MyGo window with Vite hot reload
```

```bash
bun run build -- -platform darwin/universal,windows/amd64,linux/amd64   # packages in build/
```

Headless, in a browser (servers, remote machines; loopback only, with an access token):

```bash
go run . serve --web dist
```

Tests:

```bash
go test ./internal/...
```

## Layout

```
internal/engine      protocol state engine: the paper's invariants, computational verification, Bradley–Terry strengths
internal/swarm       coordinator and swarm: decisions, members, board, graph, provenance chain, scheduling, demo
internal/swarm/roles prompts of the 13 roles
internal/agent       four CLI drivers, the built-in API kernel, model discovery, catalog.json
internal/integrity   SieveSci's integrity detectors (tested on the original corpus)
internal/science     literature, web search, page reading, the DeepSeek research helper, the MCP server
internal/app         the service the interface calls (MyGo binding / HTTP)
src/                 interface (React + TypeScript)
docs/figure          architecture figure (R)
```

## Design

The interface takes a printed score as its model: score-paper white, engraving ink and hairlines. One ink colour, manuscript blue-black, marks what is under way, and wine marks rejections. Progress is a five-line staff where each round is a boxed rehearsal mark and stages read like tempo markings in italic. A finished inquiry ends on a final double barline. On launch the staff draws itself in and the segno is set at its start, like the first bar of a movement; otherwise the interface moves only in reply to events. Latin text, half-width symbols and figures are set in [Newsreader](https://github.com/productiontype/Newsreader), Chinese and full-width symbols in [LXGW Neo ZhiSong](https://github.com/lxgw/LxgwNeoZhiSong).

## Status

- **Tested:**
  - the engine's invariants;
  - a whole swarm run with scripted agents, including a refused answer corrected, a contested candidate, a verified lemma and a manuscript sent back by the final audit;
  - the integrity baseline and tamper detection in the provenance chain;
  - the automatic switch to the research helper for models without tool calling.
- **Checked live:** all four CLI kernels and their model lists are detected, a real Codex turn completes, and search falls back correctly on a mainland Chinese network.
- **Costs:** a full real inquiry spends real quota, so start it on a question you care about.
- **Review:** as in the paper, results need checking by a domain expert.

## Acknowledgements

- Protocol: Cai, Gupta, Jiang, Liaw, Mehta, Velegkas and Wang, [Cogentic: Multi-Agent Orchestration for Automated Proof Discovery](https://arxiv.org/abs/2609.40324) (CC BY-NC-SA 4.0). The prompts and code here were written independently from the paper's description.
- Oversight, model drivers and tools follow [SieveSci](https://github.com/Cetirzine/SieveSci). The agent kernel draws on [OpenCode](https://github.com/anomalyco/opencode), [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness) and [ZCode](https://github.com/zai-org/ZCode).
- Desktop framework: [MyGo](https://github.com/egoist/mygo). Sister project: [Cogentic-In-agy](https://github.com/Cetirzine/Cogentic-In-agy).
- Third-party components and font licences: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Ricercar is not affiliated with the paper's authors, Anthropic, OpenAI, Google or DeepSeek.

## License

[Apache License 2.0](LICENSE).
