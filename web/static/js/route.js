// The URL hash is shared by two kinds of links:
//
//   "#/photos/2024"  names a FOLDER to show      (always starts with "#/")
//   "#files"         only scrolls to a section   (never starts with "#/")
//
// Keeping the rule in one place stops the two from being confused.

export function folderLink(path) {
  return "#/" + path.split("/").filter(Boolean).map(encodeURIComponent).join("/");
}

// Returns the folder named by the current hash, "" for the root,
// or null when the hash is not a folder link at all.
export function folderFromHash() {
  if (!location.hash.startsWith("#/")) return null;
  return location.hash.slice(2).split("/").filter(Boolean).map(decodeURIComponent).join("/");
}
