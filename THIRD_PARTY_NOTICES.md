# Third-party notices

Ricercar is licensed under the [Apache License 2.0](LICENSE). It bundles or depends on the
following components, each under its own licence.

## Fonts (embedded in the app and the architecture figure)

| Font | Use | Licence |
|---|---|---|
| [Newsreader](https://github.com/productiontype/Newsreader), Production Type | Latin text, half-width symbols, figures | SIL Open Font License 1.1 ([text](docs/figure/fonts/OFL-Newsreader.txt)) |
| [Hanken Grotesk](https://fonts.google.com/specimen/Hanken+Grotesk) | interface labels | SIL Open Font License 1.1 ([text](docs/figure/fonts/OFL-HankenGrotesk.txt)) |
| [LXGW Neo ZhiSong 霞鹜新致宋](https://github.com/lxgw/LxgwNeoZhiSong), derived from IPAmj Mincho | Chinese text, full-width symbols | IPA Font License Agreement v1.0 ([text](licenses/IPA-Font-License-LXGW-Neo-ZhiSong.md)) |

The static TTF files in `docs/figure/fonts` are instances of the variable Newsreader and Hanken
Grotesk fonts, made only to draw the architecture figure; they keep the SIL Open Font License.

## Software

| Component | Licence |
|---|---|
| [MyGo](https://github.com/egoist/mygo) and mygo-runtime | MIT |
| [React](https://react.dev) | MIT |
| [marked](https://github.com/markedjs/marked) | MIT |
| [KaTeX](https://katex.org) and its fonts | MIT |
| [purego](https://github.com/ebitengine/purego) | Apache-2.0 |
| [golang.org/x/net](https://pkg.go.dev/golang.org/x/net), [golang.org/x/text](https://pkg.go.dev/golang.org/x/text) | BSD-3-Clause |

## Approaches drawn on

The agent kernel follows ideas from [OpenCode](https://github.com/anomalyco/opencode) (MIT),
[DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness) (MIT) and
[ZCode](https://github.com/zai-org/ZCode) (Apache-2.0); no code was copied from them.
