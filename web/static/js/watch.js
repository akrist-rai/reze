import { $, el } from "./dom.js";
import { api } from "./api.js";
import { prefs, savePrefs } from "./prefs.js";
import { youtubeId } from "./shortcuts.js";

// The watch-later panel: a queue of YouTube videos and YouTube's own embedded
// player. We never touch YouTube's page: the official embed (served from
// youtube-nocookie.com, the privacy-friendlier address) is the supported way
// to play a video inside another page.

let playing = null; // the id currently in the player

function say(message, isError = false) {
  const note = $("#watch-msg");
  note.textContent = message;
  note.classList.toggle("error", isError);
}

export function play(id) {
  playing = id;
  const frame = el("iframe", {
    className: "watch-frame",
    src: `https://www.youtube-nocookie.com/embed/${encodeURIComponent(id)}?rel=0&autoplay=1`,
    title: "YouTube video player",
    allow: "autoplay; encrypted-media; picture-in-picture; fullscreen",
    referrerPolicy: "strict-origin-when-cross-origin",
  });
  $("#watch-player").replaceChildren(frame);
  renderQueue();
}

function renderQueue() {
  const list = $("#watch-queue");
  if (prefs.watchLater.length === 0) {
    list.replaceChildren(el("li", { className: "muted" }, "Your watch-later list is empty."));
    return;
  }
  list.replaceChildren(
    ...prefs.watchLater.map((video) => {
      const row = el(
        "li",
        { className: "watch-item" + (video.id === playing ? " is-playing" : "") },
        videoButton(video, () => play(video.id)),
        el("button", { className: "row-action row-action--danger", type: "button", onclick: () => remove(video.id) }, "Remove"),
      );
      return row;
    }),
  );
}

// A thumbnail and title that act as one button.
function videoButton(video, onClick) {
  return el(
    "button",
    { className: "watch-pick", type: "button", onclick: onClick },
    el("img", { src: video.thumb, alt: "", loading: "lazy", width: 96, height: 54 }),
    el("span", {}, video.title || video.id),
  );
}

async function remove(id) {
  try {
    await savePrefs({ watchLater: prefs.watchLater.filter((v) => v.id !== id) });
    if (id === playing) {
      playing = null;
      $("#watch-player").replaceChildren(el("p", { className: "muted" }, "Pick a video from your list."));
    }
  } catch (err) {
    say(err.message, true);
  }
}

async function add(video) {
  if (prefs.watchLater.some((v) => v.id === video.id)) {
    say("Already in your list.");
    return;
  }
  await savePrefs({ watchLater: [...prefs.watchLater, video] });
  say(`Added: ${video.title}`);
}

// Used by the paste box, the start page search box and Ctrl+K.
export async function addVideoFromText(text) {
  if (!youtubeId(text)) {
    say("That does not look like a YouTube video link.", true);
    return;
  }
  document.getElementById("watch")?.scrollIntoView({ behavior: "smooth", block: "center" });
  say("Looking it up...");
  try {
    const video = await api.resolveVideo(text);
    await add(video);
    if (!playing) play(video.id);
  } catch (err) {
    say(err.message, true);
  }
}

async function search(event) {
  event.preventDefault();
  const query = $("#watch-q").value.trim();
  if (!query) return;
  say("Searching...");
  try {
    const videos = await api.searchVideos(query);
    say(videos.length === 0 ? "No results." : "");
    $("#watch-results").replaceChildren(
      ...videos.map((video) =>
        el(
          "li",
          { className: "watch-item" },
          videoButton(video, () => play(video.id)),
          el("button", { className: "row-action", type: "button", onclick: () => add(video).catch((err) => say(err.message, true)) }, "Save"),
        ),
      ),
    );
  } catch (err) {
    say(err.message, true);
  }
}

function renderSearchBox() {
  $("#watch-search").hidden = !prefs.youtubeSearch;
  $("#watch-nokey").hidden = prefs.youtubeSearch;
}

export function initWatch() {
  $("#watch-add").addEventListener("submit", async (event) => {
    event.preventDefault();
    const input = $("#watch-url");
    await addVideoFromText(input.value);
    input.value = "";
  });
  $("#watch-search").addEventListener("submit", search);
  document.addEventListener("prefs-changed", () => { renderQueue(); renderSearchBox(); });
  renderQueue();
  renderSearchBox();
  $("#watch-player").replaceChildren(el("p", { className: "muted" }, "Paste a YouTube link to start."));
}
