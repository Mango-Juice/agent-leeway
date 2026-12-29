package logs

import (
	"hash"
	"hash/fnv"
	"io"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Matching a tool call's input to listed skill folders. The input is decoded the way it was written (a JSON value
// to its string leaves, code-mode input as a JavaScript string), then normalized once (normArg), then read for
// path tokens. Each path token leaves keys the report matches against any session's list (SkillKeys): the
// folder's tail ("skills/<folder>", ".system/<folder>"), the folder of a SKILL.md or scripts folder
// ("*/<folder>"), and a short hash of every folder the path passes through (a custom root, a references/ read).
// The input is not read as a shell command: naming a skill's folder counts, whatever the command does with it.

var (
	// a path in a tool call's input: quoted (spaces kept) or bare
	cxTokRE  = regexp.MustCompile(`'([^']*)'|"([^"]*)"|([^\s'"` + "`" + `;|&()<>,{}\[\]=]+)`)
	cxBraces = regexp.MustCompile(`([^\s'"{}]*)\{([^{}\s'"]*,[^{}\s'"]*)\}([^\s'"{}]*)`)
)

// cxMaxHashes bounds the folder hashes one file keeps.
const cxMaxHashes = 20000

// mentions keeps the keys of the skill folders a call's input (decoded text) names. runIn are the folders the call
// runs in, as its record gives them (a JSON workdir or cwd, a command's cwd; a file URL is read as its path).
func (s *Setup) mentions(text string, runIn ...string) {
	if !strings.ContainsAny(text, `/\%`) {
		return
	}
	var cp callPaths
	for _, d := range runIn {
		d = normArg(strings.TrimSpace(d))
		if strings.HasPrefix(d, "file:") {
			d = fileURLPath(d)
		}
		cp.runsIn(d)
	}
	if strings.Contains(text, "-C") || strings.Contains(text, "--chdir") || strings.Contains(text, "--directory") {
		for _, m := range cxDashC.FindAllStringSubmatch(text, cxMaxRoots) {
			cp.runsIn(normArg(strings.Trim(m[1], `"'`)))
		}
	}
	t := expandBraces(normArg(text))
	s.pathTokens(t, 0, &cp)
	if strings.Contains(t, "dir") || strings.Contains(t, "cwd") {
		for _, m := range cxDirKeyRE.FindAllStringSubmatch(t, cxMaxRoots) {
			cp.runsIn(m[1] + m[2] + m[3])
		}
	}
	s.joinedPaths(&cp)
}

// expandBraces writes a simple brace list in a path out: skills/{a,b}/SKILL.md is two paths.
func expandBraces(t string) string {
	if !strings.Contains(t, "{") {
		return t
	}
	return cxBraces.ReplaceAllStringFunc(t, func(list string) string {
		m := cxBraces.FindStringSubmatch(list)
		alts := strings.Split(m[2], ",")
		if len(alts) > 16 {
			return list
		}
		for i, a := range alts {
			alts[i] = m[1] + a + m[3]
		}
		return strings.Join(alts, " ")
	})
}

// joinedPaths keeps the hashes of the folders a call's relative paths name under the folders it runs in (after one
// leading ".." resolved). A folder the call only names is not one it runs in: "rg x ~/.codex/skills review/notes.md"
// names no "review" skill. A hash is kept when it can matter: the joined folder is one of this file's listed folders,
// or the root is a skills folder, home or $CODEX_HOME (a sub-agent's file has no list of its own).
func (s *Setup) joinedPaths(cp *callPaths) {
	isHome := func(p string) bool { return p == "~" || p == "$codex_home" }
	for _, root := range cp.roots {
		if !root.runsIn {
			continue
		}
		above := path.Dir(root.path)
		if isHome(root.path) || above == "." {
			above = ""
		}
		for _, rel := range cp.rels {
			base := root.path
			if r, ok := strings.CutPrefix(rel, "../"); ok {
				base, rel = above, r
			}
			if base == "" {
				continue
			}
			key := folderHash(strings.TrimRight(base, "/") + "/" + rel)
			if isHome(base) || strings.HasSuffix(base, "/skills") || strings.HasSuffix(base, "/.system") || s.listsFolder(key) {
				s.boundedKey(key, &s.joined, cxMaxJoined)
			}
		}
	}
}

// callPaths are the paths one call names, bounded.
type callPaths struct {
	roots   []callRoot
	rels    []string // the leading parts of its relative paths, up to cxRelDepth deep
	afterCd bool     // the previous token was cd (or pushd, Set-Location)
}

// callRoot is a folder relative paths may be under: absolute, from home or from $CODEX_HOME.
type callRoot struct {
	path   string
	runsIn bool // the call runs in it
}

const cxMaxRoots, cxMaxRels, cxRelDepth = 16, 64, 3

// cxCdWords are the commands whose next path is the folder the rest of the call runs in ("cd -- <path>" too).
var cxCdWords = map[string]bool{"cd": true, "pushd": true, "set-location": true, "sl": true, "chdir": true}

// cxDashC is env, make, git or tar with a -C, --chdir or --directory folder, in the case as written (ls -C and wc -c
// name no folder).
var cxDashC = regexp.MustCompile(`(?:^|[\s;&|(])(?:env|make|gmake|git|tar)\s[^;&|\n]*?(?:-C\s*|--chdir[=\s]\s*|--directory[=\s]\s*)("[^"\n]*"|'[^'\n]*'|[^\s;&|)]+)`)

// cxDirKeyRE is a working-folder key and its string value in a script or object literal (normalized text): the
// key spellings seen in Codex tool-call inputs (workdir, cwd; dir), and their longer variants.
var cxDirKeyRE = regexp.MustCompile("(?:^|[^a-z0-9_$])(?:workdir|cwd|working_?dir(?:ectory)?|dir)[\"']?\\s*[:=]\\s*(?:\"([^\"\\n]*)\"|'([^'\\n]*)'|`([^`\\n]*)`)")

// runsIn adds a folder the call runs in; anything but an absolute path is left out.
func (cp *callPaths) runsIn(tok string) {
	if p, abs := cleanTok(tok); abs {
		cp.addRoot(p, true)
	}
}

func (cp *callPaths) addRoot(p string, runsIn bool) {
	i := slices.IndexFunc(cp.roots, func(r callRoot) bool { return r.path == p })
	if i >= 0 {
		cp.roots[i].runsIn = cp.roots[i].runsIn || runsIn
	} else if len(cp.roots) < cxMaxRoots {
		cp.roots = append(cp.roots, callRoot{p, runsIn})
	}
}

// add takes one path token of the call.
func (cp *callPaths) add(tok string) {
	afterCd := cp.afterCd
	cp.afterCd = cxCdWords[tok] || (afterCd && tok == "--") // "cd -- <path>"
	if tok == "" || len(tok) > cxMaxToken {
		return
	}
	clean, abs := cleanTok(tok)
	if abs {
		cp.addRoot(clean, afterCd)
	} else if strings.Contains(tok, "/") && !strings.Contains(tok, "://") { // "foo/" counts: the slash says it is a folder
		cp.addRelative(clean)
	}
}

// addRelative keeps the leading parts of a relative path; one leading ".." (the folder above the root) stays in front.
func (cp *callPaths) addRelative(p string) {
	lead := ""
	if rest, ok := strings.CutPrefix(p, "../"); ok {
		lead, p = "../", rest
	}
	parts := strings.Split(p, "/")
	for d := 1; d <= min(cxRelDepth, len(parts)); d++ {
		last := strings.TrimRight(parts[d-1], ".:,;")
		if last == "" || last == ".." || last == "~" {
			break
		}
		rel := lead + strings.Join(append(slices.Clone(parts[:d-1]), last), "/")
		if len(cp.rels) < cxMaxRels && !slices.Contains(cp.rels, rel) {
			cp.rels = append(cp.rels, rel)
		}
	}
}

// pathTokens reads the path tokens of normalized text; a quoted string is a token (spaces kept) and is read again
// for the tokens inside it (a whole command in quotes).
func (s *Setup) pathTokens(t string, depth int, cp *callPaths) {
	for _, m := range cxTokRE.FindAllStringSubmatch(t, -1) {
		if q := m[1] + m[2]; q != "" && depth < 3 {
			s.pathTokens(q, depth+1, cp)
		}
		tok := m[1] + m[2] + m[3]
		if strings.HasPrefix(tok, "file:/") { // a file URL: the path after the scheme (slashes already folded)
			tok = fileURLPath(tok)
		}
		cp.add(tok)
		s.pathToken(tok)
	}
}

// cxMaxToken is the longest token read for folder hashes (a long blob names no folder).
const cxMaxToken = 4096

// pathToken keeps one path token's keys: the folder after "skills" or ".system" (punctuation after it trimmed), the
// folder of a SKILL.md or scripts folder, and a hash of every folder the path passes through.
func (s *Setup) pathToken(tok string) {
	tok = strings.TrimRight(tok, "/")
	if !strings.Contains(tok, "/") {
		return
	}
	parts := pathParts(tok)
	for i := 0; i+1 < len(parts); i++ {
		part, next := parts[i], strings.TrimRight(parts[i+1], ".:,;")
		if part == "" || next == "" {
			continue
		}
		if (part == "skills" || part == ".system") && folderName(next) {
			s.mention(part + "/" + strings.ReplaceAll(next, cxSpace, " "))
		}
		if (next == "skill.md" || next == "scripts") && folderName(part) {
			s.mention("*/" + strings.ReplaceAll(part, cxSpace, " "))
		}
	}
	if len(tok) > cxMaxToken || strings.Count(tok, "/") < 2 {
		return
	}
	// one pass: FNV-1a runs on along the path, and its value at each "/" is the hash of the folder so far
	tok = strings.ReplaceAll(strings.TrimRight(strings.Join(parts, "/"), ".:,;"), cxSpace, " ")
	h, done := fnv.New64a(), 0
	for j := 1; j < len(tok); j++ {
		if tok[j] == '/' {
			io.WriteString(h, tok[done:j])
			s.boundedKey(hashKey(h), &s.hashes, cxMaxHashes)
			done = j
		}
	}
	io.WriteString(h, tok[done:])
	s.boundedKey(hashKey(h), &s.hashes, cxMaxHashes)
}

// folderName says a path part looks like a folder's name, so it may be kept as plain text: letters, digits,
// ". _ - + @" and a space written inside the path ("\ ", %20), at most 100 characters. A part holding anything
// else (quotes, operators, a bare space: command text) is never kept; the tokens inside it still match.
func folderName(p string) bool {
	return p != "." && p != ".." && plainName(p, "._-+@"+cxSpace, 100)
}

// plainName says s is 1 to max letters, digits and the given punctuation.
func plainName(s, punct string, max int) bool {
	n := 0
	for _, r := range s {
		n++
		if n > max || !(unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(punct, r)) {
			return false
		}
	}
	return n > 0
}

// cxMaxJoined bounds the hashes of relative paths joined to their call's folder, on a budget of their own, so the
// hashes paths name themselves keep all of cxMaxHashes.
const cxMaxJoined = 2000

// boundedKey keeps a folder hash, up to max distinct ones counted in n (a repeat costs nothing); this file's own
// listed folders always count.
func (s *Setup) boundedKey(key string, n *int, max int) {
	if s.SkillMentions[key] == 0 {
		if *n >= max && !s.listsFolder(key) {
			return
		}
		*n++
	}
	s.mention(key)
}

func (s *Setup) listsFolder(key string) bool { return s.cx != nil && s.cx.listedHash[key] }

func hashKey(h hash.Hash64) string { return "#" + strconv.FormatUint(h.Sum64(), 16) }

// folderHash is a folder path's key: a short hash, so the logs keep no readable path.
func folderHash(p string) string {
	h := fnv.New64a()
	io.WriteString(h, p)
	return hashKey(h)
}

func (s *Setup) mention(key string) {
	if s.SkillMentions == nil {
		s.SkillMentions = map[string]int{}
	}
	s.SkillMentions[key]++
}
