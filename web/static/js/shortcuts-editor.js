import { $, el } from "./dom.js";
import { prefs, savePrefs } from "./prefs.js";

// A small dialog to edit web shortcuts: "yt" -> https://www.youtube.com/results?search_query=%s
// The server checks every row again; the dialog only shows its message if a row is rejected.

const dialog = $("#shortcuts-dialog");
const rows = $("#shortcuts-rows");

export function openShortcutsEditor() {
  $("#shortcuts-error").textContent = "";
  rows.replaceChildren(...Object.entries(prefs.shortcuts).sort().map(([prefix, template]) => row(prefix, template)));
  dialog.showModal();
}

function row(prefix = "", template = "") {
  const node = el(
    "li",
    { className: "shortcut-row" },
    el("input", { className: "text-input shortcut-prefix", value: prefix, placeholder: "yt", ariaLabel: "Prefix", maxLength: 10, spellcheck: false }),
    el("input", { className: "text-input", value: template, placeholder: "https://example.com/?q=%s", ariaLabel: "Address with %s", spellcheck: false }),
    el("button", { className: "row-action row-action--danger", type: "button", onclick: () => node.remove() }, "Remove"),
  );
  return node;
}

async function save(event) {
  event.preventDefault();
  const shortcuts = {};
  for (const node of rows.children) {
    const [prefix, template] = node.querySelectorAll("input");
    if (prefix.value.trim() || template.value.trim()) shortcuts[prefix.value.trim().toLowerCase()] = template.value.trim();
  }
  try {
    await savePrefs({ shortcuts });
    dialog.close();
  } catch (err) {
    $("#shortcuts-error").textContent = err.message;
  }
}

export function initShortcutsEditor() {
  $("#shortcuts-add").addEventListener("click", () => rows.append(row()));
  $("#shortcuts-form").addEventListener("submit", save);
  $("#shortcuts-cancel").addEventListener("click", () => dialog.close());
  $("#shortcuts-open").addEventListener("click", () => { $("#menu").close(); openShortcutsEditor(); });
}
