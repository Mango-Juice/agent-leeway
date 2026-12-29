package pipeline

import (
	"math"
	"slices"
)

// carriedImage is an image from the response that first read it on.
type carriedImage struct {
	tokens int
	times  int // later responses that carried it
	cost   float64
	row    int // the waste row its cost is shown at
}

// imageWaste adds the carry-over of images, bounded by what the logs show. An image enters the context
// at the response that first reads it (not counted) and is then carried by each later response of its thread until a
// compaction, until the input falls by about its size (it left the context), or for at most 200 responses. Each
// later response is charged at its own cache-read price (its own model and long-context tier) for the image tokens it
// carries, never more than its cached input. In a copied conversation only its own responses are charged, at the first
// of them that carries the image. The image's size comes from its header and its tokens from the vendor's
// rule for the model that first read it. Image blocks add no characters to tool output, so oversized output never
// counts them.
func (t *Tables) imageWaste(rows []WasteRow, index map[stepKey]int, last map[string]int) {
	byThread := map[string]map[int][]*carriedImage{} // thread -> first-read response -> images
	var all []*carriedImage
	for _, im := range t.Images {
		first := max(im.Step+1, 0)
		row, ok := index[stepKey{im.ThreadID, first}]
		if !ok {
			continue
		}
		tokens := ImageTokens(im.Tool, rows[row].step.Model.S, im.Detail, im.W, im.H)
		if tokens == 0 {
			continue
		}
		x := &carriedImage{tokens: tokens, row: row}
		if byThread[im.ThreadID] == nil {
			byThread[im.ThreadID] = map[int][]*carriedImage{}
		}
		byThread[im.ThreadID][first] = append(byThread[im.ThreadID][first], x)
		all = append(all, x)
	}
	for thread, firstRead := range byThread {
		var alive []*carriedImage
		var prev *StepRow
		for seq := 0; seq <= last[thread]; seq++ {
			at, ok := index[stepKey{thread, seq}]
			if !ok {
				continue
			}
			s := rows[at].step
			var before *StepRow // the response numbered just before, if it has a row
			if i, ok := index[stepKey{thread, seq - 1}]; ok {
				before = rows[i].step
			}
			capAtGrowth(firstRead[seq], before, s)
			alive = append(carry(rows, at, stillThere(alive, prev, s)), firstRead[seq]...)
			prev = s
		}
	}
	for _, x := range all {
		if x.cost > 0 {
			rows[x.row].Image += x.cost
			rows[x.row].NImage++
		}
	}
}

// capAtGrowth cuts the images a response first read to what they can have added to its input (beyond the previous
// response's output): where the vendor's rule says more (Codex resizes some images, several images in one message),
// the logs win.
func capAtGrowth(images []*carriedImage, prev, s *StepRow) {
	growth := float64(s.InputTotal)
	if prev != nil {
		growth -= float64(prev.InputTotal + prev.Output)
	}
	if share := math.Max(growth, 0) / float64(totalTokens(images)); share < 1 {
		for _, x := range images {
			x.tokens = int(float64(x.tokens) * share)
		}
	}
}

func totalTokens(images []*carriedImage) int {
	n := 0
	for _, x := range images {
		n += x.tokens
	}
	return n
}

// stillThere are the images a response still carries: none after a compaction, and when the input fell, the oldest
// images that fit in the fall have left.
func stillThere(images []*carriedImage, prev, s *StepRow) []*carriedImage {
	if s.AfterCompaction {
		return nil
	}
	if prev == nil || s.InputTotal >= prev.InputTotal {
		return images
	}
	fall := prev.InputTotal - s.InputTotal
	for len(images) > 0 && float64(fall) >= 0.75*float64(images[0].tokens) {
		fall -= int64(images[0].tokens)
		images = images[1:]
	}
	return images
}

// carry charges the response of a row for the images it carries and returns those that go on.
func carry(rows []WasteRow, at int, images []*carriedImage) []*carriedImage {
	carried := totalTokens(images)
	if carried == 0 {
		return images
	}
	s := rows[at].step
	charged := math.Min(float64(carried), math.Min(float64(s.Cached), float64(s.InputTotal)))
	for _, x := range images {
		x.times++
		if s.Copied { // the owner of the response pays
			continue
		}
		if rows[x.row].step.Copied { // first read in a copied response, which is not counted here
			x.row = at
		}
		x.cost += charged * float64(x.tokens) / float64(carried) * s.PRead / 1e6
	}
	return slices.DeleteFunc(images, func(x *carriedImage) bool { return x.times >= 200 })
}
