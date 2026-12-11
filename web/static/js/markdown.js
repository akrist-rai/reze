import { el } from "./dom.js";

// A small Markdown renderer that builds DOM nodes directly.
//
// Why not innerHTML? Because a file's contents are untrusted. Building real
// nodes from text means a stray "<script>" in a README is shown as text and
// can never run. The price is that we support the common subset only:
// headings, paragraphs, lists, quotes, code blocks, rules, and inline
// **bold**, *italic*, `code` and [links](https://...).

export function renderMarkdown(source) {
  const lines = source.replace(/\r\n?/g, "\n").split("\n");
  const root = el("div", { className: "md" });
  let i = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (line.trim() === "") {
      i++;
    } else if (line.startsWith("```")) {
      const code = [];
      for (i++; i < lines.length && !lines[i].startsWith("```"); i++) code.push(lines[i]);
      i++; // skip the closing fence
      root.append(el("pre", { className: "md-code" }, el("code", {}, code.join("\n"))));
    } else if (/^#{1,6}\s/.test(line)) {
      const level = line.match(/^#+/)[0].length;
      root.append(el(`h${level}`, {}, ...inline(line.replace(/^#+\s+/, ""))));
      i++;
    } else if (/^(-{3,}|\*{3,}|_{3,})\s*$/.test(line)) {
      root.append(el("hr"));
      i++;
    } else if (line.startsWith(">")) {
      const quote = [];
      for (; i < lines.length && lines[i].startsWith(">"); i++) quote.push(lines[i].replace(/^>\s?/, ""));
      root.append(el("blockquote", {}, ...inline(quote.join(" "))));
    } else if (/^\s*([-*+]|\d+\.)\s+/.test(line)) {
      const ordered = /^\s*\d+\./.test(line);
      const list = el(ordered ? "ol" : "ul");
      for (; i < lines.length && /^\s*([-*+]|\d+\.)\s+/.test(lines[i]); i++) {
        list.append(el("li", {}, ...inline(lines[i].replace(/^\s*([-*+]|\d+\.)\s+/, ""))));
      }
      root.append(list);
    } else {
      // A paragraph runs until a blank line or the start of another block.
      const para = [];
      for (; i < lines.length && lines[i].trim() !== "" && !startsBlock(lines[i]); i++) para.push(lines[i].trim());
      root.append(el("p", {}, ...inline(para.join(" "))));
    }
  }
  return root;
}

function startsBlock(line) {
  return line.startsWith("```") || /^#{1,6}\s/.test(line) || line.startsWith(">") || /^\s*([-*+]|\d+\.)\s+/.test(line);
}

// Turn one line of Markdown into text and element nodes.
function inline(text) {
  const nodes = [];
  const pattern = /`([^`]+)`|\*\*([^*]+)\*\*|\*([^*]+)\*|\[([^\]]+)\]\(([^)\s]+)\)/g;
  let last = 0;
  for (const m of text.matchAll(pattern)) {
    if (m.index > last) nodes.push(text.slice(last, m.index));
    if (m[1] !== undefined) nodes.push(el("code", {}, m[1]));
    else if (m[2] !== undefined) nodes.push(el("strong", {}, m[2]));
    else if (m[3] !== undefined) nodes.push(el("em", {}, m[3]));
    else nodes.push(safeLink(m[4], m[5]));
    last = m.index + m[0].length;
  }
  if (last < text.length) nodes.push(text.slice(last));
  return nodes;
}

// Only http(s) and mailto links become clickable. "javascript:" and friends stay plain text.
function safeLink(label, href) {
  if (!/^(https?:|mailto:)/i.test(href)) return `${label} (${href})`;
  return el("a", { href, target: "_blank", rel: "noopener noreferrer" }, label);
}
