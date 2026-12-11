import { $$ } from "./dom.js";
import { state } from "./state.js";
import { openViewer } from "./viewer.js";
import { deleteEntry, renameEntry } from "./actions.js";

// Keyboard control of the file list, in the spirit of a desktop file manager:
//
//   J / K or Up / Down   move the highlight     Space or Enter   open (Quick Look)
//   Left / Right (grid)  move sideways          R   rename       Delete   move to trash
//
// The highlight is remembered by PATH, not by position, so it survives the
// list being redrawn after a change.

const listItems = () => $$("#listing ul > li");

function cursorIndex() {
  return state.entries.findIndex((entry) => entry.path === state.cursor);
}

// Re-apply the highlight after the list is drawn.
export function applyCursor() {
  const index = cursorIndex();
  listItems().forEach((item, i) => item.classList.toggle("is-cursor", i === index));
}

function moveTo(index) {
  if (state.entries.length === 0) return;
  index = Math.min(Math.max(index, 0), state.entries.length - 1);
  state.cursor = state.entries[index].path;
  applyCursor();
  listItems()[index]?.scrollIntoView({ block: "nearest" });
}

// How many items fit on one line of the image grid (1 in the text list).
function columns() {
  const items = listItems();
  if (state.view !== "image" || items.length === 0) return 1;
  const top = items[0].offsetTop;
  const firstRow = items.findIndex((item) => item.offsetTop !== top);
  return firstRow === -1 ? items.length : firstRow;
}

function openCurrent() {
  const entry = state.entries[cursorIndex()];
  if (!entry) return;
  if (entry.isDir) {
    location.hash = `#/${entry.path}`;
    return;
  }
  openViewer(state.visibleFiles, state.visibleFiles.findIndex((file) => file.path === entry.path));
}

function onKey(event) {
  // Leave browser shortcuts, typing and open dialogs alone.
  if (event.ctrlKey || event.metaKey || event.altKey) return;
  if (event.target.closest("input, textarea, select, [contenteditable]")) return;
  // A focused button or link already uses Space and Enter for itself.
  if (event.target.closest("button, a") && (event.key === " " || event.key === "Enter")) return;
  if (document.querySelector("dialog[open]")) return;

  const index = cursorIndex();
  const step = columns();
  const actions = {
    j: () => moveTo(index + step), ArrowDown: () => moveTo(index + step),
    k: () => moveTo(index < 0 ? 0 : index - step), ArrowUp: () => moveTo(index < 0 ? 0 : index - step),
    ArrowRight: () => state.view === "image" && moveTo(index + 1),
    ArrowLeft: () => state.view === "image" && moveTo(index - 1),
    " ": openCurrent, Enter: openCurrent,
    r: () => !state.readOnly && state.entries[index] && renameEntry(state.entries[index]),
    Delete: () => !state.readOnly && state.entries[index] && deleteEntry(state.entries[index]),
  };
  const run = actions[event.key];
  if (!run) return;
  event.preventDefault();
  run();
}

export function initKeys() {
  document.addEventListener("keydown", onKey);
}
