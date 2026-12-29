package logs

import (
	"bytes"
	"encoding/binary"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/Mango-Juice/agent-leeway/internal/config"
)

// agyDB is the conversation's database (<agy folder>/conversations/<id>.db, next to brain/) with its write-ahead log
// (-wal) appended, nil when there is none. With max > 0, a database or -wal larger than max bytes gives nil too.
func agyDB(transcript, conv string, max int64) []byte {
	p, err := filepath.Abs(transcript) // <agy folder>/brain/<id>/.system_generated/logs/<transcript>
	if err != nil {
		return nil
	}
	brain := filepath.Join(filepath.Dir(p), "..", "..", "..")
	if filepath.Base(brain) != "brain" {
		return nil
	}
	db := filepath.Join(filepath.Dir(brain), "conversations", conv+".db")
	for _, f := range []string{db, db + "-wal"} {
		if config.IsAgyOrcaDir(brain) && linked(f, 3) { // as for a transcript there (agyTranscripts)
			return nil
		}
		if fi, err := os.Stat(f); max > 0 && err == nil && fi.Size() > max {
			return nil
		}
	}
	b, err := os.ReadFile(db)
	if err != nil {
		return nil
	}
	if w, err := os.ReadFile(db + "-wal"); err == nil {
		b = append(b, w...)
	}
	return b
}

// agyWorkspaceMaxDB is the largest database (or -wal) read for a workspace; a larger one leaves it unknown. The judge
// folder check has no such limit: skipping it could let a judge run into a report.
const agyWorkspaceMaxDB = 64 << 20

// agyWorkspace is the workspace agy stored for a conversation, read from its database without a SQLite reader. Only a
// file URI found in both places agy keeps it (agyStoredURIs), and the only such URI in the file (the -wal included),
// is taken; anything else leaves the workspace unknown rather than guessed.
func agyWorkspace(transcript, conv string) NS {
	first, seven := agyStoredURIs(agyDB(transcript, conv, agyWorkspaceMaxDB))
	var both []string
	for u := range first {
		if seven[u] {
			both = append(both, u)
		}
	}
	if len(both) != 1 {
		return NS{}
	}
	d := agyURIPath(both[0])
	if d == "" {
		return NS{}
	}
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() { // a file, or a folder no longer there: not a name to trust
		return NS{}
	}
	if home, err := os.UserHomeDir(); err == nil && filepath.Clean(d) == filepath.Clean(home) { // as agyCwd: home names no project
		return NS{}
	}
	return Some(d)
}

// agyStoredURIs are the file URIs in the two places the conversation's metadata record (a protobuf message,
// undocumented) holds its workspace: the first field of the first workspace entry, and field 7.
func agyStoredURIs(b []byte) (first, seven map[string]bool) {
	const tag1, tag7 = 0x0a, 0x3a // a field's number and its length-delimited type
	first, seven = map[string]bool{}, map[string]bool{}
	for off := 0; ; off++ {
		i := bytes.Index(b[off:], []byte("file://"))
		if i < 0 {
			return first, seven
		}
		off += i
		for size := 1; size <= 2; size++ { // of the string's length, which stands just before it, behind the field's tag
			tag := off - size - 1
			if tag < 0 {
				continue
			}
			n := varint(b[tag+1 : off])
			if n < len("file://") || off+n > len(b) || !agyURI(b[off:off+n]) {
				continue
			}
			uri := string(b[off : off+n])
			switch b[tag] {
			case tag7:
				seven[uri] = true
			case tag1: // of an entry that is a first field itself and long enough to hold it
				for outer := 1; outer <= 2; outer++ {
					at := tag - outer - 1
					if at >= 0 && b[at] == tag1 && varint(b[at+1:tag]) >= size+1+n {
						first[uri] = true
					}
				}
			}
		}
	}
}

// varint is the number a protobuf varint of exactly these bytes stands for, -1 when they are not one.
func varint(b []byte) int {
	v, n := binary.Uvarint(b)
	if n != len(b) {
		return -1
	}
	return int(v)
}

// AgyStoredWorkspace is the workspace folder agy stored for the conversation of a transcript in its database (next to
// the brain folder the transcript is in: <agy folder>/conversations/<id>.db), read the way agyWorkspace reads it, or
// "" when it is unknown, is not a folder that exists, or is your home folder. Unlike a working folder taken from the
// commands a conversation ran, it is the folder agy itself started in.
func AgyStoredWorkspace(transcript string) string {
	return agyWorkspace(transcript, AgyConversation(transcript)).S
}

// agyURIPath is the folder a workspace file URI names, "" for anything else: another scheme, a query, a fragment, an
// opaque URI, or an escaped slash inside a name.
func agyURIPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" || u.Path == "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.ForceQuery ||
		strings.ContainsAny(uri, "?#") || strings.Contains(strings.ToLower(uri), "%2f") {
		return ""
	}
	d := u.Path
	if len(d) > 2 && d[0] == '/' && d[2] == ':' { // file:///C:/…
		d = d[1:]
	}
	if d != "/" {
		d = strings.TrimRight(d, "/")
	}
	return d
}

// agyURI is a file URI as agy writes it: printable ASCII, no spaces (the rest is percent-escaped).
func agyURI(b []byte) bool {
	for _, c := range b {
		if c <= 0x20 || c >= 0x7f {
			return false
		}
	}
	return true
}
