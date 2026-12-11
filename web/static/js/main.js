// Entry point: connects the modules and starts the app.
//
//   dom, api, route, state, status   small shared helpers
//   hero, overview, list             what you see on the page
//   viewer, palette, menu, organize  overlays and actions
//   keys, live                       keyboard control and live updates
//   actions, history                 rename, new folder, trash, undo and the History dialog
//   theme                            light / dark

import { $, $$ } from "./dom.js";
import { state } from "./state.js";
import { folderFromHash } from "./route.js";
import { initTheme } from "./theme.js";
import { initViewer } from "./viewer.js";
import { initListPrefs, loadFolder, setSort, setView } from "./list.js";
import { refreshOverview } from "./overview.js";
import { initOrganize } from "./organize.js";
import { initPalette } from "./palette.js";
import { initMenu } from "./menu.js";
import { initActions } from "./actions.js";
import { initKeys } from "./keys.js";
import { initDuplicates } from "./duplicates.js";
import { watchFolder } from "./live.js";
import { loadPrefs } from "./prefs.js";
import { initHome, refreshHome } from "./home.js";
import { initWatch } from "./watch.js";
import { initProjects, refreshProjects } from "./projects.js";
import { initInsight, showLastInsight } from "./insight.js";
import { initShortcutsEditor } from "./shortcuts-editor.js";
import { initHistory } from "./history.js";
import { api } from "./api.js";

// Show the right modifier key on each platform.
if (/Mac|iPhone|iPad/.test(navigator.platform)) {
  $$("kbd").forEach((key) => {
    if (key.textContent === "Ctrl K") key.textContent = "\u2318 K";
  });
}

initTheme();
initListPrefs();
initViewer();
initOrganize();
initPalette();
initMenu();
initActions();
initHistory();
initKeys();
initDuplicates();
initHome();
initWatch();
initProjects();
initInsight();
initShortcutsEditor();

$("#sort").addEventListener("change", (event) => setSort(event.target.value));
$$("[data-view]").forEach((button) => button.addEventListener("click", () => setView(button.dataset.view)));

// Folder links ("#/photos") change what is shown. Section links ("#files")
// only scroll, and folderFromHash() returns null for them.
function onRoute() {
  const folder = folderFromHash();
  if (folder === null) return;
  state.folder = folder;
  watchFolder(folder);
  loadFolder();
  refreshHome();
}
window.addEventListener("hashchange", onRoute);

// Any module can announce that files changed; the page then refreshes itself.
let changeTimer;
document.addEventListener("files-changed", () => {
  clearTimeout(changeTimer);
  changeTimer = setTimeout(() => { // the live stream may say the same thing; refresh once
    loadFolder({ keepStatus: true });
    refreshOverview();
    refreshHome();
  }, 150);
});

async function start() {
  try {
    state.readOnly = (await api.config()).readOnly;
  } catch {
    // Without the config we assume the safe default and show the edit controls
    // only if the server later accepts them.
  }
  if (state.readOnly) $$("#organize-btn, #newfolder-btn").forEach((button) => (button.hidden = true));
  try {
    await loadPrefs();
  } catch {
    // Without settings the start page simply has no links or shortcuts.
  }
  state.folder = folderFromHash() ?? "";
  watchFolder(state.folder);
  loadFolder();
  refreshOverview();
  refreshHome();
  showLastInsight();
}
start();
