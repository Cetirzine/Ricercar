<p align="center">
  <img src="resources/icon.png" width="128" alt="Ricercar">
</p>

<h1 align="center">Ricercar</h1>

<p align="center">
  An open-source implementation of the Cogentic protocol (arXiv:2609.40324) for proof discovery and computationally verifiable science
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

**Ricercar** is a multi-agent system for scientific discovery that runs locally. It implements the [Cogentic protocol](https://arxiv.org/abs/2609.40324) of Cai et al. (2026) and extends it from proof discovery to questions that can be checked by computation, such as numerical experiments, reproductions of data analyses and optimisation problems. A coordinating agent runs the protocol in rounds. Each round consists of a literature search, independent briefings for each slot, parallel investigation, solo and cross verification, admission of lemmas to a ledger after isolated checks, and a process review. Verified results are compared, written up and audited into a self-contained manuscript. Agents can run on command-line tools (Claude Code, Codex, Antigravity, Gemini CLI) or on any API model.

The name is taken from the ricercar, a Renaissance and Baroque contrapuntal form and precursor of the fugue (Italian *ricercare*, "to search out"). The icon is the segno, the repeat sign of musical notation.

## Features

- **Double independent verification.** Each candidate result is reviewed by a solo verifier and by a cross verifier, and is accepted only if both pass it. For results that involve computation, the verifier must re-run or independently re-implement the computation and obtain matching results. A review that cannot be completed is recorded as a failure.
- **Protocol constraints enforced by a state engine.** The invariants of the paper are enforced in code rather than left to the models:
  - one candidate per slot;
  - double verification;
  - admission of lemmas only after an isolated check;
  - exclusion of a direction only on verified evidence;
  - a process review before each new round.
- **Model access and assignment.** Subscription command-line tools (Claude Code, Codex, Antigravity, Gemini CLI) are run headless, and API models through a built-in agent kernel. The coordinator assigns each agent a model from those available and, where possible, assigns verifiers a model from a different vendor than the work they review, to reduce shared bias.
- **Integrity checks.** Deterministic detectors from [SieveSci](https://github.com/Cetirzine/SieveSci) flag hard-coded results, swallowed exceptions, seed selection, unlabelled synthetic data and uncorrected multiple comparisons. They also flag completion claims that contradict execution records, and figures or citations without a source. On SieveSci's planted-error corpus they detect 25 of 27 defects with no false positives on 18 controls. Their findings are passed to the verifiers as leads to be assessed.
- **Web search.** The order of search engines depends on the network (mainland China or elsewhere). Two engines are queried in parallel and their results merged; a failing engine is replaced by the next. Pages that cannot be reached directly are retrieved server-side through DeepSeek.
- **Traceability.** Every agent action is recorded in a hash-chained provenance log in which later modification is detectable, together with an automatic lab notebook and a full report. All run data are plain text files suitable for version control.

## Screenshots

<table>
  <tr>
    <td><img src="docs/screenshots/new-inquiry.png" alt="A new inquiry"></td>
    <td><img src="docs/screenshots/run-dark.png" alt="Dark appearance"></td>
  </tr>
  <tr>
    <td align="center"><sub>A new inquiry</sub></td>
    <td align="center"><sub>Dark appearance</sub></td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/run-graph.png" alt="Graph"></td>
    <td><img src="docs/screenshots/manuscript.png" alt="Manuscript"></td>
  </tr>
  <tr>
    <td align="center"><sub>Graph of reading and review relations between agents</sub></td>
    <td align="center"><sub>An audited manuscript (with LaTeX)</sub></td>
  </tr>
</table>

## Architecture

<p align="center">
  <img src="docs/figure/ricercar_architecture.png" width="900" alt="Ricercar architecture">
</p>

Each round passes through six stages (literature, briefings, investigation, verification, audit and ledger, process review) before the next round begins. The figure is drawn in R ([docs/figure/architecture.R](docs/figure/architecture.R)) with the typefaces of the interface, Newsreader and Hanken Grotesk (SIL OFL).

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

A demo mode runs scripted agents in a separate temporary workspace without calling any model, to show the interface and a complete inquiry:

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

If a model's endpoint rejects tool calls, the system records this limitation. **DeepSeek** (deepseek-flash with server-side web search and page reading) then performs the research first and supplies a brief with sources, and the model completes the reasoning. Model advice cards are kept in `catalog.json` (Settings opens it) and serve only as guidance for the coordinator.

## Web search

| Engine | Needs | Reachable |
|---|---|---|
| DeepSeek Search | DeepSeek key | inside and outside mainland China |
| Bocha | Bocha key | mainland China |
| Brave Search · Tavily | their keys | outside mainland China |
| SearXNG | your instance's URL | wherever it runs |
| Bing (cn.bing.com) | nothing | inside and outside mainland China |
| DuckDuckGo | nothing | outside mainland China |

The network is detected automatically or set in Settings, and determines the engine order. Two engines are queried at a time with interleaved results; a failing engine is replaced by the next. Pages are read directly, then through DeepSeek Fetch, then through Jina Reader. The proxy setting applies to the application and to the command-line tools it starts. Literature is searched separately through OpenAlex, arXiv, Crossref and Europe PMC. Command-line agents use the same tools through the built-in MCP server (`ricercar mcp`).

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

## Interface

The interface uses a monochrome style close to a printed score. Hairlines delimit structure, one accent colour (blue-black) marks work in progress, and a dark red marks rejected results. Progress is drawn as a five-line staff: each round corresponds to a rehearsal mark, and a completed inquiry ends with a final barline. Latin text, half-width symbols and figures are set in [Newsreader](https://github.com/productiontype/Newsreader); Chinese text and full-width symbols in [LXGW Neo ZhiSong](https://github.com/lxgw/LxgwNeoZhiSong).

## Status

- **Automated tests cover:**
  - the invariants of the state engine;
  - a complete run with scripted agents, including correction after an answer rejected by the engine, disagreement between verifiers, admission of a lemma, and a manuscript returned by the final audit;
  - the integrity baseline and tamper detection in the provenance log;
  - the fallback to the research helper for models without tool calling.
- **Verified in a live environment:** all four command-line kernels and their model lists are recognised, a real Codex call succeeds, and search falls back correctly on a mainland Chinese network.
- **Not yet done:** a complete inquiry has not been run on real models; it consumes a substantial amount of quota.
- **Review:** as in the original paper, results produced by the system require review by a domain expert.

## Acknowledgements

- Protocol: Cai, Gupta, Jiang, Liaw, Mehta, Velegkas and Wang, [Cogentic: Multi-Agent Orchestration for Automated Proof Discovery](https://arxiv.org/abs/2609.40324) (CC BY-NC-SA 4.0). The prompts and code here were written independently from the paper's description.
- Oversight, model drivers and tools follow [SieveSci](https://github.com/Cetirzine/SieveSci). The agent kernel draws on [OpenCode](https://github.com/anomalyco/opencode), [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness) and [ZCode](https://github.com/zai-org/ZCode).
- Desktop framework: [MyGo](https://github.com/egoist/mygo). Sister project: [Cogentic-In-agy](https://github.com/Cetirzine/Cogentic-In-agy).
- Third-party components and font licences: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Ricercar is not affiliated with the paper's authors, Anthropic, OpenAI, Google or DeepSeek.

## License

[Apache License 2.0](LICENSE).
