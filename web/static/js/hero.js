import { $, el, formatBytes } from "./dom.js";
import { state } from "./state.js";

// The big headline names the folder you are in, with the name in italics.
// It is redrawn from whatever we know so far, because the folder list and the
// overview arrive as two separate requests.
export function renderHero() {
  const name = state.folder === "" ? "Home" : state.folder.split("/").pop();
  $("#hero-title").replaceChildren("Everything in ", el("em", {}, name));

  const parts = [`${state.items.toLocaleString()} items`];
  if (state.totalBytes !== null) parts.push(`${formatBytes(state.totalBytes)} shared`);
  $("#hero-meta").textContent = parts.join(" · ");
}
