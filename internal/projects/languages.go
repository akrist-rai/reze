package projects

import "strings"

// languages maps a file extension to the language shown on the project card.
var languages = map[string]string{
	".go": "Go", ".py": "Python", ".js": "JavaScript", ".mjs": "JavaScript", ".jsx": "JavaScript",
	".ts": "TypeScript", ".tsx": "TypeScript", ".c": "C", ".h": "C", ".cpp": "C++", ".cc": "C++",
	".hpp": "C++", ".rs": "Rust", ".java": "Java", ".kt": "Kotlin", ".swift": "Swift", ".rb": "Ruby",
	".php": "PHP", ".cs": "C#", ".sh": "Shell", ".html": "HTML", ".css": "CSS", ".sql": "SQL",
	".ipynb": "Jupyter", ".md": "Markdown", ".lua": "Lua", ".dart": "Dart", ".scala": "Scala",
	".r": "R", ".m": "MATLAB", ".v": "Verilog", ".vhd": "VHDL", ".ino": "Arduino",
}

// Language returns the language for a file extension such as ".go", or "".
func Language(ext string) string { return languages[strings.ToLower(ext)] }

// skipDirs never contain a project of yours or code worth reading: they hold
// other people's code (dependencies) or generated output.
var skipDirs = map[string]bool{
	"node_modules": true, "vendor": true, "venv": true, "__pycache__": true, "dist": true,
	"build": true, "target": true, "site-packages": true,
}

// ShouldSkipDir reports whether a folder should be ignored entirely.
// Every folder that starts with a dot is skipped, which also covers .git,
// .venv and shin's own .shin data folder.
func ShouldSkipDir(name string) bool {
	return strings.HasPrefix(name, ".") || skipDirs[name]
}
