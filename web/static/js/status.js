import { $, el } from "./dom.js";

// The small line of text above the file list ("Moved 3 files.", errors...).
//
// Pass { onUndo } to add an Undo button next to the message: the pattern
// phones use, where an action happens at once and can be taken back.
// Pass { action: { label, run } } for any other button, such as "Refresh".
export function setStatus(message, { isError = false, onUndo = null, action = null } = {}) {
  const status = $("#status");
  status.replaceChildren(message);
  status.classList.toggle("error", isError);
  const button = onUndo ? { label: "Undo", run: onUndo } : action;
  if (button) status.append(el("button", { className: "status-undo", type: "button", onclick: button.run }, button.label));
}
