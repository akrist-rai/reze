import { $ } from "./dom.js";
import { state } from "./state.js";
import { setStatus } from "./status.js";
import { loadFolder } from "./list.js";

// Live updates: the server tells us when the folder we are looking at
// changes, and the list refreshes itself. It uses EventSource, the browser's
// built-in client for Server-Sent Events, which also reconnects on its own.

const PAGE = 200; // the server's page size
let source = null;
let watching = null; // the folder the open stream belongs to
let timer;

export function watchFolder(folder) {
  if (folder === watching && source) return;
  source?.close();
  watching = folder;

  source = new EventSource(`/api/events?path=${encodeURIComponent(folder)}`);
  source.onopen = () => setLive(true);
  source.onerror = () => setLive(false); // EventSource will retry by itself
  source.addEventListener("changed", () => {
    clearTimeout(timer);
    timer = setTimeout(refresh, 200); // several changes at once cause one refresh
  });
}

function refresh() {
  // After scrolling through many pages, reloading would throw the loaded
  // pages away and jump the list back to the top. Offer a button instead.
  if (state.entries.length > PAGE) {
    setStatus("This folder changed.", { action: { label: "Refresh", run: () => loadFolder({ keepStatus: false }) } });
    return;
  }
  loadFolder({ keepStatus: true });
}

function setLive(on) {
  $("#live").hidden = !on;
}
