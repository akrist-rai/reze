package insight

import (
	"strings"
	"unicode"
)

const (
	minTokenLen = 3
	maxTokenLen = 25
)

// stopwords are words so common in code that they say nothing about a project.
// TF-IDF would down-weight them anyway; dropping them early just saves memory.
var stopwords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "this": true, "that": true, "from": true,
	"not": true, "are": true, "you": true, "can": true, "will": true, "func": true, "function": true,
	"return": true, "import": true, "package": true, "const": true, "var": true, "let": true,
	"def": true, "class": true, "self": true, "int": true, "string": true, "bool": true, "true": true,
	"false": true, "null": true, "nil": true, "else": true, "elif": true, "while": true, "public": true,
	"private": true, "static": true, "void": true, "new": true, "end": true, "include": true,
}

// Tokenize splits text into lowercase words and counts them. Identifiers are
// split where people read a word boundary, so each of
//
//	parseHTTPHeader   parse_http_header   ParseHTTPHeader
//
// gives the words "parse", "http" and "header". Digits and punctuation
// separate words and are dropped.
func Tokenize(text string) map[string]int {
	counts := map[string]int{}
	var word []rune

	flush := func() {
		if len(word) >= minTokenLen && len(word) <= maxTokenLen {
			w := strings.ToLower(string(word))
			if !stopwords[w] {
				counts[w]++
			}
		}
		word = word[:0]
	}

	runes := []rune(text)
	for i, r := range runes {
		if !unicode.IsLetter(r) {
			flush()
			continue
		}
		if len(word) > 0 && unicode.IsUpper(r) {
			prev := runes[i-1]
			nextIsLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			// "fooBar": a capital after a lowercase letter starts a word.
			// "HTTPServer": the last capital before a lowercase letter does too.
			if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextIsLower) {
				flush()
			}
		}
		word = append(word, r)
	}
	flush()
	return counts
}
