import { el } from "./dom.js";

// Parse CSV text into rows of cells. Handles quoted cells, doubled quotes ("")
// and commas or newlines inside quotes. A hand-written state machine is
// short here and worth reading: it is the classic way to parse CSV.
export function parseCSV(text, delimiter = ",") {
  const rows = [];
  let row = [];
  let cell = "";
  let quoted = false;

  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (quoted) {
      if (ch === '"' && text[i + 1] === '"') { cell += '"'; i++; }
      else if (ch === '"') quoted = false;
      else cell += ch;
    } else if (ch === '"') quoted = true;
    else if (ch === delimiter) { row.push(cell); cell = ""; }
    else if (ch === "\n" || ch === "\r") {
      if (ch === "\r" && text[i + 1] === "\n") i++;
      row.push(cell); rows.push(row); row = []; cell = "";
    } else cell += ch;
  }
  if (cell !== "" || row.length) { row.push(cell); rows.push(row); }
  return rows;
}

const MAX_ROWS = 500; // a browser table with 100,000 rows would be slow, so we cap it

export function renderTable(text, delimiter) {
  const rows = parseCSV(text, delimiter);
  if (rows.length === 0) return el("p", { className: "viewer-msg" }, "Empty file");

  const [head, ...body] = rows;
  const shown = body.slice(0, MAX_ROWS);
  const table = el(
    "table",
    { className: "csv" },
    el("thead", {}, el("tr", {}, ...head.map((cell) => el("th", {}, cell)))),
    el("tbody", {}, ...shown.map((r) => el("tr", {}, ...head.map((_, c) => el("td", {}, r[c] ?? ""))))),
  );
  const note = body.length > MAX_ROWS ? el("p", { className: "viewer-note" }, `Showing the first ${MAX_ROWS} of ${body.length} rows.`) : null;
  return el("div", { className: "csv-wrap" }, table, ...(note ? [note] : []));
}
