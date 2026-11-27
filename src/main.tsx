import "@fontsource-variable/newsreader/opsz.css";
import "@fontsource-variable/newsreader/opsz-italic.css";
import "@fontsource-variable/hanken-grotesk/index.css";
import "cn-fontsource-lxgw-neo-zhi-song-chs-regular-lxgw-neo-zhi-song/font.css";
import "katex/dist/katex.min.css";
import "./style.css";
import { createRoot } from "react-dom/client";
import { App } from "./App";

// Latin letters, half-width symbols and figures set in Newsreader; Chinese characters and true
// full-width punctuation (，。：；（）《》) are absent from it and fall to LXGW Neo ZhiSong.
createRoot(document.getElementById("root")!).render(<App />);
