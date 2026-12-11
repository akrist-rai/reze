import { $, el } from "./dom.js";
import { api } from "./api.js";
import { state } from "./state.js";
import { loadFolder } from "./list.js";
import { refreshOverview } from "./overview.js";
import { setStatus } from "./status.js";
import { undo } from "./actions.js";

// "Organize this folder": preview the moves, then apply them.
// The server plans twice (once to preview, once to apply) so the browser can
// never ask it to move arbitrary files; it only ever names a folder.

const dialog = $("#organize-dialog");

export async function openOrganizeDialog() {
  try {
    const plan = await api.previewOrganize(state.folder);
    if (plan.moves.length === 0) {
      setStatus("Nothing to organize in this folder.");
      return;
    }
    $("#organize-summary").textContent = `${plan.moves.length} files will be sorted into category folders:`;
    $("#organize-moves").replaceChildren(
      ...plan.moves.map((move) =>
        el("li", {}, move.from.split("/").pop(), el("span", { className: "arrow" }, " → "), `${move.category}/`),
      ),
    );
    dialog.showModal();
  } catch (err) {
    setStatus(err.message, { isError: true });
  }
}

async function confirmOrganize() {
  const button = $("#organize-confirm");
  button.disabled = true; // a double click must not run it twice
  try {
    const report = await api.applyOrganize(state.folder);
    dialog.close();

    const failed = report.failed.length;
    setStatus(
      failed === 0 ? `Moved ${report.moved.length} files.` : `Moved ${report.moved.length} files, ${failed} failed.`,
      { isError: failed > 0, onUndo: report.recordId ? () => undo(report.recordId) : null },
    );
    await Promise.all([loadFolder({ keepStatus: true }), refreshOverview()]);
  } catch (err) {
    dialog.close();
    setStatus(err.message, { isError: true });
  } finally {
    button.disabled = false;
  }
}

export function initOrganize() {
  $("#organize-btn").addEventListener("click", openOrganizeDialog);
  $("#organize-cancel").addEventListener("click", () => dialog.close());
  $("#organize-confirm").addEventListener("click", confirmOrganize);
}
