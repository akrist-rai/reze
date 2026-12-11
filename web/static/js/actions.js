import { $, el } from "./dom.js";
import { api } from "./api.js";
import { state } from "./state.js";
import { setStatus } from "./status.js";

// Everything that changes files, in one place: rename, new folder, delete
// (to the trash) and undo. Each action asks the server, reports the result
// in the status line, then announces "files-changed" so the list and the
// overview refresh themselves. This module never touches the list directly.

const nameDialog = $("#name-dialog");
const nameInput = $("#name-input");
let resolveName = null; // settles the promise returned by askName

// Ask for a name in a small dialog. Resolves to the text, or null if cancelled.
function askName({ title, value = "", confirm }) {
  $("#name-title").textContent = title;
  $("#name-confirm").textContent = confirm;
  nameInput.value = value;
  nameDialog.showModal();
  nameInput.focus();
  // Select just the part before the extension, as file managers do.
  const dot = value.lastIndexOf(".");
  nameInput.setSelectionRange(0, dot > 0 ? dot : value.length);
  return new Promise((resolve) => (resolveName = resolve));
}

function changed() {
  document.dispatchEvent(new Event("files-changed"));
}

// Run one server action, then report it. onUndo wires the Undo button to that exact change.
async function perform(action) {
  try {
    const record = await action();
    setStatus(record.summary, { onUndo: () => undo(record.id) });
    changed();
  } catch (err) {
    setStatus(err.message, { isError: true });
  }
}

export async function undo(id = "") {
  try {
    const record = await api.undo(id);
    setStatus(`Undone: ${record.summary}`);
    changed();
  } catch (err) {
    setStatus(err.message, { isError: true });
  }
}

export async function renameEntry(entry) {
  const name = await askName({ title: `Rename ${entry.isDir ? "folder" : "file"}`, value: entry.name, confirm: "Rename" });
  if (name !== null && name !== entry.name) await perform(() => api.rename(entry.path, name));
}

export async function newFolder() {
  const name = await askName({ title: "New folder", confirm: "Create" });
  if (name !== null) await perform(() => api.mkdir(state.folder, name));
}

export const deleteEntry = (entry) => perform(() => api.trash(entry.path));

export function initActions() {
  $("#name-form").addEventListener("submit", (event) => {
    event.preventDefault();
    nameDialog.close(nameInput.value.trim());
  });
  $("#name-cancel").addEventListener("click", () => nameDialog.close(""));
  // Esc, Cancel and the form all end up here; an empty returnValue means "cancelled".
  nameDialog.addEventListener("close", () => {
    resolveName?.(nameDialog.returnValue === "" ? null : nameDialog.returnValue);
    resolveName = null;
    nameDialog.returnValue = "";
  });
  $("#newfolder-btn").addEventListener("click", newFolder);
}

// Small text buttons used by list rows.
export function actionButton(label, onClick) {
  return el("button", { className: "row-action", type: "button", onclick: onClick }, label);
}
