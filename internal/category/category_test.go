package category

import "testing"

func TestOf(t *testing.T) {
	tests := []struct {
		name string
		file string
		want Category
	}{
		{"jpeg", "cat.jpg", Images},
		{"upper case extension", "SCAN.PDF", Documents},
		{"go source", "main.go", Code},
		{"archive with two dots", "backup.tar.gz", Archives},
		{"no extension", "Makefile", Other},
		{"unknown extension", "data.xyz", Other},
		{"hidden file without extension", ".gitignore", Other},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Of(tc.file); got != tc.want {
				t.Errorf("Of(%q) = %q, want %q", tc.file, got, tc.want)
			}
		})
	}
}
