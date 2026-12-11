import { $, el, formatBytes } from "./dom.js";
import { api, fileURL } from "./api.js";
import { state } from "./state.js";
import { prefs, savePrefs } from "./prefs.js";
import { folderLink } from "./route.js";
import { openViewer } from "./viewer.js";
import { resolveWeb } from "./shortcuts.js";
import { addVideoFromText } from "./watch.js";
import { setStatus } from "./status.js";
import { refreshProjects } from "./projects.js";

// The start page: a web search box, your quick links, your folders and the
// files you changed most recently. It only shows at the top level (Home).

let editing = false;
let recent = [];
let folders = [];

// Letter badges get a stable colour from the title, so links are easy to tell apart.
function badgeColour(text) {
  let hash = 0;
  for (const ch of text) hash = (hash * 31 + ch.charCodeAt(0)) % 360;
  return `hsl(${hash} 55% 42%)`;
}

export async function refreshHome() {
  const atHome = state.folder === "";
  $("#start").hidden = !atHome;
  if (!atHome) return;
  refreshProjects(); // runs alongside the rest; it shows its own errors
  try {
    const [top, newest] = await Promise.all([api.list("", { sort: "name-asc" }), api.recent(8)]);
    folders = top.entries.filter((entry) => entry.isDir).slice(0, 12);
    recent = newest;
  } catch {
    folders = [];
    recent = [];
  }
  renderHome();
}

function renderHome() {
  renderLinks();
  renderFolders();
  renderRecent();
}

function renderLinks() {
  const tiles = prefs.quickLinks.map((link, index) => {
    const anchor = el(
      "a",
      { className: "link-tile", href: link.url, target: "_blank", rel: "noopener noreferrer" },
      el("span", { className: "link-badge" }, link.title.slice(0, 1).toUpperCase()),
      el("span", { className: "link-title" }, link.title),
    );
    anchor.firstChild.style.background = badgeColour(link.title);
    if (!editing) return el("li", {}, anchor);
    const remove = el("button", { className: "link-remove", type: "button", ariaLabel: `Remove ${link.title}`, onclick: () => removeLink(index) }, "×");
    return el("li", { className: "is-editing" }, anchor, remove);
  });
  $("#quick-links").replaceChildren(...tiles);
  $("#link-form").hidden = !editing;
  $("#start-edit").textContent = editing ? "Done" : "Edit links";
}

function renderFolders() {
  $("#home-folders").replaceChildren(
    ...(folders.length === 0
      ? [el("li", { className: "muted" }, "No folders yet.")]
      : folders.map((folder) => el("li", {}, el("a", { href: folderLink(folder.path) }, `${folder.name}/`)))),
  );
}

function renderRecent() {
  $("#home-recent").replaceChildren(
    ...(recent.length === 0
      ? [el("li", { className: "muted" }, "Nothing changed recently.")]
      : recent.map((file) => {
          const link = el("a", { href: fileURL(file.path), target: "_blank", rel: "noopener", onclick: (event) => openRecent(event, file) }, file.name);
          return el("li", {}, link, el("span", { className: "muted" }, `${file.path.includes("/") ? file.path.slice(0, file.path.lastIndexOf("/")) + " · " : ""}${formatBytes(file.size)}`));
        })),
  );
}

// A plain click opens the in-page viewer on the recent list; Ctrl/Cmd-click keeps its normal meaning.
function openRecent(event, file) {
  if (event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey) return;
  event.preventDefault();
  openViewer(recent, recent.indexOf(file));
}

async function removeLink(index) {
  try {
    await savePrefs({ quickLinks: prefs.quickLinks.filter((_, i) => i !== index) });
  } catch (err) {
    setStatus(err.message, { isError: true });
  }
}

async function addLink(event) {
  event.preventDefault();
  const title = $("#link-title").value.trim();
  let url = $("#link-url").value.trim();
  if (url && !/^[a-z][a-z0-9+.-]*:/i.test(url)) url = `https://${url}`; // "go.dev" -> "https://go.dev"
  try {
    await savePrefs({ quickLinks: [...prefs.quickLinks, { title, url }] });
    event.target.reset();
    $("#link-title").focus();
  } catch (err) {
    setStatus(err.message, { isError: true });
  }
}

// The big search box: a shortcut or address opens in a new tab, a YouTube link
// goes to watch later, and anything else is a Google search.
function submitWebSearch(event) {
  event.preventDefault();
  const text = $("#web-input").value.trim();
  if (!text) return;
  const action = resolveWeb(text, prefs.shortcuts);
  if (action?.kind === "youtube") {
    addVideoFromText(text);
  } else if (action) {
    window.open(action.url, "_blank", "noopener,noreferrer");
  } else if (prefs.shortcuts.g) {
    window.open(prefs.shortcuts.g.replace("%s", () => encodeURIComponent(text)), "_blank", "noopener,noreferrer");
  }
  $("#web-input").value = "";
}

export function initHome() {
  $("#web-form").addEventListener("submit", submitWebSearch);
  $("#link-form").addEventListener("submit", addLink);
  $("#start-edit").addEventListener("click", () => {
    editing = !editing;
    renderLinks();
  });
  document.addEventListener("prefs-changed", renderLinks);
}
