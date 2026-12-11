import { $, $$, el, formatBytes, formatDate, store } from "./dom.js";
import { api, fileURL, thumbURL, withFallback } from "./api.js";
import { folderLink } from "./route.js";
import { state } from "./state.js";
import { openFromClick } from "./viewer.js";
import { renderHero } from "./hero.js";
import { attachPeek } from "./peek.js";
import { actionButton, deleteEntry, renameEntry } from "./actions.js";
import { setStatus } from "./status.js";
import { applyCursor } from "./keys.js";

// The file list: loading a folder, filtering, sorting and drawing it either
// as a text list or as an image grid.

const CATEGORIES = ["Images", "Documents", "Audio", "Video", "Archives", "Code", "Other"];

const SORT_KEYS = ["name-asc", "name-desc", "newest", "oldest", "largest", "smallest"];

const PREF_VIEW = "shin-view";
const PREF_SORT = "shin-sort";

// --- Loading ---------------------------------------------------------
//
// The server sends a folder in pages (200 entries at a time). We load the
// first page when a folder opens and the next one when you scroll near the
// bottom. Sorting and filtering are done by the server, so changing either
// simply starts again from page one.

let loadId = 0; // if you click through folders quickly, only the latest answer may draw
let loadingMore = false;

const categoryParam = () => (state.filter === "All" ? "" : state.filter);

// keepStatus is set after an action such as Organize, so its "Moved 3 files"
// message is not wiped by the refresh that follows.
export async function loadFolder({ keepStatus = false } = {}) {
  const myId = ++loadId;
  loadingMore = false;
  if (!keepStatus) setStatus("Loading...");

  try {
    const data = await api.list(state.folder, { sort: state.sort, category: categoryParam() });
    if (myId !== loadId) return;
    applyPage(data, { append: false });

    // The chosen category may no longer exist here (new folder, files moved
    // away). Fall back to showing everything.
    if (state.filter !== "All" && !(state.counts[state.filter] > 0)) {
      state.filter = "All";
      return loadFolder({ keepStatus });
    }
    render();
    if (!keepStatus) setStatus("");
  } catch (err) {
    if (myId !== loadId) return;
    Object.assign(state, { entries: [], next: "", total: 0, items: 0, counts: {}, visibleFiles: [] });
    render();
    setStatus(err.message, { isError: true });
  }
}

// Fetch the next page and append it. Only the new rows are built, so scrolling
// through 10,000 files does not redraw the ones already on screen.
async function loadMore() {
  if (!state.next || loadingMore) return;
  loadingMore = true;
  const myId = loadId; // if the folder, sort or filter changes meanwhile, drop this answer
  try {
    const data = await api.list(state.folder, { sort: state.sort, category: categoryParam(), cursor: state.next });
    if (myId !== loadId) return;
    applyPage(data, { append: true });
    appendRows(data.entries);
  } catch (err) {
    if (myId === loadId) setStatus(err.message, { isError: true });
  } finally {
    loadingMore = false;
    updateMore();
  }
}

function applyPage(data, { append }) {
  state.entries = append ? [...state.entries, ...data.entries] : data.entries;
  state.next = data.next ?? "";
  state.total = data.total;
  state.items = data.items;
  state.counts = data.counts;
  state.visibleFiles = state.entries.filter((entry) => !entry.isDir);
}

// --- Preferences -----------------------------------------------------

export function initListPrefs() {
  const view = store.get(PREF_VIEW);
  if (view === "text" || view === "image") state.view = view;

  const sort = store.get(PREF_SORT);
  if (SORT_KEYS.includes(sort)) state.sort = sort;
}

export function setFilter(name) {
  state.filter = name;
  loadFolder({ keepStatus: true });
}

export function setSort(key) {
  if (!SORT_KEYS.includes(key)) return;
  state.sort = key;
  store.set(PREF_SORT, key);
  loadFolder({ keepStatus: true });
}

export function setView(view) {
  state.view = view;
  store.set(PREF_VIEW, view);
  render(); // only the drawing changes; the data stays
}

// --- Rendering -------------------------------------------------------

// A thin invisible element after the list. When it scrolls into view (or
// within 800px of it), the next page loads. The button is the fallback for
// browsers or situations where scrolling cannot trigger it.
const sentinel = el("div", { className: "more" });
const observer = new IntersectionObserver((hits) => hits.some((hit) => hit.isIntersecting) && loadMore(), { rootMargin: "800px" });
observer.observe(sentinel);

function updateMore() {
  // Observing again makes the browser report the current state straight away,
  // so a page that is still too short to fill the screen loads the next one.
  observer.unobserve(sentinel);
  observer.observe(sentinel);
  sentinel.replaceChildren();
  if (!state.next) return;
  const remaining = state.total - state.entries.length;
  sentinel.append(el("button", { className: "btn", type: "button", onclick: loadMore }, `Load more (${remaining.toLocaleString()} left)`));
}

export function render() {
  renderBreadcrumbs();
  renderChips();
  syncControls();

  const listing = $("#listing");
  if (state.entries.length === 0) {
    listing.replaceChildren(el("p", { className: "empty" }, "Nothing here."));
  } else {
    listing.replaceChildren(state.view === "image" ? tiles(state.entries) : rows(state.entries), sentinel);
  }
  updateMore();
  applyCursor();
  renderHero();
}

// Add rows or tiles for a freshly loaded page to the list already on screen.
function appendRows(entries) {
  const list = $("#listing ul");
  if (!list) return render();
  list.append(...entries.map((entry) => (state.view === "image" ? tile(entry) : row(entry))));
  renderHero();
}

function renderBreadcrumbs() {
  const parts = state.folder.split("/").filter(Boolean);
  const crumbs = [el("a", { href: "#/" }, "Home")];
  parts.forEach((part, i) => {
    crumbs.push(el("span", {}, "/"));
    crumbs.push(el("a", { href: folderLink(parts.slice(0, i + 1).join("/")) }, part));
  });
  $("#breadcrumbs").replaceChildren(...crumbs);
}

// One chip per category that exists in this folder, with its count. The
// counts come from the server and cover the whole folder, not just the loaded pages.
function renderChips() {
  const chips = [["All", state.items], ...CATEGORIES.filter((c) => state.counts[c] > 0).map((c) => [c, state.counts[c]])];

  $("#chips").replaceChildren(
    ...chips.map(([name, total]) => {
      const chip = el("button", { className: "chip", type: "button", onclick: () => setFilter(name) }, name, el("span", { className: "chip-count" }, String(total)));
      chip.setAttribute("aria-pressed", String(name === state.filter));
      return chip;
    }),
  );
}

function syncControls() {
  $("#sort").value = state.sort;
  $$("[data-view]").forEach((button) => button.setAttribute("aria-pressed", String(button.dataset.view === state.view)));
}

// --- Text list ---

function rows(entries) {
  return el("ul", { className: "rows" }, ...entries.map(row));
}

function row(entry) {
  const name = entry.isDir
    ? el("a", { className: "row-name", href: folderLink(entry.path) }, `${entry.name}/`)
    : el("a", { className: "row-name", href: fileURL(entry.path), target: "_blank", rel: "noopener", onclick: (event) => openFromClick(event, state.visibleFiles, entry) }, entry.name);

  // Images get a small thumbnail in front of the name, plus a hover preview.
  if (!entry.isDir && entry.category === "Images") {
    name.prepend(withFallback(el("img", { className: "row-thumb", src: thumbURL(entry.path, 104), alt: "", loading: "lazy", decoding: "async" }), entry.path));
  }

  // Always five cells, so the columns line up between folder and file rows.
  const item = el(
    "li",
    { className: "row" },
    name,
    el("span", { className: "tag" }, entry.isDir ? "Folder" : entry.category),
    el("span", { className: "row-size" }, entry.isDir ? "" : formatBytes(entry.size)),
    el("span", { className: "row-date" }, formatDate(entry.modified)),
    rowActions(entry),
  );
  if (!entry.isDir && entry.category === "Images") attachPeek(item, entry);
  return item;
}

// Download (files only), then Rename and Delete unless the server is read-only.
// Delete moves to the trash and offers Undo, so it needs no "are you sure?".
function rowActions(entry) {
  const buttons = [];
  if (!entry.isDir) buttons.push(el("a", { className: "row-dl", href: fileURL(entry.path, { download: true }) }, "Download"));
  if (!state.readOnly) {
    buttons.push(actionButton("Rename", () => renameEntry(entry)));
    const del = actionButton("Delete", () => deleteEntry(entry));
    del.classList.add("row-action--danger");
    buttons.push(del);
  }
  return el("span", { className: "row-actions" }, ...buttons);
}

// --- Image grid ---

function tiles(entries) {
  return el("ul", { className: "tiles" }, ...entries.map(tile));
}

function tile(entry) {
  const link = entry.isDir
    ? el("a", { className: "tile", href: folderLink(entry.path) })
    : el("a", { className: "tile", href: fileURL(entry.path), target: "_blank", rel: "noopener", onclick: (event) => openFromClick(event, state.visibleFiles, entry) });

  // Images show themselves. Everything else shows its extension in large type.
  // The server makes small cached JPEGs, so a folder of big photos stays fast.
  const art =
    entry.category === "Images"
      ? withFallback(el("img", { src: thumbURL(entry.path, 400), alt: "", loading: "lazy", decoding: "async" }), entry.path)
      : el("span", { className: "tile-ext" }, entry.isDir ? "/" : extensionOf(entry.name));

  link.append(
    el("span", { className: "tile-art" }, art),
    el("span", { className: "tile-name" }, entry.isDir ? `${entry.name}/` : entry.name),
    el("span", { className: "tile-meta" }, entry.isDir ? "Folder" : formatBytes(entry.size)),
  );
  return el("li", {}, link);
}

function extensionOf(name) {
  const dot = name.lastIndexOf(".");
  return dot > 0 ? name.slice(dot + 1, dot + 5).toUpperCase() : "FILE";
}
