import { $, el, formatDate } from "./dom.js";
import { api } from "./api.js";
import { prefs, savePrefs } from "./prefs.js";
import { folderLink } from "./route.js";

// The Projects block: your GitHub repositories (if you saved a user name)
// joined with the git projects found on disk. A repository with a local copy
// links to its folder; one without is marked "not cloned".

const SHOW_FIRST = 12;
let showAll = false;
let cards = [];

export async function refreshProjects() {
  $("#gh-user").value = prefs.github;
  const [local, remote] = await Promise.allSettled([api.projects(), prefs.github ? api.githubRepos() : Promise.resolve(null)]);

  const localList = local.status === "fulfilled" ? local.value : [];
  const repos = remote.status === "fulfilled" && remote.value ? remote.value.repos : [];
  say(remote.status === "rejected" ? remote.reason.message : "", remote.status === "rejected");

  cards = mergeProjects(localList, repos);
  render();
}

// One list of cards. Pure data in, plain objects out: easy to reason about.
export function mergeProjects(localList, repos) {
  const bySlug = new Map(localList.filter((p) => p.github).map((p) => [p.github.toLowerCase(), p]));
  const used = new Set();
  const out = [];
  for (const repo of repos) {
    const copy = bySlug.get(repo.fullName.toLowerCase());
    if (copy) used.add(copy.path);
    out.push({
      title: repo.name, text: repo.description, language: repo.language, stars: repo.stars,
      when: repo.pushed, webURL: repo.url, folder: copy ? copy.path : null, isPrivate: repo.private, isFork: repo.fork,
      state: copy ? "on disk" : "not cloned",
    });
  }
  for (const p of localList) {
    if (used.has(p.path)) continue;
    out.push({
      title: p.name, text: p.remote || "no remote", language: p.languages[0]?.name ?? "", stars: null,
      when: null, webURL: null, folder: p.path, state: "local only", branch: p.branch,
    });
  }
  return out;
}

function render() {
  const visible = showAll ? cards : cards.slice(0, SHOW_FIRST);
  $("#project-list").replaceChildren(
    ...(cards.length === 0
      ? [el("li", { className: "muted" }, prefs.github ? "No projects found yet." : "Save your GitHub username to list your repositories. Git projects inside this folder show up on their own.")]
      : visible.map(card)),
  );
  const more = $("#project-more");
  more.hidden = cards.length <= SHOW_FIRST;
  more.textContent = showAll ? "Show fewer" : `Show all ${cards.length}`;
}

function card(c) {
  const facts = [c.language, c.stars != null ? `★ ${c.stars}` : "", c.when ? `pushed ${formatDate(c.when)}` : "", c.branch ? `branch ${c.branch}` : ""].filter(Boolean);
  const actions = [];
  if (c.folder !== null) actions.push(el("a", { className: "row-action", href: folderLink(c.folder) }, "Open folder"));
  if (c.webURL) actions.push(el("a", { className: "row-action", href: c.webURL, target: "_blank", rel: "noopener noreferrer" }, "GitHub"));
  return el(
    "li",
    { className: "project-card" },
    el("div", { className: "project-top" }, el("b", {}, c.title), el("span", { className: `pill pill--${c.state.replace(" ", "-")}` }, c.state)),
    el("p", { className: "project-text" }, c.text || "No description."),
    el("p", { className: "muted project-facts" }, facts.join(" · ")),
    el("div", { className: "project-actions" }, ...actions),
  );
}

function say(message, isError = false) {
  const note = $("#gh-msg");
  note.textContent = message;
  note.classList.toggle("error", isError);
}

export function initProjects() {
  $("#gh-form").addEventListener("submit", async (event) => {
    event.preventDefault();
    try {
      await savePrefs({ github: $("#gh-user").value.trim() });
      say("Looking up your repositories...");
      await refreshProjects();
    } catch (err) {
      say(err.message, true);
    }
  });
  $("#project-more").addEventListener("click", () => {
    showAll = !showAll;
    render();
  });
}
