package py

import (
	"regexp"
	"strings"
)

// wsClass is the content of a character class matching what Python's re \s matches in str patterns.
const wsClass = `\t-\r\x{1c}-\x{20}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// pythonClasses rewrites a pattern's \s, \S and \d. An \s at the end of a character class adds to that class; the
// pairs that stay as they are keep an escaped backslash or bracket from being read as something else.
var pythonClasses = strings.NewReplacer(`\\`, `\\`, `\]`, `\]`, `\s]`, wsClass+`]`,
	`\s`, "["+wsClass+"]", `\S`, "[^"+wsClass+"]", `\d`, `\p{Nd}`)

// Re compiles a pattern with Python's Unicode meanings of \s, \S and \d (Go's are ASCII-only). \b keeps Go's; inside
// a character class, \s must come last and \S cannot be used.
func Re(pattern string) *regexp.Regexp { return regexp.MustCompile(pythonClasses.Replace(pattern)) }
