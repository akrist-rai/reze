import { $, el, formatBytes, formatDate } from "./dom.js";
import { renderMarkdown } from "./markdown.js";
import { renderTable } from "./csv.js";
import { api, fileURL } from "./api.js";
import { showSimilar } from "./similar.js";

// The full-screen file viewer.
//
// It is given a list of files and a starting position, so it works the same
// whether you opened a file from the list, the "largest files" section or the
// command palette. It does not know where the list came from.

const viewer = $("#viewer");
const stage = $("#viewer-stage");

let items = [];       // the files we can step through
let position = -1;    // index into items
let loadId = 0;       // lets us ignore answers for a file the user already left
let current = null;   // the preview info of the file on screen
let showSource = false; // Markdown files: rendered view (false) or raw source (true)

export function openViewer(list, startIndex) {
  if (startIndex < 0 || startIndex >= list.length) return;
  items = list;
  position = startIndex;
  if (!viewer.open) viewer.showModal();
  showCurrent();
}

// Used as a link's onclick: a plain click opens the viewer, while
// Ctrl/Cmd/Shift-click and middle-click keep their normal browser meaning.
export function openFromClick(event, list, entry) {
  if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey) return;
  event.preventDefault();
  openViewer(list, list.findIndex((file) => file.path === entry.path));
}

function step(delta) {
  const next = position + delta;
  if (next < 0 || next >= items.length) return;
  position = next;
  showCurrent();
}

async function showCurrent() {
  const entry = items[position];
  const myId = ++loadId;

  $("#viewer-title").textContent = entry.name;
  $("#viewer-count").textContent = `${position + 1} / ${items.length}`;
  $("#viewer-open").href = fileURL(entry.path);
  $("#viewer-download").href = fileURL(entry.path, { download: true });
  $("#viewer-prev").hidden = position === 0;
  $("#viewer-next").hidden = position === items.length - 1;
  $("#viewer-mode").hidden = true;
  $("#viewer-similar").hidden = true;
  $("#viewer-related").replaceChildren();
  $("#viewer-info").replaceChildren();
  showMessage("Loading...");

  try {
    const info = await api.preview(entry.path);
    if (myId !== loadId) return; // the user already moved on
    current = info;
    showSource = false;
    renderBody(info);
    renderInfo(info);
    $("#viewer-similar").hidden = !info.text; // only source and text files have words to compare
  } catch (err) {
    if (myId !== loadId) return;
    showMessage(err.message);
  }
}

// Empty the stage. Playing media is paused first so sound never outlives its file.
function clearStage() {
  stage.querySelectorAll("video, audio").forEach((media) => media.pause());
  stage.replaceChildren();
}

function showMessage(text) {
  clearStage();
  stage.append(el("p", { className: "viewer-msg" }, text));
}

// One branch per kind of file. The server decided the kind; we only draw it.
function renderBody(info) {
  const url = fileURL(info.path);
  clearStage();

  switch (info.kind) {
    case "image": {
      const img = el("img", { className: "viewer-img", src: url, alt: info.name });
      img.addEventListener("click", () => img.classList.toggle("is-actual")); // fit <-> full size
      stage.append(img);
      stage.append(el("p", { className: "viewer-hint" }, "Click the image to zoom"));
      break;
    }
    case "video":
      stage.append(el("video", { className: "viewer-media", src: url, controls: true }));
      break;
    case "audio":
      stage.append(
        el("div", { className: "viewer-center" }, el("p", { className: "viewer-msg" }, info.name), el("audio", { src: url, controls: true })),
      );
      break;
    case "pdf":
      stage.append(el("iframe", { className: "viewer-frame", src: url, title: info.name }));
      break;
    case "text":
      stage.append(textView(info));
      break;
    default:
      stage.append(
        el(
          "div",
          { className: "viewer-center" },
          el("p", { className: "viewer-msg" }, "There is no preview for this type of file."),
          el("a", { className: "btn", href: fileURL(info.path, { download: true }) }, "Download"),
        ),
      );
  }
}

// The details strip under the stage: type, size, date, plus whatever is
// specific to the kind of file (pixels for images, lines for text).
function renderInfo(info) {
  const facts = [
    ["Type", info.mime],
    ["Size", formatBytes(info.size)],
    ["Modified", formatDate(info.modified)],
  ];
  if (info.image) facts.push(["Dimensions", `${info.image.width} \u00d7 ${info.image.height} px`]);
  if (info.text) facts.push(["Lines", info.text.content.split("\n").length.toLocaleString() + (info.text.truncated ? "+" : "")]);
  $("#viewer-info").replaceChildren(
    ...facts.map(([name, value]) => el("div", {}, el("dt", {}, name), el("dd", {}, value))),
  );
}

// Text files pick a presentation from their extension: Markdown is rendered,
// CSV becomes a table, JSON is pretty-printed, everything else is code with line numbers.
function textView(info) {
  const { content, language, truncated } = info.text;
  let body;

  if (language === "md" && !showSource) {
    body = el("div", { className: "viewer-text viewer-doc" }, renderMarkdown(content));
  } else if ((language === "csv" || language === "tsv") && !showSource) {
    body = el("div", { className: "viewer-text" }, renderTable(content, language === "tsv" ? "\t" : ","));
  } else {
    body = el("div", { className: "viewer-text" }, codeView(prettyJSON(info.text)));
  }

  const toggle = $("#viewer-mode");
  const switchable = ["md", "csv", "tsv"].includes(language);
  toggle.hidden = !switchable;
  toggle.textContent = showSource ? "View rendered" : "View source";

  if (truncated) {
    body.append(
      el("p", { className: "viewer-note" }, `Showing the first part of this file (${formatBytes(info.size)} in total). Download it to read the rest.`),
    );
  }
  return body;
}

function prettyJSON({ content, language, truncated }) {
  if (language !== "json" || truncated) return content;
  try {
    return JSON.stringify(JSON.parse(content), null, 2);
  } catch {
    return content; // not valid JSON after all: show it exactly as it is
  }
}

// Source with a line-number gutter. The numbers are CSS-generated from a
// <ol>, so selecting and copying the code does not copy the numbers.
function codeView(content) {
  const lines = content.replace(/\n$/, "").split("\n");
  return el("ol", { className: "code" }, ...lines.map((line) => el("li", {}, el("code", {}, line || " "))));
}

export function initViewer() {
  $("#viewer-close").addEventListener("click", () => viewer.close());
  $("#viewer-prev").addEventListener("click", () => step(-1));
  $("#viewer-next").addEventListener("click", () => step(1));
  $("#viewer-similar").addEventListener("click", () => showSimilar(items[position].path, $("#viewer-related")));
  $("#viewer-mode").addEventListener("click", () => {
    showSource = !showSource;
    renderBody(current);
  });

  viewer.addEventListener("keydown", (event) => {
    if (event.target.matches("video, audio")) return; // arrow keys scrub media instead
    if (event.key === " ") { event.preventDefault(); viewer.close(); } // Space toggles, like Quick Look
    if (event.key === "ArrowLeft") step(-1);
    if (event.key === "ArrowRight") step(1);
  });
  viewer.addEventListener("close", clearStage); // Esc and the Close button both land here
}
