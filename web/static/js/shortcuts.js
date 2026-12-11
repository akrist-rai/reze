// Turning what you type into a web action. This file is pure logic with no
// page access, so it can be tested on its own (see shortcuts.test.mjs).
//
//   "yt lofi beats"      -> search YouTube      (prefix from your shortcut list)
//   "https://go.dev"     -> open that address
//   "www.example.com"    -> open that address
//   a YouTube video link -> add it to watch later
//   anything else        -> nothing (the caller decides, e.g. search files)

const SITE_NAMES = { g: "Google", yt: "YouTube", gh: "GitHub", maps: "Google Maps", w: "Wikipedia", so: "Stack Overflow" };

// Pull the 11-character video id out of a YouTube link. The server checks again;
// this copy only decides which suggestion to show.
export function youtubeId(text) {
  const input = text.trim();
  if (/^[\w-]{11}$/.test(input) && !/^[a-z]+$/.test(input)) return input; // a bare id, but not a plain word
  let url;
  try {
    url = new URL(input.includes("://") ? input : `https://${input}`);
  } catch {
    return null;
  }
  const host = url.hostname.toLowerCase().replace(/^(www|m)\./, "");
  let candidate = null;
  if (host === "youtu.be") {
    candidate = url.pathname.slice(1);
  } else if (["youtube.com", "music.youtube.com", "youtube-nocookie.com"].includes(host)) {
    const parts = url.pathname.split("/").filter(Boolean);
    candidate = url.searchParams.get("v") ?? (parts.length === 2 && ["shorts", "embed", "live", "v"].includes(parts[0]) ? parts[1] : null);
  }
  return candidate && /^[\w-]{11}$/.test(candidate) ? candidate : null;
}

// Decide what typed text means. `shortcuts` maps a prefix to a URL template
// containing "%s". Returns null when the text is not a web action.
export function resolveWeb(text, shortcuts) {
  const input = text.trim();
  if (input === "") return null;

  const id = youtubeId(input);
  if (id) return { kind: "youtube", id, label: "Add to watch later", hint: "YouTube" };

  const match = input.match(/^(\S+)\s+(.+)$/);
  if (match && Object.hasOwn(shortcuts, match[1].toLowerCase())) {
    const prefix = match[1].toLowerCase();
    const query = match[2].trim();
    return {
      kind: "open",
      url: fillTemplate(shortcuts[prefix], query),
      label: `Search ${SITE_NAMES[prefix] ?? prefix} for "${query}"`,
      hint: `${prefix} · opens in a new tab`,
    };
  }

  // Only text with an explicit scheme or "www." counts as an address. A bare
  // "report.pdf" must stay a file name, not become a website.
  if (/^https?:\/\/\S+$/i.test(input) || /^www\.\S+\.\S+$/i.test(input)) {
    const url = /^https?:\/\//i.test(input) ? input : `https://${input}`;
    return { kind: "open", url, label: `Open ${url}`, hint: "opens in a new tab" };
  }
  return null;
}

// Put the search text into the template. The replacer is a function so that
// characters like "$&" in the text are never treated as special.
export function fillTemplate(template, query) {
  return template.replace("%s", () => encodeURIComponent(query));
}
