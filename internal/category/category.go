// Package category decides which kind of file something is, based on its
// extension. It is deliberately tiny and has no dependencies, which makes it
// a good first package to read.
package category

import (
	"path/filepath"
	"strings"
)

// Category is a named type over string. Giving it its own type means a
// function that wants a Category cannot be handed an arbitrary string by
// accident.
type Category string

// The constants below are the only valid categories. Their values double as
// the folder names the organizer creates, so keep them human friendly.
const (
	Images    Category = "Images"
	Documents Category = "Documents"
	Audio     Category = "Audio"
	Video     Category = "Video"
	Archives  Category = "Archives"
	Code      Category = "Code"
	Other     Category = "Other"
)

// All lists every category in the order the dashboard shows them.
func All() []Category {
	return []Category{Images, Documents, Audio, Video, Archives, Code, Other}
}

// byExtension maps a lowercase extension (with the dot) to its category.
var byExtension = map[string]Category{
	".jpg": Images, ".jpeg": Images, ".png": Images, ".gif": Images,
	".webp": Images, ".svg": Images, ".bmp": Images,

	".pdf": Documents, ".doc": Documents, ".docx": Documents, ".txt": Documents,
	".md": Documents, ".rtf": Documents, ".xls": Documents, ".xlsx": Documents,
	".ppt": Documents, ".pptx": Documents, ".csv": Documents,

	".mp3": Audio, ".wav": Audio, ".flac": Audio, ".ogg": Audio, ".m4a": Audio,

	".mp4": Video, ".mkv": Video, ".mov": Video, ".avi": Video, ".webm": Video,

	".zip": Archives, ".tar": Archives, ".gz": Archives, ".7z": Archives, ".rar": Archives,

	".go": Code, ".py": Code, ".c": Code, ".h": Code, ".js": Code, ".ts": Code,
	".html": Code, ".css": Code, ".json": Code, ".rs": Code, ".java": Code, ".sh": Code,
}

// Of returns the category for a file name. Unknown extensions are Other.
func Of(name string) Category {
	ext := strings.ToLower(filepath.Ext(name))
	if c, ok := byExtension[ext]; ok { // the "comma ok" idiom: ok is false when the key is missing
		return c
	}
	return Other
}
