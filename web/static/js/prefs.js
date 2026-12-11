import { api } from "./api.js";

// Your saved settings (quick links, web shortcuts, watch-later list). The
// server owns the file; this object is the browser's copy of it.
//
// Every change goes through savePrefs, which sends the whole document to the
// server (it validates), stores what the server returns, and announces
// "prefs-changed" so whatever shows the data can redraw.

export const prefs = {
  quickLinks: [],
  shortcuts: {},
  watchLater: [],
  github: "", // your GitHub user name
  youtubeSearch: false, // true when the server has a YouTube API key
};

// A list the server left empty may arrive as null; the page wants real arrays.
function adopt(doc) {
  prefs.quickLinks = doc.quickLinks ?? [];
  prefs.shortcuts = doc.shortcuts ?? {};
  prefs.watchLater = doc.watchLater ?? [];
  prefs.github = doc.github ?? "";
  prefs.youtubeSearch = Boolean(doc.youtubeSearch);
}

export async function loadPrefs() {
  adopt(await api.settings());
}

// `change` holds only the parts to replace, e.g. { watchLater: [...] }.
export async function savePrefs(change) {
  const { quickLinks, shortcuts, watchLater, github } = { ...prefs, ...change };
  const saved = await api.saveSettings({ quickLinks, shortcuts, watchLater, github });
  adopt(saved);
  document.dispatchEvent(new Event("prefs-changed"));
}
