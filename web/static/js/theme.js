import { $$, store } from "./dom.js";

// Light/dark mode. With no saved choice the page follows the operating
// system (the CSS handles that); once you pick one, it is stored and wins.

const KEY = "shin-theme";

export function currentTheme() {
  const explicit = document.documentElement.dataset.theme;
  if (explicit) return explicit;
  return matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
}

export function toggleTheme() {
  setTheme(currentTheme() === "dark" ? "light" : "dark");
}

function setTheme(name) {
  document.documentElement.dataset.theme = name;
  store.set(KEY, name);
  syncSwitches();
}

// Every switch in the page that controls dark mode is marked data-theme-switch.
function syncSwitches() {
  $$("[data-theme-switch]").forEach((button) => {
    button.setAttribute("aria-checked", String(currentTheme() === "dark"));
  });
}

export function initTheme() {
  const saved = store.get(KEY);
  if (saved === "light" || saved === "dark") document.documentElement.dataset.theme = saved;
  $$("[data-theme-switch]").forEach((button) => button.addEventListener("click", toggleTheme));
  syncSwitches();
}
