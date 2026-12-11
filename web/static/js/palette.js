import { $, el, formatBytes } from "./dom.js";
import { api } from "./api.js";
import { folderLink } from "./route.js";
import { openViewer } from "./viewer.js";
import { setView } from "./list.js";
import { openOrganizeDialog } from "./organize.js";
import { toggleTheme } from "./theme.js";
import { state } from "./state.js";
import { newFolder, undo } from "./actions.js";
import { openHistory } from "./history.js";
import { openDuplicates } from "./duplicates.js";
import { prefs } from "./prefs.js";
import { resolveWeb } from "./shortcuts.js";
import { addVideoFromText } from "./watch.js";
import { openShortcutsEditor } from "./shortcuts-editor.js";

// The command palette (Ctrl/Cmd+K, or "/"): one box that searches your files
// AND runs commands. Typing filters the commands instantly; file results come
// from the server a moment after you stop typing.

const dialog = $("#palette");
const input = $("#palette-input");
const list = $("#palette-list");

// "edit: true" marks commands that change files; they disappear in read-only mode.
const ALL_ACTIONS = [
  { label: "Organize this folder", hint: "Sort loose files into folders", run: openOrganizeDialog, edit: true },
  { label: "New folder", hint: "Create here", run: newFolder, edit: true },
  { label: "Undo last change", hint: "Time machine", run: () => undo(), edit: true },
  { label: "Find duplicate files", hint: "Same content, different names", run: openDuplicates },
  { label: "Edit web shortcuts", hint: "yt, g, gh and your own", run: openShortcutsEditor },
  { label: "Show history", hint: "Every change, with Undo", run: openHistory },
  { label: "Go to Home", hint: "Back to the shared root", run: () => (location.hash = "#/") },
  { label: "Show as text list", hint: "View", run: () => setView("text") },
  { label: "Show as image grid", hint: "View", run: () => setView("image") },
  { label: "Toggle light / dark", hint: "Appearance", run: toggleTheme },
  { label: "Back to top", hint: "Scroll", run: () => window.scrollTo({ top: 0, behavior: "smooth" }) },
];

const actions = () => ALL_ACTIONS.filter((a) => !(a.edit && state.readOnly));

const MAX_RESULTS = 12;

let results = [];   // file and folder hits from the server
let items = [];     // what is on screen right now: commands first, then results
let active = 0;     // which item is highlighted
let searchId = 0;   // ignore answers for a query the user has already changed
let timer;

function openPalette() {
  if (!dialog.open) dialog.showModal();
  input.value = "";
  results = [];
  active = 0;
  draw();
  input.focus();
}

function draw() {
  const query = input.value.trim().toLowerCase();
  const matching = actions().filter((a) => query === "" || a.label.toLowerCase().includes(query));
  const web = resolveWeb(input.value, prefs.shortcuts); // typed text may be a web action
  items = [
    ...(web ? [{ kind: "web", web }] : []),
    ...matching.map((action) => ({ kind: "action", action })),
    ...results.map((entry) => ({ kind: "result", entry })),
  ];
  active = Math.min(active, Math.max(items.length - 1, 0));

  const nodes = [];
  if (web) nodes.push(sectionLabel("Web"));
  if (matching.length > 0) nodes.push(sectionLabel("Commands"));
  items.forEach((item, index) => {
    if (item.kind === "result" && items[index - 1]?.kind !== "result") nodes.push(sectionLabel("Files"));
    nodes.push(itemNode(item, index));
  });
  if (items.length === 0) nodes.push(el("li", { className: "palette-empty" }, "No matches."));
  list.replaceChildren(...nodes);
  list.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: "nearest" });
}

function sectionLabel(text) {
  return el("li", { className: "palette-section", role: "presentation" }, text);
}

function itemNode(item, index) {
  const [label, hint] =
    item.kind === "web"
      ? [item.web.label, item.web.hint]
      : item.kind === "action"
      ? [item.action.label, item.action.hint]
      : [item.entry.name + (item.entry.isDir ? "/" : ""), item.entry.isDir ? item.entry.path : `${item.entry.path} · ${formatBytes(item.entry.size)}`];

  const node = el("li", { className: "palette-item", role: "option" }, el("span", { className: "palette-label" }, label), el("span", { className: "palette-hint" }, hint));
  node.dataset.index = String(index);
  node.setAttribute("aria-selected", String(index === active));
  return node;
}

function activate(index) {
  const item = items[index];
  if (!item) return;
  dialog.close();

  if (item.kind === "web") {
    if (item.web.kind === "youtube") addVideoFromText(input.value);
    else window.open(item.web.url, "_blank", "noopener,noreferrer");
  } else if (item.kind === "action") {
    item.action.run();
  } else if (item.entry.isDir) {
    location.hash = folderLink(item.entry.path);
  } else {
    const files = results.filter((entry) => !entry.isDir);
    openViewer(files, files.findIndex((file) => file.path === item.entry.path));
  }
}

function onInput() {
  active = 0;
  draw(); // commands filter instantly

  clearTimeout(timer);
  const query = input.value.trim();
  if (query.length < 2) {
    results = [];
    draw();
    return;
  }
  timer = setTimeout(async () => {
    const myId = ++searchId;
    try {
      const hits = await api.search(query);
      if (myId !== searchId) return; // typed something newer meanwhile
      results = hits.slice(0, MAX_RESULTS);
      draw();
    } catch {
      // A failed search just shows no file results.
    }
  }, 180);
}

function onKeydown(event) {
  if (event.key === "ArrowDown" || event.key === "ArrowUp") {
    event.preventDefault();
    if (items.length === 0) return;
    active = (active + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
    draw();
  } else if (event.key === "Enter") {
    event.preventDefault();
    activate(active);
  }
}

function isTyping(target) {
  return target.matches("input, textarea, select, [contenteditable]");
}

export function initPalette() {
  $("#palette-open").addEventListener("click", openPalette);
  input.addEventListener("input", onInput);
  input.addEventListener("keydown", onKeydown);
  list.addEventListener("click", (event) => {
    const node = event.target.closest("[data-index]");
    if (node) activate(Number(node.dataset.index));
  });

  document.addEventListener("keydown", (event) => {
    if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
      event.preventDefault();
      openPalette();
    } else if (event.key === "/" && !isTyping(event.target) && !document.querySelector("dialog[open]")) {
      event.preventDefault();
      openPalette();
    }
  });
}
