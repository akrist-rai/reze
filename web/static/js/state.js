// The one shared object that describes what the page is showing.
//
// Modules read and change it directly, then call their own render function.
// There is no framework: keeping state in a single, plainly named place is
// what keeps a small app like this easy to follow.

export const state = {
  folder: "",         // folder being shown; "" means the shared root
  entries: [],        // the pages loaded so far, already sorted and filtered by the server
  next: "",           // cursor for the next page; "" when everything is loaded
  total: 0,           // how many entries match the filter in the whole folder
  items: 0,           // everything in the folder, ignoring the filter
  counts: {},         // files per category in the whole folder (for the chips)
  visibleFiles: [],   // the loaded files (the viewer steps through these)
  filter: "All",      // "All" or a category name such as "Images"
  sort: "name-asc",   // one of the keys in list.js SORTS
  view: "text",       // "text" (list) or "image" (grid)
  cursor: "",         // path of the keyboard-highlighted entry (see keys.js)
  readOnly: false,    // true when the server runs with -readonly: hide every edit control
  totalBytes: null,   // size of everything shared; null until the overview loads
};
