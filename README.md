<p align="center">
  <img src="resources/icon.png" width="128" alt="Ricercar">
</p>

<h1 align="center">Ricercar · 求索</h1>

<p align="center">
  Cogentic 协议（arXiv:2609.40324）的开源实现，面向数学证明与可计算验证的科学问题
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

**Ricercar** 是一个本地运行的多智能体科学发现系统。它实现了 Cai 等人（2026）提出的 [Cogentic 协议](https://arxiv.org/abs/2609.40324)，并把适用范围从数学证明扩展到可以通过计算验证的科学问题，例如数值实验、数据分析结果的复现和优化问题。系统由一个协调者智能体按轮次调度，每一轮依次是：文献检索，为每个名额生成独立简报，多名研究者并行求解，单份验证与交叉验证，引理入账与单独复核，流程复盘。通过验证的结果再经过比较、撰写和终审，形成一份自包含的文稿。各智能体可以运行在 Claude Code、Codex、Antigravity、Gemini CLI 等命令行工具上，也可以使用任意 API 模型。

名称取自文艺复兴与巴洛克时期的复调曲式 ricercar（意大利语 *ricercare*，意为“探求”），它是赋格的前身；图标为乐谱中的反复记号 segno。

## 主要特性

- **双重独立验证。** 每个候选结果分别由单份验证者和交叉验证者审查，两者都判定通过才会被接受。含计算的结果，验证者必须重新运行或独立重新实现，结果一致才能判定通过；没能完成的审查按不通过处理。
- **由状态引擎实施协议约束。** 论文规定的不变量在代码层面强制执行，不依赖模型自觉遵守：每个名额只提交一份候选；双重验证；引理须经单独复核才能入账；排除一个方向必须有已验证的证据；新一轮开始前必须完成流程复盘。
- **模型接入与分配。** 订阅制命令行工具（Claude Code、Codex、Antigravity、Gemini CLI）以无头模式调用，API 模型通过内置的智能体内核调用。每个智能体使用哪个模型由协调者在可用模型中选择，并尽量让验证者与被验证者来自不同厂商，以减少共同偏差。
- **诚信检测。** 沿用 [SieveSci](https://github.com/Cetirzine/SieveSci) 的确定性检测规则，覆盖硬编码结果、被吞掉的异常、随机种子筛选、未标注的合成数据、未校正的多重检验、与执行记录不符的完成声明，以及没有出处的数字和引用。在 SieveSci 的植入错误语料上，27 个缺陷检出 25 个，18 个对照样本无误报。检测结果作为待核实的线索交给验证者裁决。
- **联网检索。** 根据所在网络（中国大陆或其他地区）确定搜索引擎的调用顺序，两个引擎并行检索并合并结果，单个引擎失败时自动切换。无法直接访问的网页由 DeepSeek 在服务端读取。
- **可追溯性。** 智能体的每一步操作都记入哈希链溯源日志，事后篡改可以被检测出来；系统还会自动生成实验记录和完整报告。运行数据均为纯文本文件，可以纳入版本管理。

## 截图

<table>
  <tr>
    <td><img src="docs/screenshots/new-inquiry.png" alt="新的探究"></td>
    <td><img src="docs/screenshots/run-dark.png" alt="深色外观"></td>
  </tr>
  <tr>
    <td align="center"><sub>新建探究</sub></td>
    <td align="center"><sub>深色外观</sub></td>
  </tr>
  <tr>
    <td><img src="docs/screenshots/run-graph.png" alt="关系图"></td>
    <td><img src="docs/screenshots/manuscript.png" alt="文稿"></td>
  </tr>
  <tr>
    <td align="center"><sub>关系图：智能体之间的读取与审查关系</sub></td>
    <td align="center"><sub>通过终审的文稿（含 LaTeX 公式）</sub></td>
  </tr>
</table>

## 架构

<p align="center">
  <img src="docs/figure/ricercar_architecture.png" width="900" alt="Ricercar 架构图">
</p>

每一轮依次经过六个阶段：文献检索、简报、研究、验证、审计入账、流程复盘，然后进入下一轮。图由 R 绘制，源码见 [docs/figure/architecture.R](docs/figure/architecture.R)；字体与应用界面一致（Newsreader、Hanken Grotesk，均为 SIL OFL）。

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

演示模式使用脚本化的智能体和独立的临时工作区，不调用任何模型，可用于查看界面和完整流程：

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

若某个模型的接口拒绝工具调用，系统会记录这一限制，改由 **DeepSeek**（deepseek-flash，启用服务端网页搜索与网页读取）先行检索，给出附出处的资料，再由该模型完成推理。模型建议卡片保存在 `catalog.json`（可在设置中打开），仅供协调者参考。

## 联网搜索

| 引擎 | 需要 | 可达 |
|---|---|---|
| DeepSeek Search | DeepSeek 密钥 | 境内外 |
| 博查 Bocha | 博查密钥 | 中国大陆 |
| Brave Search · Tavily | 各自的密钥 | 中国大陆以外 |
| SearXNG | 自建实例地址 | 取决于部署 |
| 必应（cn.bing.com） | 不需要 | 境内外 |
| DuckDuckGo | 不需要 | 中国大陆以外 |

系统自动判断所在网络，也可以在设置中手动指定，据此确定引擎顺序。每次由两个引擎并行检索、交替合并结果，失败的引擎由下一个替补。网页读取依次尝试直连、DeepSeek Fetch 和 Jina Reader。代理设置同时作用于应用本身和它启动的命令行工具。文献检索另外使用 OpenAlex、arXiv、Crossref 和 Europe PMC。命令行智能体通过内置的 MCP 服务（`ricercar mcp`）使用同一套工具。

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

## 界面设计

界面采用接近印刷乐谱的单色风格：以细线划分结构，只用一种强调色（蓝黑）标示进行中的状态，用暗红色标示未通过的结果。探究进度画成五线谱，每一轮对应一个排练记号，完成时以终止线结束。西文、半角符号与数字使用 [Newsreader](https://github.com/productiontype/Newsreader)，中文与全角符号使用[霞鹜新致宋](https://github.com/lxgw/LxgwNeoZhiSong)。

## 当前状态

- 自动化测试覆盖：
  - 状态引擎的不变量；
  - 用脚本化智能体运行的完整流程，包括答复被引擎拒绝后的修正、验证者意见分歧、引理入账、终审退回重写；
  - 诚信检测基线，溯源日志的防篡改校验；
  - 不支持工具调用的模型改用检索助手。
- 实际环境验证：四种命令行内核及其模型列表都能识别；Codex 真实调用成功；在中国大陆网络下，搜索能正确回退。
- 尚未用真实模型完整跑完一次探究，完整运行会消耗相当的调用额度。与原论文一致，系统产出的结论须经领域专家审核。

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
