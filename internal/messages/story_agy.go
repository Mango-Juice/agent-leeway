package messages

// The Antigravity CLI (experimental) strings, merged into Story.
var storyAgy = map[string]map[string]string{
	"en": {
		"agy_gap.h":           "Antigravity CLI: cache re-processing by gap",
		"m_rows.0.1.agy":      "Claude Code, Codex and Antigravity CLI logs on this computer, {a} to {b}. {n} sessions.",
		"m_rows.0.1.agy_only": "Antigravity CLI logs on this computer, {a} to {b}. {n} sessions.",
		"cmp_why_cost_agy":    "The Antigravity CLI logs do not reach back over the period to compare with, so cost is not compared.",
		"judge_note.many":     "Each judge is calibrated differently. Read each bar on its own.",
		"ask_agy_off":         "Which way should the in-depth check run?",
		"drift_none_cmd_agy":  "To run it: {cmd} (or agy=codex, agy=agy)",
		"m_rows.1.1.agy":      "A judging model read each session against a fixed rubric ({v}): each tool's own model, and for Antigravity CLI sessions the judge chosen for them (agy itself, Claude Code or Codex). The judges are calibrated differently, so their results are kept apart.",
		"agy_gap.sub":         "Gemini publishes no cache lifetime, so these responses are grouped by the time since the previous one, and the cause is not known. Re-processing of up to 2,050 tokens, which Gemini does whenever a turn adds less, is not counted. These amounts are not part of the leak or the rating.",
		"agy_gap.short":       "Under 5 minutes",
		"agy_gap.mid":         "5 to 60 minutes",
		"agy_gap.long":        "Over 60 minutes",
		"agy_gap.val":         "{usd} ({n} responses)",
		"agy_gap.val.one":     "{usd} (1 response)",
	},
	"ko": {
		"agy_gap.h":           "Antigravity CLI: 간격별 캐시 재처리",
		"m_rows.0.1.agy":      "이 컴퓨터에 있는 Claude Code·Codex·Antigravity CLI 로그, {a}부터 {b}까지. 세션 {n}개.",
		"m_rows.0.1.agy_only": "이 컴퓨터에 있는 Antigravity CLI 로그, {a}부터 {b}까지. 세션 {n}개.",
		"cmp_why_cost_agy":    "Antigravity CLI 로그가 비교할 기간을 다 덮지 않아서 비용은 비교하지 않습니다.",
		"judge_note.many":     "판정 모델마다 기준이 조금 다릅니다. 막대를 서로 비교하지 말고 따로 보세요.",
		"ask_agy_off":         "정밀 점검을 어느 방법으로 실행할까요?",
		"drift_none_cmd_agy":  "실행하려면: {cmd} (또는 agy=codex, agy=agy)",
		"m_rows.1.1.agy":      "판정 모델이 정해진 기준({v})에 따라 세션을 하나씩 읽었습니다. 각 도구의 모델이 읽고, Antigravity CLI 세션은 그 세션에 고른 판정 모델(agy 자신, Claude Code나 Codex)이 읽었습니다. 판정 모델마다 기준이 조금 달라서 결과를 섞지 않았습니다.",
		"agy_gap.sub":         "Gemini는 캐시 유지 시간을 공개하지 않아서, 직전 응답과의 간격별로 묶어 보여 줍니다. 원인은 알 수 없습니다. 한 턴에 더한 내용이 적을 때 Gemini가 늘 다시 처리하는 2,050 토큰 이하는 세지 않습니다. 이 금액은 새는 비용과 등급에 들어가지 않습니다.",
		"agy_gap.short":       "5분 미만",
		"agy_gap.mid":         "5~60분",
		"agy_gap.long":        "60분 넘게",
		"agy_gap.val":         "{usd} (응답 {n}개)",
		"agy_gap.val.one":     "{usd} (응답 1개)",
	},
}

func init() {
	for lang, m := range storyAgy {
		for k, v := range m {
			Story[lang][k] = v
		}
	}
}
