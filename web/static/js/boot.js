// Runs before the page is drawn, so a saved light/dark choice never flashes.
// It is a separate file (not an inline <script>) because the page's
// Content-Security-Policy refuses inline scripts.
try {
  const saved = localStorage.getItem("shin-theme");
  if (saved === "light" || saved === "dark") document.documentElement.dataset.theme = saved;
} catch (e) {
  /* storage blocked: follow the system setting */
}
