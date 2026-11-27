<p align="center">
  <img src="resources/icon.png" width="128" alt="Ricercar">
</p>

<h1 align="center">Ricercar · 求索</h1>

<p align="center">
  <em>让一群智能体像赋格的声部一样，围绕同一个科学问题各自求索；只有两位独立验证者都通过的结论才被接受。</em>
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
  简体中文 · <a href="README.en.md">English</a>
</p>

<p align="center">
  <img src="docs/screenshots/run-overview.png" width="900" alt="Ricercar：一次探究的概览">
</p>

**Ricercar** 是一个在本机运行的科学发现工具。你写下一个问题：一个猜想、一项需要复现的测量、一个需要优化的量。协调者会估算规模，用你已有的模型组建团队：Claude Code、Codex、Antigravity、Gemini CLI，或任何 API。之后按 [Cogentic 协议](https://arxiv.org/abs/2609.40324)一轮一轮地推进：文献检索、独立简报、并行研究、单份审查加交叉审查、台账、流程复盘，最后写成一份经过终审的自包含文稿。

> *Ricercar*（利切卡尔）是文艺复兴与巴洛克时期的复调曲式，意大利语 *ricercare* 意为“寻找、求索”，是赋格的前身：几个独立的声部接过同一个主题，在模仿中把它推演到底。图标是乐谱里的 **segno（𝄋）**：*dal segno* 让演奏者回到的那个记号，就像每一轮探究都回到同一个起点。

## 为什么用 Ricercar

- **结论要过两道关。** 每个候选结论先由一位验证者单独审查，再和同轮的所有候选一起交叉审查，两边都通过才算接受。计算类结论必须由验证者重跑或重新实现，结果一致才能通过；没有完成审查一律算不通过。
- **协议写在代码里。** 状态引擎保证论文的全部不变量：每个名额只交一份候选、双重验证、台账准入、死路只能凭已验证的证据记录、下一轮之前必须有流程复盘。模型想跳过某一步，做不到。
- **用你已有的模型。** 订阅制 CLI（Claude Code、Codex、Antigravity、Gemini CLI）以无头模式运行，不碰它们的登录凭据；API 模型由内置的 agent 内核驱动。协调者从实际可用的模型里为每个智能体挑选，不写死，并让验证者尽量与被验证者来自不同厂商。
- **监督机制来自 [SieveSci](https://github.com/Cetirzine/SieveSci)。** 确定性诚信检测覆盖硬编码结果、吞掉的异常、反复换种子、合成数据、未校正的多重检验、与失败记录不符的“成功”、查无出处的数字和引用。在 SieveSci 的植入错误语料上，27 个缺陷抓到 25 个，18 个干净对照零误报。检测结果只作为线索，交给验证者逐条裁决。
- **中国大陆境内外都能联网。** 搜索引擎按所在网络自动排序，多引擎并行、失败自动让位；网页打不开时改由 DeepSeek 在服务端抓取。
- **每一步都留痕。** 哈希链溯源日志（被篡改能检测出来）、自动实验记录本、可导出的完整报告。全部是普通文本文件，可以直接用 git 管理。

## 截图

<table>
  <tr>
    <td><img src="docs/screenshots/new-inquiry.png" alt="新的探究"></td>
    <td><img src="docs/screenshots/run-dark.png" alt="深色外观"></td>
  </tr>
  <tr>
    <td align="center"><sub>新的探究：五线谱依次画出，segno 落在开头</sub></td>
    <td align="center"><sub>深色外观</sub></td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/run-graph.png" alt="关系图"></td>
    <td><img src="docs/screenshots/manuscript.png" alt="文稿"></td>
  </tr>
  <tr>
    <td align="center"><sub>关系图：谁读了谁的工作、谁审查了谁</sub></td>
    <td align="center"><sub>通过终审的文稿，含 LaTeX 公式</sub></td>
  </tr>
</table>

## 架构

<p align="center">
  <img src="docs/figure/ricercar_architecture.png" width="900" alt="Ricercar 架构图">
</p>

一轮探究沿 S 形路径走过六个阶段，再回到 segno 开始下一轮。图由 R 绘制，源码见 [docs/figure/architecture.R](docs/figure/architecture.R)，字体与应用一致（Newsreader、Hanken Grotesk，均为 SIL OFL）。

## 安装

到 [Releases](https://github.com/Cetirzine/Ricercar/releases/latest) 下载对应系统的安装包：

| 系统 | 文件 |
|---|---|
| macOS（Apple 芯片与 Intel） | `ricercar-<版本>-macos-universal.dmg` |
| Windows（x64 / ARM64） | `ricercar-<版本>-windows-amd64.zip` / `-arm64.zip`（免安装，解压后运行 `Ricercar.exe`） |
| Linux（x64 / ARM64） | `.deb`、`.rpm`，或 `.tar.gz`（内含 `install.sh`，为当前用户安装） |

每个版本都附有 `SHA256SUMS`，可以用来核对下载的文件。

macOS 版目前只做了临时签名、没有公证。如果系统拒绝打开，先执行一次：

```bash
xattr -dr com.apple.quarantine /Applications/Ricercar.app
```

Linux 需要 GTK 3 与 WebKitGTK 4.1（Debian/Ubuntu：`sudo apt install libwebkit2gtk-4.1-0`）；Windows 10 需要 [WebView2 运行时](https://developer.microsoft.com/microsoft-edge/webview2/)（Windows 11 已自带）。

## 快速上手

1. **准备模型**：至少有一个可用的模型即可。
   - 订阅：安装并在终端里登录一次 [Claude Code](https://claude.com/claude-code)、[Codex](https://github.com/openai/codex)、Antigravity CLI 或 Gemini CLI；
   - 或者：在 设置 → API 密钥 里填写 Anthropic、OpenAI、Gemini、DeepSeek、GLM、OpenRouter 的密钥，或添加任意 OpenAI / Anthropic 兼容端点。
2. **选一个工作区**：设置 → 工作区。每次探究都保存在 `<工作区>/.ricercar/<run_id>/`。
3. **写下问题**，点“开始探究”。不确定怎么表述时，可以先点“润色问题”。也可以在“选项”里指定领域、侧重（质量 / 均衡 / 节省额度）、所有智能体共用一个模型，或者指定开始时间（闲时任务）。
4. **看它工作**：概览、看板（可以随时给协调者留言）、成员、关系图、台账、记录、文稿、文件。运行中可以随时调整并行数、暂停、继续或停止。

不想消耗额度、只想看看界面和完整流程？用演示模式（脚本化的智能体，独立的临时工作区）：

```bash
go run . serve --demo --web dist
```

## 模型与内核

| 内核 | 方式 | 模型列表来源 |
|---|---|---|
| Claude Code | 官方 CLI 无头模式（订阅） | `opus` / `sonnet` / `haiku` 等 |
| Codex CLI | `codex exec --json`（ChatGPT 套餐） | `codex debug models` |
| Antigravity CLI | `agy -p --output-format stream-json`（Google 账号） | `agy models` |
| Gemini CLI | `gemini -p -o stream-json` | 默认模型 |
| API | 内置内核：工具循环、按回执裁剪旧输出、接近上限时压缩、重复调用提醒、运行中插入引导 | 各家 `/models` |

模型能力是在使用中学到的：如果某个模型的接口拒绝工具调用，Ricercar 会记住这一点，改由 **DeepSeek**（deepseek-flash 加服务端网页搜索与网页读取）先检索并给出带出处的资料，再交给该模型推理。建议卡片放在 `catalog.json`（设置里可以打开），只作为参考，不是规则。

## 联网搜索

| 引擎 | 需要 | 可达 |
|---|---|---|
| DeepSeek Search | DeepSeek 密钥 | 境内外 |
| 博查 Bocha | 博查密钥 | 中国大陆 |
| Brave Search · Tavily | 各自的密钥 | 中国大陆以外 |
| SearXNG | 自建实例地址 | 取决于部署 |
| 必应（cn.bing.com） | 不需要 | 境内外 |
| DuckDuckGo | 不需要 | 中国大陆以外 |

自动探测所在网络（也可以手动指定），按网络排列引擎顺序，每次两个引擎并行、结果交替合并，失败的引擎自动让位。读取网页依次尝试直连、DeepSeek Fetch、Jina Reader。可以设置代理，应用和它启动的 CLI 都会使用。文献检索另走 OpenAlex、arXiv、Crossref、Europe PMC。CLI 智能体通过内置的 MCP 服务（`ricercar mcp`）使用同样的工具。

## 从源码构建

需要 [Go](https://go.dev/dl/) 1.27.3 以上与 [Bun](https://bun.sh)。

```bash
git clone https://github.com/Cetirzine/Ricercar.git && cd Ricercar
```

```bash
bun install
```

```bash
bun run dev      # 开发：MyGo 窗口 + Vite 热更新
```

```bash
bun run build -- -platform darwin/universal,windows/amd64,linux/amd64   # 打包到 build/
```

无界面运行（服务器、远程机器，用浏览器访问；默认只监听本机并带访问令牌）：

```bash
go run . serve --web dist
```

测试：

```bash
go test ./internal/...
```

## 项目结构

```
internal/engine      协议状态引擎：论文的不变量、计算验证、Bradley–Terry 方向强度
internal/swarm       协调者与蜂群：决策、成员、看板、关系图、溯源链、调度、演示
internal/swarm/roles 13 个角色的提示词
internal/agent       4 个 CLI 驱动、内置 API 内核、模型发现、catalog.json
internal/integrity   SieveSci 诚信检测（附原始语料测试）
internal/science     文献、联网搜索、网页读取、DeepSeek 检索助手、MCP 服务
internal/app         界面调用的服务（MyGo 绑定 / HTTP）
src/                 界面（React + TypeScript）
docs/figure          架构图（R）
```

## 设计

界面以一张印好的乐谱为样本：乐谱纸般的白、刻版墨色、发丝线，只用一种墨水色（手稿蓝黑）表示正在进行的事情，用酒红色表示被否决。进度画成五线谱：每一轮是一个带框的排练记号，阶段名像速度术语一样用斜体，探究完成时以终止双纵线收尾。打开应用时五条谱线依次画出，segno 落在开头，像一个乐章的第一小节；除此之外，界面只在回应事件时才动。西文、半角符号与数字用 [Newsreader](https://github.com/productiontype/Newsreader)，中文与全角符号用[霞鹜新致宋](https://github.com/lxgw/LxgwNeoZhiSong)。

## 现状

- 测试覆盖：状态引擎的不变量、完整的蜂群流程（脚本化智能体，包括答复被拒后修正、争议、引理、终审退回重写）、诚信检测基线、溯源链防篡改、不支持工具的模型自动改用检索助手。
- 已实测：四个 CLI 内核和它们的模型列表都能检测到；Codex 真实调用成功；中国大陆网络下的搜索回退。
- 一次完整的真实探究会消耗可观的额度，请在你确定的问题上开始。和论文一样，产出的结论都需要领域专家核对。

## 致谢

- 协议：Cai、Gupta、Jiang、Liaw、Mehta、Velegkas、Wang，[Cogentic: Multi-Agent Orchestration for Automated Proof Discovery](https://arxiv.org/abs/2609.40324)（CC BY-NC-SA 4.0）。本仓库的提示词与实现是按论文描述独立编写的。
- 监督、模型驱动与工具的做法：[SieveSci](https://github.com/Cetirzine/SieveSci)；智能体内核参考 [OpenCode](https://github.com/anomalyco/opencode)、[DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness)、[ZCode](https://github.com/zai-org/ZCode)。
- 桌面框架：[MyGo](https://github.com/egoist/mygo)。姊妹项目：[Cogentic-In-agy](https://github.com/Cetirzine/Cogentic-In-agy)。
- 第三方组件与字体许可见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。

Ricercar 与论文作者、Anthropic、OpenAI、Google、DeepSeek 均无关联。

## 许可

[Apache License 2.0](LICENSE)。

## Star History

<a href="https://star-history.com/#Cetirzine/Ricercar&Date">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="https://api.star-history.com/svg?repos=Cetirzine/Ricercar&type=Date&theme=dark">
    <img alt="Star History Chart" src="https://api.star-history.com/svg?repos=Cetirzine/Ricercar&type=Date">
  </picture>
</a>
