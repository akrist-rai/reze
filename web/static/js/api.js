// Everything that talks to the Go server lives here.
// Every call goes through request(), so error handling exists exactly once.

async function request(url, options) {
  const response = await fetch(url, options);
  const body = await response.json();
  if (!response.ok) {
    throw new Error(body.error || response.statusText);
  }
  return body;
}

// POST a small JSON body.
function post(url, body) {
  return request(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
}

export const api = {
  scanDuplicates: (path) => post("/api/duplicates/scan", { path }),
  job: (id) => request(`/api/jobs/${id}`),
  cancelJob: (id) => post(`/api/jobs/${id}/cancel`, {}),
  settings: () => request("/api/settings"),
  saveSettings: (doc) => request("/api/settings", { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(doc) }),
  recent: (limit = 8) => request(`/api/recent?limit=${limit}`),
  resolveVideo: (url) => post("/api/youtube/resolve", { url }),
  searchVideos: (q) => request(`/api/youtube/search?q=${encodeURIComponent(q)}`),
  projects: () => request("/api/projects"),
  githubRepos: () => request("/api/github/repos"),
  runInsight: () => post("/api/insight/run", {}),
  lastInsight: () => request("/api/insight/last"),
  related: (path) => request(`/api/insight/related?path=${encodeURIComponent(path)}&k=6`),
  config: () => request("/api/config"),
  history: () => request("/api/history"),
  rename: (path, name) => post("/api/rename", { path, name }),
  mkdir: (path, name) => post("/api/mkdir", { path, name }),
  trash: (path) => post("/api/trash", { path }),
  undo: (id = "") => post("/api/undo", { id }),
  // One page of a folder. Sorting and filtering happen on the server, so a
  // folder with 50,000 files never has to be downloaded whole.
  list: (path, { sort = "", category = "", cursor = "" } = {}) => {
    const params = new URLSearchParams({ path });
    if (sort) params.set("sort", sort);
    if (category) params.set("category", category);
    if (cursor) params.set("cursor", cursor);
    return request(`/api/list?${params}`);
  },
  stats: () => request("/api/stats"),
  search: (query) => request(`/api/search?q=${encodeURIComponent(query)}`),
  preview: (path) => request(`/api/preview?path=${encodeURIComponent(path)}`),
  previewOrganize: (path) => request(`/api/organize/preview?path=${encodeURIComponent(path)}`),
  applyOrganize: (path) => post("/api/organize/apply", { path }),
};

// "photos/my cat.jpg" -> "/files/photos/my%20cat.jpg"
export function fileURL(path, { download = false } = {}) {
  const encoded = path.split("/").map(encodeURIComponent).join("/");
  return `/files/${encoded}${download ? "?download=1" : ""}`;
}

// A small JPEG of an image, made and cached by the server.
// Sizes used: 104 for list rows, 400 for the grid, 720 for the hover preview.
export function thumbURL(path, width) {
  return `/api/thumb?path=${encodeURIComponent(path)}&w=${width}`;
}

// Show a thumbnail, but fall back to the original file if the server cannot
// make one (SVG, WebP, a damaged image...). Used by every <img> that shows a preview.
export function withFallback(img, path) {
  img.addEventListener("error", () => { img.src = fileURL(path); }, { once: true });
  return img;
}
