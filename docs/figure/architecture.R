# Architecture of Ricercar: the Cogentic protocol (Cai et al., arXiv:2609.40324) run by a swarm of
# agents on the person's own models, with SieveSci's oversight. Schematic-led composite at
# double-column width (183 mm), drawn in Ricercar's own style: score paper, engraving ink, one
# blue-black ink for what the coordinator does, wine for the verification gate, Newsreader and
# Hanken Grotesk type. A round runs an S-shaped path and returns to the segno (dal segno).
#
# Run from the repository root:   Rscript docs/figure/architecture.R
# Output:                         docs/figure/ricercar_architecture.png
# Needs ggplot2, ragg and systemfonts; the fonts are in docs/figure/fonts (SIL OFL 1.1).

suppressPackageStartupMessages({
  library(ggplot2)
  library(systemfonts)
})

here <- "docs/figure"
reg <- function(family, file, italic = NULL) {
  if (is.null(italic)) register_font(family, plain = file.path(here, "fonts", file))
  else register_font(family, plain = file.path(here, "fonts", file), italic = file.path(here, "fonts", italic))
}
reg("RcSerif", "Newsreader-Regular.ttf", "Newsreader-Italic.ttf")
reg("RcDisplay", "Newsreader-Display.ttf")
reg("RcSans", "HankenGrotesk-Regular.ttf")

W <- 183; H <- 128
pt <- function(x) x / .pt

col <- c(paper = "#F6F6F2", ink = "#1D1D1B", soft = "#3D3D3A", grey = "#77776F", hair = "#C3C3BA",
         faint = "#DCDCD4", blue = "#2C3B55", bluewash = "#E8EBF0", wine = "#84393A", winewash = "#F3E8E6",
         white = "#FBFBF8")

box <- function(x0, x1, y0, y1, fill = col[["white"]], border = col[["ink"]], lwd = 0.28, lty = "solid") {
  annotate("rect", xmin = x0, xmax = x1, ymin = y0, ymax = y1, fill = fill, colour = border, linewidth = lwd, linetype = lty)
}
txt <- function(x, y, label, size = 5.4, family = "RcSerif", face = "plain", colour = col[["ink"]], hjust = 0, vjust = 1, lh = 1.12) {
  annotate("text", x = x, y = y, label = label, size = pt(size), family = family, fontface = face,
           colour = colour, hjust = hjust, vjust = vjust, lineheight = lh)
}
arr <- function(x0, y0, x1, y1, colour = col[["ink"]], lty = "solid", lwd = 0.3, curvature = 0) {
  if (curvature == 0) {
    annotate("segment", x = x0, y = y0, xend = x1, yend = y1, colour = colour, linetype = lty, linewidth = lwd,
             arrow = arrow(length = unit(1.1, "mm"), type = "closed"))
  } else {
    annotate("curve", x = x0, y = y0, xend = x1, yend = y1, colour = colour, linetype = lty, linewidth = lwd,
             curvature = curvature, arrow = arrow(length = unit(1.1, "mm"), type = "closed"))
  }
}
hair <- function(x0, x1, y, colour = col[["hair"]], lwd = 0.22) {
  annotate("segment", x = x0, xend = x1, y = y, yend = y, colour = colour, linewidth = lwd)
}
# A panel heading: lower-case letter, then the title in italic serif, over a hairline.
panel <- function(x0, x1, y, letter, title) {
  list(txt(x0, y, letter, size = 7.4, family = "RcSans", face = "bold"),
       txt(x0 + 3.4, y + 0.1, title, size = 6.6, face = "italic"),
       hair(x0, x1, y - 3.6, col[["ink"]], 0.25))
}
# A stage: a ruled box with a small numeral, a title and a detail.
stage <- function(x0, x1, y0, y1, n, title, detail, border = col[["ink"]], fill = col[["white"]], title_col = col[["ink"]]) {
  list(box(x0, x1, y0, y1, fill, border),
       if (n != "") txt(x0 + 1.4, y1 - 1.25, n, size = 5, family = "RcSans", colour = col[["grey"]]),
       txt(x0 + (if (n != "") 4.6 else 1.6), y1 - 1.15, title, size = 6.1, colour = title_col),
       txt(x0 + 1.6, y1 - 4.7, detail, size = 4.95, family = "RcSans", colour = col[["soft"]], lh = 1.18))
}

segno <- read.csv(file.path(here, "segno.csv"))
segno_at <- function(x, y, size, colour = col[["ink"]]) {
  d <- segno
  d$X <- x + d$x / 100 * size
  d$Y <- y - d$y / 100 * size
  geom_polygon(data = d, aes(X, Y, group = group), fill = colour, colour = NA, inherit.aes = FALSE)
}

p <- ggplot() +
  coord_fixed(xlim = c(0, W), ylim = c(0, H), expand = FALSE) +
  theme_void() +
  theme(plot.background = element_rect(fill = col[["paper"]], colour = NA), plot.margin = margin(0, 0, 0, 0)) +

  # ---- title ------------------------------------------------------------------------------------
  segno_at(4, 126.4, 9.5) +
  txt(15.5, 125.4, "Ricercar", size = 12.5, family = "RcDisplay") +
  txt(43.5, 124.2, "an implementation of the Cogentic protocol (Cai et al., arXiv:2609.40324) for proof discovery and computationally verifiable science",
      size = 6.1, face = "italic", colour = col[["grey"]]) +
  hair(4, 179, 115.2, col[["ink"]], 0.35) +

  # ---- a  the person and the coordinator ---------------------------------------------------------
  panel(4, 44, 112, "a", "You and the coordinator") +
  stage(4, 44, 92, 106, "", "You",
        "a question, a conjecture, a measurement\nto reproduce or a quantity to optimise;\nwishes in plain words; an idle-time start") +
  arr(24, 92, 24, 87.6) +
  stage(4, 44, 66, 87.4, "", "Coordinator",
        "sizes the inquiry and opens directions\npicks a model for every agent from what\nis installed, diversifying vendors\ndecides from protocol facts only:\nverdicts, the ledger, Bradley–Terry\nstrengths, budget, your messages",
        border = col[["blue"]], fill = col[["bluewash"]], title_col = col[["blue"]]) +
  arr(44, 80, 52.6, 99, col[["blue"]], curvature = -0.25) +

  # ---- b  one round of the protocol (an S through six stages, back to the segno) -----------------
  panel(52, 151, 112, "b", "A round of the Cogentic protocol") +
  segno_at(52.5, 108.3, 6.2) +
  stage(59, 89, 92, 106, "1", "Literature",
        "1–3 topics; exact statements\nand sources; targeted searches\nwhen attempts stall") +
  arr(89, 99, 91.4, 99) +
  stage(91.5, 120.5, 92, 106, "2", "Briefings",
        "one summarizer per slot reads\nthe record independently and\nwrites that slot's briefing") +
  arr(120.5, 99, 122.4, 99) +
  stage(122.5, 151, 92, 106, "3", "Investigators",
        "run in parallel on diverse models;\nproofs, analyses, code experiments,\ncounterexamples, optimisation") +
  arr(136.8, 92, 136.8, 87.6) +
  stage(122.5, 151, 70, 87.4, "4", "Verification gate",
        "solo verifier for each candidate\ncross verifier over all of them\naccepted only if both pass\ncomputations are re-run\nunreviewed counts as a fail",
        border = col[["wine"]], fill = col[["winewash"]], title_col = col[["wine"]]) +
  arr(122.5, 78.7, 120.6, 78.7) +
  stage(91.5, 120.5, 70, 87.4, "5", "Auditor and ledger",
        "confirmed fragments restated\nas self-contained lemmas\nisolated check, then the ledger\ndead ends only on evidence") +
  arr(91.5, 78.7, 89.1, 78.7) +
  stage(59, 89, 70, 87.4, "6", "Process advisor",
        "patterns across the whole run\nstanding instructions for the\nnext round; process lessons\nkept for later inquiries") +
  arr(59, 83, 55.6, 101.2, col[["ink"]], lty = "22", curvature = -0.35) +
  txt(59, 68.6, "dal segno: the advisor's instructions return to the sign, and the next round begins",
      size = 4.9, face = "italic", colour = col[["grey"]]) +

  # ---- c  kernels --------------------------------------------------------------------------------
  panel(156, 179, 112, "c", "Kernels") +
  stage(156, 179, 89, 106, "", "Vendor CLIs",
        "Claude Code, Codex,\nAntigravity, Gemini CLI\nyour subscriptions,\nheadless, each in its\nown sandbox") +
  stage(156, 179, 70.5, 87.4, "", "Native kernel",
        "Anthropic, OpenAI,\nGemini, DeepSeek, GLM,\nOpenRouter, custom\ntool loop, pruning,\ncompaction, steering") +
  txt(156, 68.4, "models are discovered,\nnever hard-coded; DeepSeek\nresearches for any model\nthat cannot call tools",
      size = 4.85, face = "italic", colour = col[["grey"]]) +
  arr(156, 96, 151.4, 99.5, col[["grey"]], lwd = 0.25) +

  # ---- d  consolidation --------------------------------------------------------------------------
  panel(4, 56, 56, "d", "Consolidation") +
  stage(4, 28, 37, 50.5, "", "Comparator", "the strongest\nverified result") +
  arr(28, 43.7, 30.4, 43.7) +
  stage(30.5, 56, 37, 50.5, "", "Formal writer", "a self-contained\nmanuscript") +
  stage(4, 56, 31.5, 35.6, "", "", "") +
  txt(5.6, 34.7, "final audit: back to the writer if it fails, at most three times", size = 4.95, family = "RcSans", colour = col[["soft"]]) +
  # Accepted candidates: down from the gate, left along a clear channel above panel d's heading,
  # down the left margin and into the comparator from the side, crossing no text.
  annotate("segment", x = 136.8, xend = 136.8, y = 70, yend = 61.2, colour = col[["wine"]], linewidth = 0.3, linetype = "22") +
  annotate("segment", x = 136.8, xend = 1.6, y = 61.2, yend = 61.2, colour = col[["wine"]], linewidth = 0.3, linetype = "22") +
  annotate("segment", x = 1.6, xend = 1.6, y = 61.2, yend = 43.7, colour = col[["wine"]], linewidth = 0.3, linetype = "22") +
  arr(1.6, 43.7, 3.9, 43.7, col[["wine"]]) +
  txt(105, 63.6, "accepted candidates go to consolidation", size = 4.9, face = "italic", colour = col[["wine"]], hjust = 0.5) +

  # ---- e  oversight (from SieveSci) --------------------------------------------------------------
  panel(62, 118, 56, "e", "Oversight, from SieveSci") +
  stage(62, 118, 31.5, 50.5, "", "Signals for the verifiers to rule on",
        "integrity detectors on code and replies: hard-coded results,\nswallowed errors, seed fishing, synthetic data, untested\nclaims (25 of 27 planted errors caught, no false alarms)\ngrounding: citations and numbers checked against evidence\ndisagreements between verifiers are marked contested") +

  # ---- f  tools ----------------------------------------------------------------------------------
  panel(124, 179, 56, "f", "Tools, inside and outside mainland China") +
  stage(124, 179, 31.5, 50.5, "", "Literature, web and pages",
        "OpenAlex, arXiv, Crossref, Europe PMC\nweb engines ordered by the network:\nDeepSeek, Bocha, Brave, Tavily, SearXNG,\nBing, DuckDuckGo, two at a time\npages: direct, then DeepSeek Fetch, Jina") +

  # ---- g  state engine and files -----------------------------------------------------------------
  panel(4, 118, 25, "g", "State engine: the protocol is enforced in code") +
  stage(4, 61, 4, 19.5, "", "Invariants",
        "one candidate per slot; double verification\nreproduction for computational claims; lemmas\nonly after an isolated check; dead ends on\nevidence; the advisor before each new round") +
  stage(63, 118, 4, 19.5, "", "A run, as plain files",
        ".ricercar/<run>/  problem, literature, rounds,\nrecord.jsonl, ledger, instructions, final\nprovenance.jsonl: hash-chained, tamper-evident\nnotebook.md, report.md, swarm.json") +

  # ---- h  the application ------------------------------------------------------------------------
  panel(124, 179, 25, "h", "One binary, three systems") +
  stage(124, 179, 4, 19.5, "", "MyGo desktop app",
        "Go and the system WebView\nmacOS, Windows, Linux\nricercar serve: in a browser\nricercar mcp: tools for CLIs")

ragg::agg_png(file.path(here, "ricercar_architecture.png"), width = W, height = H, units = "mm", res = 340, background = col[["paper"]])
print(p)
invisible(dev.off())
cat("wrote", file.path(here, "ricercar_architecture.png"), "\n")
