package logs

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color/palette"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

// Sizes come from the header bytes alone; a JPEG's frame header is found past a large metadata block.
func TestImageSize(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 1366, 768))
	enc := func(f func(*bytes.Buffer)) string {
		var b bytes.Buffer
		f(&b)
		return base64.StdEncoding.EncodeToString(b.Bytes())
	}
	pngS := enc(func(b *bytes.Buffer) { _ = png.Encode(b, img) })
	gifS := enc(func(b *bytes.Buffer) {
		_ = gif.Encode(b, image.NewPaletted(image.Rect(0, 0, 300, 200), palette.Plan9), nil)
	})
	jpg := func(meta int) string {
		var b bytes.Buffer
		_ = jpeg.Encode(&b, img, nil)
		raw := b.Bytes()
		if meta > 0 { // an APP1 block before the frame header, as EXIF adds
			seg := make([]byte, 4+meta)
			seg[0], seg[1] = 0xFF, 0xE1
			binary.BigEndian.PutUint16(seg[2:4], uint16(meta+2))
			raw = append(append(append([]byte{}, raw[:2]...), seg...), raw[2:]...)
		}
		return base64.StdEncoding.EncodeToString(raw)
	}
	webpX := base64.StdEncoding.EncodeToString(append([]byte("RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x00\x00\x00\x00"), 0x55, 0x05, 0x00, 0xff, 0x02, 0x00))
	for name, c := range map[string]struct {
		data string
		w, h int
	}{"png": {pngS, 1366, 768}, "gif": {gifS, 300, 200}, "jpeg": {jpg(0), 1366, 768}, "jpeg+exif": {jpg(60000), 1366, 768},
		"webp": {webpX, 1366, 768}, "url-safe png": {strings.NewReplacer("+", "-", "/", "_").Replace(pngS), 1366, 768}} {
		w, h, ok := ImageSize(c.data)
		if !ok || w != c.w || h != c.h {
			t.Errorf("%s: %dx%d %v", name, w, h, ok)
		}
	}
	for _, bad := range []string{"", "bm90IGFuIGltYWdl", pngS[:20], "////"} {
		if _, _, ok := ImageSize(bad); ok {
			t.Errorf("%q read as an image", bad)
		}
	}
}

func pngB64(t *testing.T, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

// Images in tool results are recorded by size and the response that issued the call; they add no characters to the
// tool output (so oversized output never counts them).
func TestImagesInResults(t *testing.T) {
	data := pngB64(t, 1280, 800)
	f := claudeOf(t, uses("t1", "Read", `{"file_path":"/w/shot.png"}`),
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+data+`"}}]}]}}`,
		uses("t2", "Read", `{}`))
	late := claudeOf(t, uses("t1", "Read", `{}`), uses("t2", "Read", `{}`), // the result comes after another response
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"`+data+`"}}]}]}}`)
	if len(late.Images) != 1 || late.Images[0].Step != 0 {
		t.Errorf("a late result's image: %+v, want it at its call's response", late.Images)
	}
	if len(f.Images) != 1 || f.Images[0].W != 1280 || f.Images[0].H != 800 || f.Images[0].Step != 0 || f.Calls[0].OutChars != 0 {
		t.Fatalf("claude: %+v, out %d", f.Images, f.Calls[0].OutChars)
	}
	// Codex: the issuing response's usage comes after the output; the image belongs to that response's call
	g := codexOf(t, codexCallOf("c1", "view_image", "{}"),
		codexOutputOf("c1", `[{"type":"input_text","text":"image"},{"type":"input_image","image_url":"data:image/png;base64,`+data+`","detail":"original"}]`),
		codexUsage(1, 100), codexUsage(2, 1300))
	if len(g.Images) != 1 || g.Images[0].Step != 0 || g.Images[0].Detail != "original" || g.Calls[0].OutChars > len("image\n") {
		t.Fatalf("codex: %+v, out %d", g.Images, g.Calls[0].OutChars)
	}
	// one pasted after a call, before the call's response usage is logged, is first read by the response after that one
	h := codexOf(t, codexUsage(1, 50), codexCallOf("c1", "exec_command", "{}"), codexOutputOf("c1", `"ok"`),
		codexRec("response_item", `{"type":"message","role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`+data+`"}]}`),
		codexUsage(2, 100), codexUsage(3, 700))
	if len(h.Images) != 1 || h.Images[0].Step != 1 {
		t.Fatalf("%+v (want the image after response 1, the call's response)", h.Images)
	}
}

// A crafted JPEG with endless empty segments is given up on quickly: the scan follows at most maxJPEGSegments
// segment headers, so its work is bounded by a count, not by how fast the runner is. A frame header right inside
// the cap is read, one just past it is not, and 200,000 empty segments are not read through.
func TestJPEGSegmentCap(t *testing.T) {
	jpeg := func(empty int) string {
		raw := []byte{0xFF, 0xD8}
		for i := 0; i < empty; i++ {
			raw = append(raw, 0xFF, 0xE2, 0x00, 0x02)
		}
		raw = append(raw, 0xFF, 0xC0, 0x00, 0x11, 0x08, 0x02, 0x00, 0x03, 0x00)
		return base64.StdEncoding.EncodeToString(raw)
	}
	if _, _, ok := ImageSize(jpeg(maxJPEGSegments - 1)); !ok {
		t.Error("a frame header inside the segment cap was not read")
	}
	for _, n := range []int{maxJPEGSegments, 200000} {
		if _, _, ok := ImageSize(jpeg(n)); ok {
			t.Errorf("%d empty segments: read past the segment cap", n)
		}
	}
}
