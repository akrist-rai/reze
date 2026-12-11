import { $, el } from "./dom.js";
import { api } from "./api.js";

// The Insight block. "Analyze my code" starts a background job on the server
// and polls it; the finished report is drawn from plain data into DOM nodes.

let polling = 0;

const percent = (x) => `${Math.round(x * 100)}%`;

export async function showLastInsight() {
  try {
    const report = await api.lastInsight();
    if (report) render(report);
  } catch {
    // No saved report is not an error worth showing.
  }
}

async function run() {
  const button = $("#insight-run");
  button.disabled = true;
  say("");
  const mine = ++polling;
  try {
    const { id } = await api.runInsight();
    while (mine === polling) {
      const job = await api.job(id);
      if (job.state === "running") {
        showProgress(job.stage || "Working...", job.done, job.total);
        await new Promise((resolve) => setTimeout(resolve, 400));
        continue;
      }
      showProgress("", 0, 0);
      if (job.state === "done") render(job.result);
      else say(job.error || "The analysis failed.", true);
      return;
    }
  } catch (err) {
    showProgress("", 0, 0);
    say(err.message, true);
  } finally {
    button.disabled = false;
  }
}

function showProgress(stage, done, total) {
  const box = $("#insight-progress");
  if (!stage) {
    box.replaceChildren();
    return;
  }
  const bar = el("div", { className: "progress" }, el("span", {}));
  bar.firstChild.style.width = total > 0 ? `${Math.round((done / total) * 100)}%` : "100%";
  if (total === 0) bar.classList.add("is-busy");
  box.replaceChildren(el("p", { className: "label" }, total > 0 ? `${stage} · ${done} / ${total}` : stage), bar);
}

function say(message, isError = false) {
  const note = $("#insight-msg");
  note.textContent = message;
  note.classList.toggle("error", isError);
}

function render(report) {
  const out = $("#insight-out");
  const facts = [`${report.files.toLocaleString()} files read`];
  if (report.skipped) facts.push(`${report.skipped} skipped (binary, huge or generated)`);
  if (report.dropped?.length) facts.push(`left out, too small: ${report.dropped.join(", ")}`);
  out.replaceChildren(
    el("p", { className: "muted" }, facts.join(" · ")),
    scoreboard(report.eval),
    el("p", { className: "label" }, "What sets each project apart"),
    el("ul", { className: "term-list" }, ...(report.projects ?? []).map(projectRow)),
    ...(report.similar?.length ? [el("p", { className: "label" }, "Projects that resemble each other"), el("ul", { className: "plain-list" }, ...report.similar.map(pairRow))] : []),
  );
}

function scoreboard(ev) {
  if (!ev.models?.length) return el("p", { className: "muted" }, ev.note || "Not enough files to test.");
  const rows = [{ name: "Always guess the biggest project", accuracy: ev.baseline, baseline: true }, ...ev.models];
  return el(
    "div",
    { className: "scoreboard" },
    el("p", { className: "label" }, "Can a model tell which project a file came from?"),
    el("p", { className: "muted" }, `Trained on ${ev.train.toLocaleString()} files, tested on ${ev.test.toLocaleString()} files it never saw.`),
    ...rows.map((row) => {
      const bar = el("span", { className: "score-bar" + (row.baseline ? " is-baseline" : "") + (row.name === ev.best ? " is-best" : "") }, el("i", {}));
      bar.firstChild.style.width = percent(row.accuracy);
      return el("div", { className: "score-row" }, el("span", {}, row.name), bar, el("b", {}, percent(row.accuracy)));
    }),
    ...(ev.note ? [el("p", { className: "hint" }, ev.note)] : []),
    el("p", { className: "hint" }, "Copied or vendored files shared between projects can make these numbers look better than they really are."),
  );
}

function projectRow(p) {
  return el("li", {}, el("b", {}, p.name), el("span", { className: "muted" }, ` ${p.files} files`), el("span", { className: "chips" }, ...p.topTerms.map((t) => el("code", { className: "chip" }, t))));
}

function pairRow(pair) {
  return el("li", {}, el("span", {}, `${pair.a} ↔ ${pair.b}`), el("span", { className: "muted" }, `${percent(pair.score)} · share: ${pair.shared.join(", ")}`));
}

export function initInsight() {
  $("#insight-run").addEventListener("click", run);
}
