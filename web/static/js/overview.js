import { $, el, formatBytes, count } from "./dom.js";
import { api, fileURL } from "./api.js";
import { state } from "./state.js";
import { openFromClick } from "./viewer.js";
import { renderHero } from "./hero.js";
import { setStatus } from "./status.js";

// The overview and "largest files" sections. They describe the WHOLE shared
// folder, not just the one you are looking at.

export async function refreshOverview() {
  try {
    const stats = await api.stats();
    state.totalBytes = stats.totalBytes;
    renderOverview(stats);
    renderLargest(stats.largest);
    renderHero(); // the headline shows the shared size too
  } catch (err) {
    setStatus(err.message, { isError: true });
  }
}

function renderOverview(stats) {
  // A sentence instead of three numbers, with the size picked out in italics.
  $("#overview-title").replaceChildren(
    `${count(stats.totalFiles, "file")} and ${count(stats.totalDirs, "folder")} using `,
    el("em", {}, formatBytes(stats.totalBytes)),
    ".",
  );

  // Biggest category first; bars are scaled against it.
  const categories = Object.entries(stats.byCategory).sort(([, a], [, b]) => b.bytes - a.bytes);
  const biggest = Math.max(1, ...categories.map(([, c]) => c.bytes));

  $("#categories").replaceChildren(
    ...categories.map(([name, c], index) => {
      const fill = el("span", { className: index === 0 && c.bytes > 0 ? "bar-fill is-top" : "bar-fill" });
      fill.style.width = `${(c.bytes / biggest) * 100}%`;
      return el(
        "li",
        { className: "bar-row" },
        el("span", { className: "bar-label" }, name),
        el("span", { className: "bar-track" }, fill),
        el("span", { className: "bar-value" }, `${formatBytes(c.bytes)} · ${count(c.files, "file")}`),
      );
    }),
  );
}

function renderLargest(largest) {
  const list = $("#largest-list");
  if (largest.length === 0) {
    list.replaceChildren(el("li", { className: "empty" }, "No files yet."));
    return;
  }
  list.replaceChildren(
    ...largest.map((file) =>
      el(
        "li",
        { className: "largest-row" },
        el("a", { href: fileURL(file.path), target: "_blank", rel: "noopener", title: file.path, onclick: (event) => openFromClick(event, largest, file) }, file.name),
        el("span", { className: "row-size" }, formatBytes(file.size)),
      ),
    ),
  );
}
