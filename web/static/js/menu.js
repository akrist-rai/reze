import { $, el } from "./dom.js";
import { api } from "./api.js";
import { folderLink } from "./route.js";

// The full-screen menu: section links, the top-level folders, dark mode and
// a keyboard cheat sheet. The folder list is fetched each time it opens, so it
// is never out of date.

const menu = $("#menu");

async function openMenu() {
  menu.showModal();
  try {
    const data = await api.list("");
    const folders = data.entries.filter((entry) => entry.isDir);
    $("#menu-folders").replaceChildren(
      ...(folders.length === 0
        ? [el("li", { className: "muted" }, "No folders yet.")]
        : folders.map((folder) => el("li", {}, el("a", { href: folderLink(folder.path) }, `${folder.name}/`)))),
    );
  } catch {
    $("#menu-folders").replaceChildren(el("li", { className: "muted" }, "Could not load folders."));
  }
}

export function initMenu() {
  $("#menu-open").addEventListener("click", openMenu);
  $("#menu-close").addEventListener("click", () => menu.close());
  // Following any link inside the menu closes it; the browser still navigates.
  menu.addEventListener("click", (event) => {
    if (event.target.closest("a")) menu.close();
  });
}
