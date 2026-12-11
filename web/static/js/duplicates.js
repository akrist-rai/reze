import { $, el, formatBytes, count } from "./dom.js";
import { api, fileURL } from "./api.js";
import { state } from "./state.js";

// The duplicate finder dialog. The server scans in the background; we start
// the job, then ask for its progress a few times a second until it finishes.
// Trashing a copy uses the normal (undoable) trash action.

const dialog = $("#dupes-dialog");
const body = $("#dupes-body");
let jobId = null;
let polling = 0; // incremented to make an older polling loop stop

export async function openDuplicates() {
  dialog.showModal();
  const folder = state.folder;
  $("#dupes-scope").textContent = folder === "" ? "everything shared" : `${folder}/ and everything below it`;
  body.replaceChildren(progressView("Starting...", 0, 0));

  const myPoll = ++polling;
  try {
    const { id } = await api.scanDuplicates(folder);
    jobId = id;
    while (myPoll === polling) {
      const job = await api.job(id);
      if (myPoll !== polling) return;
      if (job.state === "running") {
        body.replaceChildren(progressView(job.stage || "Working...", job.done, job.total));
        await new Promise((resolve) => setTimeout(resolve, 300));
        continue;
      }
      if (job.state === "done") showGroups(job.result ?? []);
      else if (job.state === "cancelled") body.replaceChildren(el("p", { className: "muted" }, "Scan cancelled."));
      else body.replaceChildren(el("p", { className: "muted" }, job.error || "The scan failed."));
      return;
    }
  } catch (err) {
    body.replaceChildren(el("p", { className: "muted" }, err.message));
  }
}

function progressView(stage, done, total) {
  const percent = total > 0 ? Math.round((done / total) * 100) : 0;
  const bar = el("div", { className: "progress" }, el("span", {}));
  bar.firstChild.style.width = `${percent}%`;
  return el("div", {}, el("p", { className: "label" }, total > 0 ? `${stage} \u00b7 ${done} / ${total}` : stage), bar);
}

function showGroups(groups) {
  if (groups.length === 0) {
    body.replaceChildren(el("p", {}, "No duplicates found. Every file here is unique."));
    return;
  }
  const wasted = groups.reduce((sum, g) => sum + g.wasted, 0);
  body.replaceChildren(
    el("p", { className: "dupes-summary" }, `${count(groups.length, "set")} of identical files. Keeping one copy of each frees ${formatBytes(wasted)}.`),
    ...groups.map(groupView),
  );
}

function groupView(group) {
  const list = el("ul", { className: "dupes-files" });
  const rows = group.files.map((path) => fileRow(path, group, list));
  list.append(...rows.map((r) => r.node));

  const keepFirst = el(
    "button",
    {
      className: "btn", type: "button", hidden: state.readOnly,
      onclick: async (event) => {
        event.target.disabled = true;
        for (const r of rows.slice(1)) await r.trash(); // sequential: each one is its own undoable step
      },
    },
    "Keep first, trash the rest",
  );
  return el(
    "section",
    { className: "dupes-group" },
    el("div", { className: "dupes-head" }, el("p", { className: "label" }, `${group.files.length} copies \u00b7 ${formatBytes(group.size)} each`), keepFirst),
    list,
  );
}

// One file inside a group: its path, an Open link, and Trash (then Undo).
function fileRow(path, group, list) {
  const status = el("span", { className: "muted" });
  const action = el("button", { className: "row-action row-action--danger", type: "button", hidden: state.readOnly }, "Trash");
  const node = el("li", {}, el("a", { href: fileURL(path), target: "_blank", rel: "noopener" }, path), status, action);

  let recordId = null;
  async function trash() {
    try {
      const record = await api.trash(path);
      recordId = record.id;
      node.classList.add("is-trashed");
      status.textContent = "In trash";
      action.textContent = "Undo";
      action.classList.remove("row-action--danger");
      document.dispatchEvent(new Event("files-changed"));
    } catch (err) {
      status.textContent = err.message;
    }
  }
  async function restore() {
    try {
      await api.undo(recordId);
      node.classList.remove("is-trashed");
      status.textContent = "";
      action.textContent = "Trash";
      action.classList.add("row-action--danger");
      recordId = null;
      document.dispatchEvent(new Event("files-changed"));
    } catch (err) {
      status.textContent = err.message;
    }
  }
  action.addEventListener("click", () => (recordId ? restore() : trash()));
  return { node, trash: () => (recordId ? Promise.resolve() : trash()) };
}

export function initDuplicates() {
  $("#dupes-close").addEventListener("click", () => dialog.close());
  $("#dupes-open").addEventListener("click", () => { $("#menu").close(); openDuplicates(); });
  // Closing the dialog stops polling and cancels a scan that is still running.
  dialog.addEventListener("close", () => {
    polling++;
    if (jobId) api.cancelJob(jobId).catch(() => {});
    jobId = null;
  });
}
