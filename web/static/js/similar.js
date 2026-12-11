import { el } from "./dom.js";
import { api, fileURL } from "./api.js";

// "Similar files" in the viewer: asks the server which other files, in any
// project, use the most similar words. It needs an analysis to have been run
// (the button on the start page); until then the server says so.

export async function showSimilar(path, container) {
  container.replaceChildren(el("p", { className: "muted" }, "Looking..."));
  try {
    const found = await api.related(path);
    if (found.length === 0) {
      container.replaceChildren(el("p", { className: "muted" }, "Nothing similar found."));
      return;
    }
    container.replaceChildren(
      el("p", { className: "label" }, "Most similar files"),
      el(
        "ul",
        { className: "plain-list" },
        ...found.map((hit) =>
          el(
            "li",
            {},
            el("a", { href: fileURL(hit.path), target: "_blank", rel: "noopener" }, hit.path),
            el("span", { className: "muted" }, `${hit.project} · ${Math.round(hit.score * 100)}%`),
          ),
        ),
      ),
    );
  } catch (err) {
    container.replaceChildren(el("p", { className: "muted" }, err.message));
  }
}
