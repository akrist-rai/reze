import { $, el } from "./dom.js";
import { api } from "./api.js";
import { undo } from "./actions.js";

// The History dialog: every change shin has made, newest first, each with
// an Undo button until it has been undone. This is the "time machine" view.

const dialog = $("#history-dialog");

export async function openHistory() {
  dialog.showModal();
  await draw();
}

async function draw() {
  const list = $("#history-list");
  try {
    const { records } = await api.history();
    list.replaceChildren(
      ...(records.length === 0
        ? [el("li", { className: "muted" }, "Nothing yet. Renames, deletes and organizes will show up here.")]
        : records.map(item)),
    );
  } catch (err) {
    list.replaceChildren(el("li", { className: "muted" }, err.message));
  }
}

function item(record) {
  const when = new Date(record.time).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
  const button = record.undone
    ? el("span", { className: "tag" }, "Undone")
    : el("button", { className: "btn", type: "button", onclick: async () => { await undo(record.id); await draw(); } }, "Undo");
  return el(
    "li",
    { className: "history-item" + (record.undone ? " is-undone" : "") },
    el("div", {}, el("p", { className: "history-summary" }, record.summary), el("p", { className: "label" }, `${when} \u00b7 ${record.kind}`)),
    button,
  );
}

export function initHistory() {
  $("#history-close").addEventListener("click", () => dialog.close());
  $("#history-open").addEventListener("click", () => { $("#menu").close(); openHistory(); });
}
