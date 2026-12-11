// Run with: node --test web/static/js/
import assert from "node:assert/strict";
import { test } from "node:test";
import { fillTemplate, resolveWeb, youtubeId } from "./shortcuts.js";

const shortcuts = {
  g: "https://www.google.com/search?q=%s",
  yt: "https://www.youtube.com/results?search_query=%s",
};
const ID = "dQw4w9WgXcQ";

test("youtubeId understands the common link shapes", () => {
  for (const link of [
    ID,
    `https://www.youtube.com/watch?v=${ID}&t=5s`,
    `https://youtu.be/${ID}?si=x`,
    `youtu.be/${ID}`,
    `https://m.youtube.com/watch?v=${ID}`,
    `https://www.youtube.com/shorts/${ID}`,
    `https://www.youtube-nocookie.com/embed/${ID}`,
  ]) {
    assert.equal(youtubeId(link), ID, link);
  }
});

test("youtubeId rejects look-alikes and plain words", () => {
  for (const text of ["", "holidayword", "elevenchars", `https://evil.example/watch?v=${ID}`, `https://youtube.com.evil.example/watch?v=${ID}`, "https://www.youtube.com/", `https://youtu.be/${ID}x`]) {
    assert.equal(youtubeId(text), null, text);
  }
});

test("prefix shortcuts build an encoded search address", () => {
  const action = resolveWeb("yt lofi beats & rain", shortcuts);
  assert.equal(action.kind, "open");
  assert.equal(action.url, "https://www.youtube.com/results?search_query=lofi%20beats%20%26%20rain");
  assert.match(action.label, /YouTube/);
});

test("prefixes are case-insensitive and need a search term", () => {
  assert.equal(resolveWeb("G cats", shortcuts).url, "https://www.google.com/search?q=cats");
  assert.equal(resolveWeb("g", shortcuts), null);
  assert.equal(resolveWeb("zz cats", shortcuts), null);
});

test("special replacement patterns in the query stay literal", () => {
  assert.equal(fillTemplate("https://a.com/?q=%s", "$& $1 $$"), "https://a.com/?q=%24%26%20%241%20%24%24");
});

test("only explicit addresses are opened; file names are not websites", () => {
  assert.equal(resolveWeb("https://go.dev/doc", shortcuts).url, "https://go.dev/doc");
  assert.equal(resolveWeb("www.example.com", shortcuts).url, "https://www.example.com");
  for (const name of ["report.pdf", "notes.txt", "holiday", "javascript:alert(1)", "ftp://x.com/a"]) {
    assert.equal(resolveWeb(name, shortcuts), null, name);
  }
});

test("a YouTube link wins over a plain address", () => {
  assert.equal(resolveWeb(`https://www.youtube.com/watch?v=${ID}`, shortcuts).kind, "youtube");
});

test("a prototype name is not a shortcut", () => {
  assert.equal(resolveWeb("constructor hello", shortcuts), null);
});
