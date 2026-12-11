import { el } from "./dom.js";
import { fileURL, thumbURL } from "./api.js";

// Hover preview: rest the mouse on an image row and a larger picture floats
// next to the pointer. One shared element is reused for every row, which is
// cheaper than creating a popup per file.

const supportsHover = window.matchMedia("(hover: hover)").matches;
let box = null;
let image = null;

function ensureBox() {
  if (box) return;
  image = el("img", { alt: "" });
  box = el("div", { className: "peek", hidden: true }, image);
  document.body.append(box);
}

function place(event) {
  const gap = 24;
  const width = box.offsetWidth;
  const height = box.offsetHeight;
  // Prefer the right of the pointer; flip to the left near the screen edge.
  let x = event.clientX + gap;
  if (x + width > window.innerWidth - 8) x = event.clientX - gap - width;
  const y = Math.min(Math.max(8, event.clientY - height / 2), window.innerHeight - height - 8);
  box.style.transform = `translate(${Math.max(8, x)}px, ${y}px)`;
}

// Call once per image row. Touch screens have no hover, so we skip them.
export function attachPeek(row, entry) {
  if (!supportsHover) return;
  row.addEventListener("mouseenter", (event) => {
    ensureBox();
    image.onerror = () => { image.onerror = null; image.src = fileURL(entry.path); };
    image.src = thumbURL(entry.path, 720);
    box.hidden = false;
    place(event);
  });
  row.addEventListener("mousemove", (event) => box && !box.hidden && place(event));
  row.addEventListener("mouseleave", () => box && (box.hidden = true));
}
