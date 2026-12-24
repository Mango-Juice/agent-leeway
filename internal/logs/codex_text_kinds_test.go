package logs

import (
	"os"
	"path/filepath"
	"testing"
)

// The kinds of a Codex message name its parts by their place among all parts, pictures included: the text kept is
// what the person typed, not what the app added, nor the tag after the picture.
func TestCodexTextBesideAPicture(t *testing.T) {
	const line = `{"timestamp":"2026-01-15T09:00:00.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[` +
		`{"type":"input_text","text":"<image name=[Image #1]>"},{"type":"input_image","image_url":"data:image/png;base64,x"},{"type":"input_text","text":"</image>"},{"type":"input_text","text":"Explain this picture."},{"type":"input_text","text":"[added by the app]"}],` +
		`"internal_chat_message_metadata_passthrough":{"content_item_kinds":["user.text","user.image","user.text","user.text","context"]}}}`
	p := filepath.Join(t.TempDir(), "rollout-2026-01-15T09-00-00-00000000-0000-4000-8000-00000000e001.jsonl")
	if err := os.WriteFile(p, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := ParseCodex(p)
	if err != nil || len(f.Turns) != 1 || f.Turns[0].Text != "<image name=[Image #1]>\nExplain this picture." {
		t.Errorf("%v %+v", err, f.Turns)
	}
}
