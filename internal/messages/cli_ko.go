package messages

// Korean text of the drift and report commands (pre-run text, progress, results, folder notes, privacy).
// SetLang("ko") switches the package tables to these; keys missing here stay English, and
// TestTranslations fails unless the only English ones are those in KeepEnglish.

// KeepEnglish are Drift keys that are not shown as interface text: "truncated" is part of the judge input for long
// sessions, and "instr_current_warning" is stored in each result. They stay English in every language.
var KeepEnglish = map[string]bool{"truncated": true, "instr_current_warning": true}

var driftKO = map[string]string{
	"no_cli":                 "경고: {tool} CLI를 찾지 못했습니다. {tool} 세션은 점검할 수 없습니다.",
	"wrong_provider":         "{tool} 세션은 {tool} 모델로만 점검합니다(지정된 값: {tier}).",
	"lower_tier":             "경고({tier}): {msg}",
	"none":                   "이 기간에 요청이 있는 직접 대화 세션이 없습니다.",
	"head":                   "정밀 점검 · 세션 {n}개({scope}, 최근 것부터{limit}) · 규칙집 {ver}",
	"scope_direct":           "직접 대화",
	"scope_all":              "직접 대화와 자동화",
	"limit":                  ", 최대 {n}개",
	"resumed":                "이미 점검한 세션 {n}개는 건너뜁니다(이어서 하기).",
	"est_unpriced":           "  {tier}: 세션 {n}개, 가격 모름(가격표에 이 모델이 없음)",
	"est_line":               "  {tier}: 세션 {n}개, 예상 ${usd:.2f}{ref}",
	"preflight_failed":       "점검 CLI 확인에 실패해 아무것도 보내지 않았습니다: {msg}",
	"no_cli_any":             "선택한 세션 {n}개를 점검할 CLI가 없습니다. `claude`(Claude Code)나 `codex`(Codex)를 설치하고 로그인한 뒤 다시 실행하세요.",
	"no_cli_skipped":         "  {tool} 세션 {n}개는 뺍니다. {tool} CLI를 찾지 못했습니다.",
	"judge_cmd_set":          "경고: LEEWAY_JUDGE_CMD가 설정되어 있습니다({cmd}). 세션은 제공사 CLI가 아니라 이 로컬 프로그램으로 갑니다.",
	"budget_unpriced":        "{tier}은(는) 가격표에 가격이 없어 예산 상한(${b:.2f})을 지킬 수 없습니다. 가격표에 있는 모델을 고르거나, prices.json에 행을 추가하거나, 상한 없이 하려면 --budget 0을 쓰세요.",
	"est_upper":              "  입력 기준 최대 예상치입니다. 제공사의 프롬프트 캐시는 셈하지 않았습니다. 같은 세션을 곧 다시 점검하면 캐시를 다시 써서 더 쌉니다.",
	"plan_line":              "이 기간 세션 {n}개 중 아직 점검하지 않은 최근 {m}개를 점검합니다(세션마다 점검 호출 한 번). 구독이면 요금제 사용량을 쓰고, API 키면 정가로 약 ${usd:.2f}입니다.",
	"cut_max":                "아직 점검하지 않은 세션 {total}개 중 최근 {k}개만 점검합니다(--max-sessions {k}, 같으면 세션 id 순). 더 하려면 --max-sessions N, {total}개 전부 하려면 --max-sessions 0.",
	"cut_budget":             "--budget ${b:.2f}(API 정가 기준)에 따라 점검할 세션 {todo}개 중 최근 것부터 약 {m}개 뒤에 멈춥니다(같으면 세션 id 순). 늘리려면 --budget USD, 금액 상한을 없애려면 빼세요.",
	"earlier_rules":          "이미 점검한 세션 {of}개 중 {n}개는 이전 규칙집({v})으로 판정했습니다. 결과는 그대로 두고 다시 판정하지 않습니다. 지금 규칙집으로 다시 판정하려면 먼저 비용을 확인하세요: {cmd}",
	"earlier_rules.one":      "이미 점검한 세션 {of}개 중 {n}개는 이전 규칙집({v})으로 판정했습니다. 결과는 그대로 두고 다시 판정하지 않습니다. 지금 규칙집으로 다시 판정하려면 먼저 비용을 확인하세요: {cmd}",
	"earlier_rules_left":     "이미 점검한 세션 {of}개 중 {n}개는 이번 실행에 들어가지 않아 이전 규칙집({v})의 결과가 그대로 남습니다. 이것도 다시 판정하려면 이 실행이 끝난 뒤 --recheck로 한 번 더 실행하세요.",
	"earlier_rules_left.one": "이미 점검한 세션 {of}개 중 {n}개는 이번 실행에 들어가지 않아 이전 규칙집({v})의 결과가 그대로 남습니다. 이것도 다시 판정하려면 이 실행이 끝난 뒤 --recheck로 한 번 더 실행하세요.",
	"plan_again":             "점검할 세션을 모두 합쳐 {n}개는 전에 점검했지만, 로그를 더 정확하게 읽게 되어 다시 점검해야 합니다.",
	"plan_again.one":         "점검할 세션을 모두 합쳐 {n}개는 전에 점검했지만, 로그를 더 정확하게 읽게 되어 다시 점검해야 합니다.",
	"includes_notes":         "프로그램이 대화에 넣은 메시지(작업 알림, 다른 에이전트가 보낸 글 등)의 앞부분도 발췌에 들어갑니다.",
	"includes_instructions":  "발췌마다 로그에 있는 지침 파일(CLAUDE.md, AGENTS.md)이 들어갑니다. 지침 파일이 없는 Claude Code 세션에는 프로젝트 폴더의 현재 CLAUDE.md, CLAUDE.local.md, AGENTS.md와 전역 CLAUDE.md를 붙입니다(--no-current-instructions로 끌 수 있음).",
	"start_smaller":          "처음 실행치고는 큽니다. 작게 시작하려면: --max-sessions 10, --budget 2 또는 --project <이름>.",
	"list_line":              "  {date} {tool:11} {project}: 약 {ktok:,.0f}k 토큰({kb:,.0f} KB)",
	"by_project":             "프로젝트별(점검할 세션 {n}개 전부): {list}",
	"by_project_one":         "{project} {n}개",
	"by_project_rest":        "그 밖의 프로젝트 {k}곳 합계 {n}개",
	"list_more":              "  ... 그리고 {n}개 더",
	"inputs_written":         "세션 {n}개의 점검 입력을 그대로 {dir}에 썼습니다(세션마다 파일 하나, system-prompt.md 포함). 아무것도 보내지 않았습니다.",
	"none_judged":            "아직 점검한 세션이 없습니다.",
	"est_no_ref":             " (세션 길이로 추정한 값, 이 모델의 평균 비용은 아직 재지 않았음)",
	"est_ref":                " (세션당 최소 ${ref:.3f}: 검증 실행 평균)",
	"est_total":              "  예상 합계 ${usd:.2f}(API 정가 기준). CLI에 로그인한 계정으로 청구됩니다(구독이면 요금제 사용량, API 키면 돈){budget}",
	"est_budget":             ", 예산 상한 ${b:.2f}",
	"nothing":                "새로 점검할 세션이 없습니다.",
	"state_on":               "켬",
	"state_off":              "끔",
	"fable_refused":          "Fable 계열 모델은 점검에 쓰지 않습니다. 다른 모델을 고르세요.",
	"group_only_conflict":    "--group-only와 --no-grouping은 함께 쓸 수 없습니다",
	"group_nothing":          "묶기, {tool}: 묶을 것이 없습니다(문제가 있는 세션이 두 개 미만). 호출하지 않습니다.",
	"group_unchanged":        "묶기, {tool}: 지난번 묶은 뒤로 점검한 문제가 그대로입니다. 호출하지 않습니다.",
	"group_budget":           "묶기, {tool}: 예산 ${b:.2f}을 넘게 되어 건너뜁니다.",
	"group_limit":            "묶기, {tool}: 사용량 한도로 멈췄습니다. 리포트는 문제를 하나씩 보여 줍니다.",
	"group_not_run":          "묶기, {tool}: 실행하지 않았습니다({msg}).",
	"group_failed":           "묶기, {tool}: 실패했습니다({msg}). 리포트는 문제를 하나씩 보여 줍니다.",
	"group_unsaved":          "묶기, {tool}: 결과를 저장하지 못했습니다({msg}). 리포트는 문제를 하나씩 보여 줍니다.",
	"group_done":             "묶기, {tool}: 여러 세션에 걸친 주제 {n}개.",
	"group_done_dropped":     "묶기, {tool}: 여러 세션에 걸친 주제 {n}개, 검사에서 뺀 것 {d}개.",
	"stale_prices":           "참고: 가격표가 {days}일 지났습니다({read}에 확인). `agent-leeway prices`를 제공사 페이지와 비교하거나 agent-leeway를 업데이트하세요.",
	"ended_promo":            "참고: 가격표에 있는 {model}의 할인 가격이 {date}에 끝났습니다. `agent-leeway prices`를 확인하거나 agent-leeway를 업데이트하세요.",
	"grouping_state":         "점검 뒤 뜻으로 묶기: {state}. 도구별로 끄거나 켜려면 --grouping claude=off(또는 settings.json \"grouping\").",
	"grouping_none_on":       "점검한 모든 도구에서 묶기가 꺼져 있어 할 일이 없습니다. 켜려면 --grouping claude=on 또는 --grouping codex=on.",
	"by_tool":                "이 기간 세션: Claude Code {claude}개 · Codex {codex}개",
	"left_out":               "이 기간의 {tool} 세션 {n}개는 이번에 점검하지 않습니다(--tool all이면 포함).",
	"copies_left_out":        "이번 점검의 다른 세션 내용만 되풀이하는 세션 {n}개는 뺐습니다(복사한 뒤 새로 한 일이 없는 대화).",
	"copies_unplaced":        "복사(fork)한 대화에서 나온 발견 {n}건은 기록에서 위치를 찾지 못해, 다른 쪽 대화에서도 세었을 수 있습니다.",
	"caller_left_out":        "지금 이 대화는 아직 진행 중이라 이번 점검에서 뺐습니다. 다음 점검 때 점검합니다.",
	"grouping_plan":          "점검 뒤 묶기 호출 {n}번({tools}), 합계 약 ${usd:.2f}: 제공사마다 자기 세션에서 점검한 문제(판정 모델이 이미 본 인용과 요약)만 받아 뜻으로 묶습니다. --no-grouping이면 건너뜁니다.",
	"grouping_plan_unpriced": "점검 뒤 묶기 호출 {n}번({tools}), 금액은 계산하지 않음(가격표에 없는 모델): 제공사마다 자기 세션에서 점검한 문제(판정 모델이 이미 본 인용과 요약)만 받아 뜻으로 묶습니다. --no-grouping이면 건너뜁니다.",
	"dry_run":                "--dry-run: 예상만 보여 주고 아무것도 점검하지 않았습니다.",
	"scope_change":           "범위를 바꾸려면: --max-sessions N(최근 몇 개), --since 7d(기간), --project <이름>(한 프로젝트만).",
	"need_yes":               "확인이 필요합니다. 대화형 터미널에서 실행하거나 --yes를 붙이세요.",
	"ask":                    "진행할까요? [y/N] ",
	"cancelled":              "취소했습니다.",
	"judged":                 "{n}개 점검, 실제 비용 ${usd:.2f}{reason}",
	"stopped":                " · 멈춤: {reason}",
	"resume_hint":            "같은 명령을 다시 실행하면 이어서 합니다. 이미 점검한 세션은 건너뜁니다.",
	"resume_hint_unsaved":    "캐시 폴더에 다시 쓸 수 있게 고친 뒤 같은 명령을 실행하면 이어서 합니다. 이미 점검한 세션은 건너뜁니다.",
	"stop_budget":            "예산 상한 ${b:.2f}에 도달",
	"stop_limit":             "제공사가 사용량 한도 응답을 보내 바로 멈췄습니다({msg})",
	"stop_cancel":            "취소됨(실행 중이던 호출은 기록하지 않음, 다시 실행하면 이어서 함)",
	"cli_note":               "  {tool} CLI의 알림: {msg}",
	"cli_older":              "{tool} CLI {v}는 시험한 버전 {tested}보다 오래됐습니다. 점검이 실패하면 업데이트하세요.",
	"debug_on":               "이번 실행의 진단 파일: {path}",
	"debug_at":               "진단 파일(CLI 버전, 인자, 종료 코드, 오류 메시지; 세션 내용은 없음): {path}",
	"debug_hint":             "버그를 알리려면 같은 명령을 --debug-log를 붙여 다시 실행하세요. 세션 내용 없이 진단 파일을 씁니다.",
	"cli_older_codex":        "Codex CLI {v}는 {tested}보다 오래되어 GPT-6.2 Astra 정보가 없습니다. 이 모델로 점검하되 기본 설정을 씁니다. 검증한 설정으로 쓰려면 Codex를 업데이트하세요(codex update).",
	"stop_model":             "점검 CLI가 모델 {model}을 받지 않았습니다: {msg}",
	"judge_model":            "예상 판정 모델: {name}",
	"model_cli_default":      "{tool} 기본 모델",
	"model_next":             "CLI가 모델을 받지 않아 점검을 멈췄습니다. 이미 점검한 세션 {done}개는 그대로 둡니다. 다음 모델: {name}. 무엇을 점검할지 보려면: {cmd}",
	"plan_line_unpriced":     "이 기간 세션 {n}개 중 아직 점검하지 않은 최근 {m}개를 점검합니다(세션마다 점검 호출 한 번). 구독이면 요금제 사용량을 씁니다. 이 모델은 가격표에 없어 금액은 계산하지 않았습니다.",
	"group_refused":          "묶기, {tool}: CLI가 {model} 모델을 받지 않아 묶기를 건너뜁니다(점검한 세션은 그대로 둡니다).",
	"no_model_left":          "{tool} 세션을 점검할 모델 후보가 더 없습니다. CLI가 모두 받지 않았습니다. --model로 직접 고르세요(예: --model codex=<모델>). 받지 않은 기록은 7일 뒤 지웁니다.",
	"judge_model_tool":       "{tool} 세션 예상 판정 모델: {name}",
	"model_newest":           " (최신)",
	"stop_config":            "점검 CLI를 안전하게 실행할 수 없습니다: {msg}",
	"stop_unsaved":           "판정 결과를 저장하지 못했습니다({msg}). 돈을 더 쓰지 않도록 다음 세션은 판정하지 않습니다(그 호출의 비용은 셌습니다)",
	"stop_fail":              "점검 호출이 연달아 두 번 실패했습니다. 마지막 오류: {err} (원인을 확인한 뒤 다시 실행하면 이어서 함)",
	"progress":               "  {i}/{n} {tool} {project}: {verdict} (${usd:.3f})",
	"failed":                 "  실패: {tier} ({err})",
	"result":                 "정밀 점검: 세션 {n}개 · {verdicts} · 버그 신고 {defects}건 · 판정 모델 {models}{extra}",
	"result_partial":         " · {n}개는 너무 길어 가운데를 빼고 점검",
	"result_custom":          " · 직접 고친 규칙집",

	"stored_unreadable": "이전 점검 결과가 든 파일을 읽을 수 없습니다({msg}). 그대로 진행하면 이미 점검한 세션에 비용을 다시 쓸 수 있어 " +
		"아무것도 점검하지 않았습니다. 파일 권한을 고치거나, 처음부터 다시 하려면 파일을 옮긴 뒤 다시 실행하세요.",
	"stored_unreadable_report": "이전 정밀 점검 결과가 든 파일을 읽을 수 없어({msg}) 그 내용은 리포트에서 뺐습니다.",
	"groups_unreadable": "이전에 문제를 묶은 결과가 든 파일을 읽을 수 없습니다({msg}). 그대로 진행하면 이미 한 묶기에 비용을 다시 쓸 수 있어 아무것도 점검하지 않았습니다. " +
		"파일 권한을 고치거나, 다시 묶으려면 파일을 옮긴 뒤 다시 실행하세요. 묶지 않고 점검하려면 --no-grouping을 붙이세요.",
	"groups_unreadable_dry": "이전에 문제를 묶은 결과가 든 파일을 읽을 수 없습니다({msg}). 실제로 실행하면 묶기에 비용을 다시 쓸 수 있어 점검하기 전에 멈춥니다. " +
		"먼저 파일 권한을 고치거나 파일을 옮기세요. 묶지 않고 점검하려면 --no-grouping을 붙이세요.",
	"groups_left_out": "이전에 문제를 묶은 결과는 뺐습니다. 파일을 읽을 수 없습니다({msg}).",

	"agy_off":          "Antigravity CLI 세션 {n}개는 점검하지 않았습니다. agy 직접 판정은 기본으로 꺼져 있습니다(켜기: --model agy=agy).",
	"agy_off_why":      "Antigravity CLI 세션의 정밀 점검은 기본으로 꺼져 있습니다. Leeway의 사용이 허용되는지는 Google이 판단합니다. 원하신다면 Claude Code나 Codex로 판정하거나(대화 발췌가 그 회사로 감), agy 직접 판정을 켤 수 있습니다.",
	"agy_notice":       "확인: Leeway는 설치된 agy를 내 계정으로 실행합니다. 이 사용이 약관상 허용되는지는 Google이 판단합니다. https://antigravity.google/docs/faq",
	"agy_untested":     "agy {v}는 판정 잠금을 확인한 버전({tested})이 아닙니다. 도구 차단이 다를 수 있습니다. 호출마다 여전히 확인하며, 도구가 실행되면 점검을 멈춥니다.",
	"by_tool_agy":      "이 기간 세션: Claude Code {claude}개 · Codex {codex}개 · Antigravity CLI {agy}개",
	"by_tool_agy_only": "이 기간 세션: Antigravity CLI {agy}개",
	"agy_consent_agy": "Antigravity CLI 세션 {n}개는 agy가 직접 판정합니다. 내 agy 로그인으로 호출하니 agy 요금제 사용량을 씁니다. " +
		"AI 크레딧은 끄도록 요청하고, 크레딧이나 한도 문구가 나오면 멈춥니다. 도구는 막도록 설정하고, 도구가 실행된 흔적이 있으면 " +
		"그 결과를 버리고 멈춥니다. 판정 실행은 agy 대화 목록에 남으며, Leeway는 로그를 읽을 때 이를 건너뜁니다.",
	"agy_consent_ext": "Antigravity CLI 세션 {n}개를 {provider}에 보냅니다: 판정을 위해 Gemini 대화의 발췌(내 요청, 에이전트의 마지막 답, " +
		"실행한 명령 수와 고친 파일 이름)가 내 {cli} 로그인을 거쳐 {provider}에 가며, 그 회사의 약관을 따릅니다.",
	"plan_line_agy": "이 기간 세션 {n}개 중 아직 점검하지 않은 최근 {m}개를 점검합니다(세션마다 점검 호출 한 번). " +
		"agy 요금제 사용량을 쓰며, API 정가로 환산하면 약 ${usd:.2f}입니다.",
	"plan_line_mixed": "이 기간 세션 {n}개 중 아직 점검하지 않은 최근 {m}개를 점검합니다(세션마다 점검 호출 한 번). " +
		"{cli}로 점검하는 {k}개는 구독이면 요금제 사용량을 쓰고, API 키면 정가로 약 ${usd:.2f}입니다. " +
		"agy가 점검하는 {a}개는 agy 요금제 사용량을 쓰며, API 정가로 환산하면 약 ${ausd:.2f}입니다.",
	"est_total_mixed": "  예상 합계 ${usd:.2f}. {cli} 몫 ${a:.2f}(API 정가 기준)는 CLI에 로그인한 계정으로 청구되고(구독이면 요금제 사용량, API 키면 돈), " +
		"agy 몫 ${b:.2f}(API 정가로 환산)는 내 agy 요금제 사용량으로 합니다(AI 크레딧은 끄도록 요청){budget}",
	"cli_both":                  "Claude Code와 Codex",
	"est_total_agy":             "  예상 합계 ${usd:.2f}(API 정가로 환산). agy 판정은 내 agy 요금제 사용량으로 합니다(AI 크레딧은 끄도록 요청){budget}",
	"cut_agy":                   "Antigravity CLI 세션은 아직 점검하지 않은 {total}개 중 최근 {k}개만 점검합니다(agy의 기본값, 다른 개수는 --max-sessions N, 전부는 0).",
	"includes_instructions_agy": "Antigravity CLI 발췌마다 ~/.gemini와 프로젝트 폴더의 현재 GEMINI.md, AGENTS.md를 붙입니다(--no-current-instructions로 끌 수 있음).",
	"agy_blocked_tool":          "agy 판정을 하지 않습니다: {at}의 agy 판정 실행 {id}에서 도구가 실행됐을 수 있습니다(agy {v}). 원인을 확인한 뒤 --agy-unlock으로 다시 허용하기 전까지, 이 agy 버전에서는 계속 막습니다.",
	"agy_blocked_cut":           "agy 판정을 하지 않습니다: agy 판정 실행 {id}가 끝날 때 확인되지 않았고(그 실행을 돌린 점검이 끝을 기록하지 못함. 예를 들어 Leeway가 실행 도중 종료됐거나 agy가 기록을 늦게 저장한 경우. {at} 뒤로는 더 돌 수 없음), 저장된 기록에 막혔다고 나오지 않은 도구 단계가 있습니다(agy {v}). 원인을 확인한 뒤 --agy-unlock으로 다시 허용하기 전까지, 이 agy 버전에서는 계속 막습니다.",
	"agy_pending_tool":          "이번 실행에서는 agy 판정을 하지 않습니다: {at}에 시작한 agy 판정 실행이 다른 점검에서 아직 돌고 있을 수 있고, 그 기록에 막혔다고 나오지 않은 도구 단계가 이미 있습니다. 그 점검이 직접 기록합니다. 그 실행은 {deadline} 뒤로는 더 돌 수 없습니다. 그때까지 기록되지 않으면 그 뒤의 점검이 기록을 다시 읽고, 그래도 실행됐을 수 있는 단계가 있으면 agy 판정을 거부합니다. 그 점검이 끝난 뒤 다시 실행하세요.",
	"agy_cut_unrecorded":        "끝난 Leeway가 확인하지 못하고 남긴 agy 판정 실행을 기록할 수 없어서 점검을 멈췄습니다(아무것도 판정하지 않음):",
	"agy_blocked_perm":          "agy 판정을 하지 않습니다: {at}의 agy 판정 실행 {id}가 request-review가 아닌 \"{perm}\" 권한 모드로 돌았습니다(agy {v}). 원인을 확인한 뒤 --agy-unlock으로 다시 허용하기 전까지, 이 agy 버전에서는 계속 막습니다.",
	"agy_unlocked":              "이 거부들에 대해 agy 판정을 다시 허용했습니다(이번 캐시와 기본 캐시의 판정 기록에 남김).",
	"agy_unlock_dry":            "--agy-unlock은 어떤 거부를 풀었는지만 기록하고 아무것도 판정하지 않으므로 --dry-run과 함께 쓰지 않습니다. 따로 실행한 뒤 dry-run을 실행하세요.",
	"agy_unlock_none":           "풀 것이 없습니다: 풀리지 않은 agy 판정 거부가 없습니다(아무것도 쓰지 않음).",
	"agy_unlock_list":           "--agy-unlock이 다음 거부 {n}개를 판정 실행별로 풉니다:",
	"agy_unlock_item":           "  {id}  {at}  {kind}  agy {v}",
	"agy_unlock_unwritten":      "해제를 {path}에 쓰지 못했습니다: {msg}",
	"agy_unlock_in_default":     "해제는 모든 점검이 읽는 기본 캐시의 판정 기록 {paths}에 기록됐으므로 모든 점검에서 풀렸습니다. 이번 캐시의 판정 기록에는 쓰지 못했습니다(위).",
	"agy_unlock_partial":        "해제는 {paths}에만 기록됐고 기본 캐시의 판정 기록에는 없습니다. 다른 캐시를 쓰는 점검은 그곳에도 기록될 때까지 계속 거부합니다.",
	"agy_refusal_tool":          "도구가 실행됐을 수 있음",
	"agy_refusal_cut":           "끊김, 막혔다고 나오지 않은 도구 단계",
	"agy_refusal_perm":          "다른 권한 모드",
	"agy_log_unreadable":        "agy 판정을 하지 않습니다: 판정 기록을 읽을 수 없습니다({msg}). 그 안의 거부를 놓칠 수 있습니다. 권한을 고치거나 파일을 옮긴 뒤 다시 실행하세요.",
	"timeout_positive":          "--timeout은 0보다 커야 합니다(판정 호출 하나의 시간 제한).",
	"agy_no_effort":             "agy 판정 모델 {model}의 이름에 생각 단계가 없습니다. agy는 그 단계까지 붙은 이름으로 모델을 기록하고 청구합니다. 단계까지 적어 주세요. 예: --model agy=agy:{model}-medium",
	"agy_model_not_taken":       "agy가 모델 {model}을 받지 않아서 점검을 멈췄습니다. 이미 점검한 세션 {done}개는 그대로 둡니다. 계속하려면 모델을 직접 고르고(--model agy=agy:<모델>, agy=claude 또는 agy=codex) dry-run을 다시 실행하세요.",
	"agy_model_other":           "agy가 요청한 것과 다른 모델로 답해서 점검을 멈췄습니다. 이미 점검한 세션 {done}개는 그대로 둡니다. 계속하려면 모델을 직접 고르고(--model agy=agy:<모델>, agy=claude 또는 agy=codex) dry-run을 다시 실행하세요.",
	"agy_no_judge_model":        "Antigravity CLI 세션 {n}개는 판정하지 않았습니다: --model agy=에 모델이 없고, agy의 기본 모델은 이름을 정하지 않으면 쓰지 않습니다. --model agy=agy(Gemini 4 Neon Medium), agy=agy:<모델>, agy=claude, agy=codex 중 하나로 고르세요.",
	"grouping_agy":              "Antigravity CLI 세션은 뜻으로 묶기를 하지 않습니다. agy 묶기 설정은 무시합니다.",
	"agy_shim":                  "찾은 agy 실행 파일이 .cmd나 .bat 형태({name})라 agy 판정을 실행할 수 없습니다: Leeway가 agy에 넘기는 인수(--settings JSON)에 cmd.exe가 해석하는 문자가 있습니다. agy의 실행 파일(.exe)을 PATH 앞에 두거나, --model agy=claude 또는 agy=codex로 agy 세션을 판정하세요",
	"agy_perm_other":            "agy가 Leeway가 정한 {want}가 아닌 {perm} 권한 모드로 돌았습니다. agy 판정을 멈춥니다",
	"agy_hook_text":             "agy에 설정해 둔 훅({hook})이 판정 실행에 글을 끼워 넣어 그 답을 쓰지 않습니다. agy 판정을 멈춥니다. 그 훅을 끄거나(agy에서 /hooks, 플러그인의 훅은 /plugin), 훅이 받는 입력의 cwd가 {dir}이면 아무것도 넣지 않게 하세요",
	"agy_perm_none":             "agy가 이번 실행의 권한 모드를 알리지 않아 Leeway가 정한 {want}였는지 알 수 없습니다. agy 판정을 멈춥니다",
	"agy_log_unwritten":         "agy 판정 기록을 쓰지 못했습니다({msg}). 다음 점검이 이 판정 실행이나 그 실행이 시도한 것을 모를 수 있습니다. agy로 다시 판정하기 전에 캐시 폴더를 확인하세요.",
}

var cliKO = map[string]string{
	"since_format":     "--since 형식: 30d, 2w, 12h",
	"rubric_exists":    "{path}이(가) 이미 있어 아무것도 바꾸지 않았습니다. 다른 이름을 쓰거나, 바꾸려면 --force를 붙이세요(이전 파일은 백업으로 남김).",
	"rubric_backed_up": "이전 파일을 {path}에 남겼습니다.",
	"rubric_copied":    "규칙집을 {path}에 복사했습니다. 고친 뒤 --rubric {path}로 넘기거나 설정 파일에 \"rubric\"을 적으세요.",
	"rubric_file":      "규칙집 파일: {path} ({ver})",

	"leak_prev_gone":     "Claude Code가 오래된 로그를 지워서 직전 기간과는 비교하지 않습니다.",
	"leak_prev_gone_agy": "Antigravity CLI 로그가 직전 기간을 다 덮지 않아서 직전 기간과는 비교하지 않습니다.",
	// self-update --check
	"upd_no_replace":    "{name}은(는) 스스로를 바꾸지 않습니다. `{name} self-update --check`를 실행하면 이 설치본을 업데이트하는 명령 하나를 알려 줍니다.",
	"upd_failed":        "새 버전을 확인하지 못했습니다: {err}",
	"upd_current":       "{name} {cur}: 최신 버전입니다.",
	"upd_newer":         "새 버전 {vs} 나왔습니다(지금 {cur}). 릴리스 노트: {url}",
	"upd_newer_short":   "새 버전 {vs} 나왔습니다(지금 {cur}).",
	"upd_run_installer": "업데이트하려면 설치 명령을 다시 실행하세요(스킬도 함께 새로 고칩니다):",
	"upd_run_pkg":       "업데이트하려면 다음을 실행하세요(스킬도 함께 새로 고칩니다):",
	"upd_lag_homebrew":  "Homebrew 포뮬러는 릴리스가 나오고 몇 분 뒤에 갱신됩니다. Homebrew가 아직 최신이라고 하면 조금 뒤에 다시 해 보세요.",
	"upd_lag_scoop":     "Scoop 매니페스트는 릴리스가 나오고 몇 분 뒤에 갱신됩니다. Scoop이 아직 최신이라고 하면 조금 뒤에 다시 해 보세요.",
	"upd_run_admin":     "모든 사용자용으로 설치되어 있으니, 관리자 권한으로 연 터미널에서 다음을 실행하세요(스킬도 함께 새로 고칩니다):",
	"upd_rate_limit":    "로그인 없이 보내는 요청 수가 GitHub 한도에 닿았습니다. 한 시간 안에 다시 해 보세요",
	"upd_manual":        "Homebrew, Scoop, 설치 명령 중 어느 것으로도 설치하지 않은 사본이라 릴리스 페이지에서 새 버전을 내려받으세요:",

	"privacy_details": "자세히:\n" +
		"  - 점검 호출은 캐시 폴더 아래 새 비공개 폴더에서 실행하고, 세션은 표준 입력으로만 보냅니다.\n" +
		"  - 프로그램이 대화에 넣은 메시지(작업 알림, 다른 에이전트가 보낸 글 등)의 앞부분도 발췌에 들어갑니다.\n" +
		"  - 묶기 호출(점검 뒤 제공사마다 한 번)은 같은 CLI 명령을 쓰고, 그 제공사에서 점검한 문제만 보냅니다: id, 규칙·원인 코드, 판정 모델이 본 그대로의 지시 인용과 내 말 인용(가리지 않음), 판정 모델 요약. 결과는 drift/groups.jsonl에 두며, `report`는 이것을 읽기만 하고 호출하지 않습니다.\n" +
		"  - Claude CLI가 강제하는 것: 내장 도구 없음(--tools \"\"), 사용자·프로젝트·로컬 설정과 훅 없음(--restricted), CLAUDE.md·스킬·플러그인·MCP 서버 없음(--safe-mode, --strict-mcp-config), 슬래시 명령 없음, 권한 요청 거부, 세션 저장 안 함.\n" +
		"  - Codex CLI가 강제하는 것: 셸·실행·이미지·앱·플러그인·훅·메모리·하위 에이전트 도구 끔, 웹 검색 끔, 사용자 설정·규칙·프로젝트 설정 읽지 않음, 읽기 전용 샌드박스, 승인 없음. 그래도 도구 호출이 보이면 멈추고 기록하지 않습니다.\n" +
		"  - 프롬프트로만 요청하는 것(강제 아님): 대화 기록을 데이터로만 점검하고 JSON으로만 답할 것.\n" +
		"  - 점검 CLI는 내 환경을 물려받으므로 ANTHROPIC_BASE_URL, OPENAI_BASE_URL, 프록시 같은 설정이 적용됩니다.\n" +
		"  - drift는 로그에 지침 파일이 없는 Claude Code 세션에 프로젝트 폴더의 현재 CLAUDE.md, CLAUDE.local.md, AGENTS.md(와 전역 CLAUDE.md)를 붙입니다. --no-current-instructions로 끌 수 있습니다.\n" +
		"  - 대화에 남은 스크린샷은 로그에 있는 이미지 헤더에서 가로, 세로 크기만 읽습니다. PNG, GIF, WebP는 앞부분만, JPEG는 프레임 헤더가 나올 때까지 구간 헤더를 최대 4 MB, 64개까지 따라갑니다. 이미지는 디코딩하거나 저장하거나 해시하거나 보내지 않습니다.\n" +
		"  - 모든 명령은 로그에 나온 프로젝트 폴더(agy는 대화 데이터베이스의 작업 폴더도)에서 프로젝트 이름을 알려고 `git rev-parse`(읽기만 함)를 실행합니다.\n" +
		"  - Antigravity CLI: agy의 대화 데이터베이스(conversations/<id>.db와 -wal)는 메시지가 하나뿐인 대화에서 Leeway 자신의 판정 실행을 그 폴더로 알아보려고, 그리고 대화 기록에 작업 폴더가 없는 대화(와 \"내 설정\"의 Antigravity CLI 줄을 위해 agy 프로젝트마다 가장 최근 세션부터, 저장된 작업 폴더가 나올 때까지 그 앞 세션들)에서 agy가 저장한 작업 폴더를 알려고만 읽습니다(데이터베이스나 -wal이 64 MB를 넘으면 읽지 않고, 지금 있는 폴더이면서 홈 폴더가 아닐 때만 씁니다). 쓰는 것은 그 작업 폴더 경로뿐입니다. 전체 경로는 로그 분석 캐시에 남고, 리포트에는 거기서 만든 프로젝트 이름이 나옵니다. 데이터베이스의 다른 내용은 남기지 않습니다.\n" +
		"  - `report`는 지워진 로그와 사용하지 않은 기간을 구분하려고 Claude Code settings.json에서 설정 하나(cleanupPeriodDays, 대화 기록을 두는 기간)와 그 파일의 날짜를 읽습니다. 또 Claude Code가 로그를 지운 뒤에도 비교할 수 있도록 기간마다 비용을 숫자로만(사용액, 샌 비용, 습관별 금액, 세션 수. 글은 없음) 캐시의 compare/*.json에 저장합니다.\n" +
		"  - 로그에 되풀이하거나 실패한 명령이 있으면 `leak`과 `report`는 그 도구의 사용자 지침 파일(Claude Code의 CLAUDE.md, Codex의 AGENTS.override.md나 AGENTS.md, ~/.gemini의 AGENTS.md와 GEMINI.md)을 지금 상태로 메모리에 읽어, 두 번 실패하면 멈추라는 규칙이 이미 있는지만 봅니다(있는지 없는지만 씀). 찾은 문제가 지침 파일의 규칙을 인용하면 `report`와 `drift`는 같은 파일을 읽어, 문장 중간에서 잘린 규칙을 문장 처음부터 이 컴퓨터의 리포트에 보여 줍니다. 파일 내용은 보내지 않습니다.\n" +
		"  - \"내 설정\"을 위해 `report`는 Claude Code의 사용자, 프로젝트, 로컬 settings.json에서 skillOverrides만, Codex config.toml에서 project_doc_max_bytes 한 줄만 읽습니다. Antigravity CLI 줄을 위해서는 리포트를 만들 때 agy가 대화 데이터베이스에 저장한 프로젝트의 작업 폴더를 읽습니다(위와 같음). 거기서 저장소 뿌리까지와 ~/.gemini에서 AGENTS.md, GEMINI.md, rules/*.md를 통째로 메모리에 읽어 바이트 수를 세고 rules/ 안 파일의 맨 위 머리말을 보며, rules.json이 있는지 봅니다. 저장소 뿌리의 .gemini/config.json은 통째로 읽되 personal_customization_dir 한 값만 써서 사용자 이름을 채우고 그 폴더가 있는지 봅니다. 포함한 파일은 열지 않습니다. 남기는 것은 파일 이름, 바이트 수, 걸린 이유뿐이고 리포트에만 남습니다. 로그에서는 스킬 수, 설명 없이 실린 스킬 이름, 직접 부른 스킬의 이름과 횟수, CLAUDE.md 줄 수와 경로, AGENTS.md 크기와 마지막 줄바꿈 여부만 씁니다. Codex는 목록에 있는 스킬의 이름과 폴더, 그리고 도구 호출 입력에서 skills나 .system 폴더 다음의 폴더 이름과 SKILL.md나 scripts를 담은 폴더 이름(글자, 숫자, . _ - + @ 로만 된 이름만), 경로가 지나는 폴더마다의 해시와, 호출이 실행되는 폴더에 그 호출 속 상대 경로의 앞 최대 세 마디를 이은 해시(소금 없는 64비트 값)를 남깁니다. 해시는 스킬의 전체 경로를 알아보려고 두며, 알려진 경로라면 해시해서 맞춰 볼 수 있습니다. 명령과 그 밖의 글은 남기지 않습니다. 이 값은 로그 분석 캐시와 리포트에만 남고 비교 기록에는 넣지 않습니다.\n" +
		"  - 정밀 점검을 할 때마다 drift는 도구별로 숫자만 담은 기록을 캐시의 compare/checks.jsonl에 덧붙입니다. 기록에는 개수, 판정 모델과 규칙집, 기간, 세션을 고른 방식, 범위, 점검한 세션의 날짜와 세션 id가 들어갑니다(id는 그대로 저장하며, 결과 캐시에 이미 있는 것과 같습니다). 프로젝트 하나를 고른 범위는 설치마다 한 번 만드는 임의의 솔트(compare/salt)를 섞은 해시로만 저장하고, 이름은 저장하지 않습니다. 리포트도 비용을 숫자로만 compare/*.json에 저장합니다(가장 큰 세션 하나의 비중 포함). 글이나 경로는 없고, 400일보다 오래된 기록은 지웁니다.\n" +
		"  - LEEWAY_JUDGE_CMD를 설정하면 점검 CLI 대신 로컬 프로그램을 씁니다(drift가 알려 줌). LEEWAY_RELEASE_API는 `self-update --check`가 묻는 곳을 바꿉니다.\n" +
		"  - 가격은 로컬 가격표({prices})에서 가져오며 아무것도 내려받지 않습니다.",
	"privacy_agy_off":       "{dir}, {orca}(Orca 앱의 agy 홈) (읽지 않음: 이런 폴더가 없거나 settings.json에 \"agy\": false. --tool agy면 읽음)",
	"privacy_agy_places":    "{dir}, {orca}(Orca 앱의 agy 홈, 지금 {n}개. *는 16진수 32자이고 대화마다 하나). 이 홈들에서는 대화의 기록과 데이터베이스만 읽고 다른 파일은 읽지 않습니다",
	"privacy_paths":         "캐시: {cache}\n리포트: {reports}\n설정: {settings}\nClaude Code 로그: {claude}\nCodex 로그: {codex}\nAntigravity CLI 로그(실험): {agy}\nagy 판정(--model agy=agy나 settings.json의 \"judge\"로 agy를 판정 모델로 고른 경우에만): 실행 폴더 {agyjudge}(도구를 주지 않은 에이전트와 모든 도구를 거부하는 훅, 막힌 도구 시도는 {agyhook}), 실행마다의 검사 기록 {agylog}(id와 개수만, 글 없음). 판정 실행은 agy 자체의 대화 목록에도 저장됩니다",
	"folder_read":           "{tool} 로그를 읽음: {dir} (세션 파일 {n:,}개, 이 기간에 바뀐 것 {w:,}개)",
	"folder_absent":         "{dir}에 {tool} 로그가 없습니다(폴더 없음, {tool}은(는) 건너뜀).",
	"folder_missing":        "{tool} 로그 폴더 {dir}이(가) 없습니다. --claude-dir / --codex-dir / --agy-dir, settings.json, CLAUDE_CONFIG_DIR / CODEX_HOME / LEEWAY_AGY_DIR을 확인하세요.",
	"folder_unreadable":     "{tool} 로그 폴더 {dir}을(를) 읽을 수 없습니다: {err}",
	"folder_sub_unreadable": "  하위 폴더 {n}개를 읽지 못해 건너뛰었습니다.",
	"no_logs":               "Claude Code, Codex, Antigravity CLI 세션 파일을 찾지 못했습니다. 로그가 다른 곳에 있으면 --claude-dir / --codex-dir / --agy-dir을 쓰세요(또는 에이전트처럼 CLAUDE_CONFIG_DIR / CODEX_HOME을 설정).",
	"none_in_window":        "이 기간에 바뀐 세션 파일이 없습니다. 가장 최근 것은 {date}입니다. 더 긴 --since를 써 보세요(예: --since 90d).",
	"claude_retention":      "참고: Claude Code는 기본으로 30일이 지난 대화 기록을 지웁니다(cleanupPeriodDays). 여기서 가장 오래된 것이 {date}이므로, 그 앞 기간(또는 비교 기간)에는 Claude Code 데이터가 없습니다.",
	"reading":               "로그 파일 {n:,}개를 읽는 중(처음에는 오래 걸리고, 다음부터는 캐시를 씀) ...",
	"skip_more":             "  ... 그리고 {n}개 더",
	"skip_unreadable_n":     "열 수 없는 로그 파일 {n}개를 건너뛰었습니다.",
	"broken_lines":          "참고: JSON 객체가 아닌 로그 줄 {n}개를 건너뛰었습니다(대개 아직 쓰이는 중인 세션).",
	"settings_unreadable":   "경고: {path}를 읽지 못했습니다({err}). 그 설정이 적용되지 않을 수 있습니다.",
	"prices_unreadable":     "경고: {path}를 읽지 못했습니다({err}). 내장 가격표를 씁니다.",
	"settings_trailing":     "경고: {path}의 설정 뒤에 다른 글이 있습니다. 첫 JSON 객체만 쓰고 나머지는 읽지 않습니다.",
	"compare_unsaved":       "경고: 비교 기록을 저장하지 못했습니다({msg}). 캐시 폴더에 쓸 수 있게 될 때까지 다음 리포트가 이번 실행과 비교하지 못할 수 있습니다.",
	"unknown_records":       "참고: 이 버전이 모르는 종류의 로그 기록 {n}개를 무시했습니다({kinds}). 새 에이전트 버전은 다르게 기록할 수 있으니 알려 주세요.",
	"usage_format_changed":  "경고: Codex 로그 {n}개가 이 버전이 읽지 못하는 새 형식으로만 토큰 사용량을 기록해, 그 사용액이 합계에서 빠졌습니다.",
}

var privacyKO = "개인정보: 로그, 캐시, 리포트는 이 컴퓨터에만 있습니다. 밖으로 나가는 것은 두 가지입니다. 정밀 점검은 고른 세션마다 해당 제공사의 공식 CLI(claude -p 또는 codex exec)로 보내고, CLI는 설정된 곳(로그인한 계정, 또는 설정한 base URL이나 프록시)으로 CLI 자체 원격 측정과 함께 보냅니다. 점검 뒤에는 제공사마다 한 번, 그 제공사에서 점검한 문제(판정 모델이 이미 본 인용과 요약)로 묶기 호출을 합니다(--no-grouping으로 건너뜀). 그리고 `self-update --check`는 GitHub에 최신 릴리스 태그를 묻습니다. 그 밖에는 네트워크에 연결하지 않습니다(자세한 내용은 `privacy`)."

var privacyAgyKO = "개인정보: 로그, 캐시, 리포트는 이 컴퓨터에만 있습니다. 밖으로 나가는 것은 두 가지입니다. 정밀 점검은 고른 세션마다 그 세션의 판정을 맡은 공식 CLI(자기 세션에는 claude -p 또는 codex exec, Antigravity CLI 세션에는 agy 자신이나 --model agy=로 고른 CLI)로 보내고, CLI는 설정된 곳(로그인한 계정, 또는 설정한 base URL이나 프록시)으로 CLI 자체 원격 측정과 함께 보냅니다. 점검 뒤에는 제공사마다 한 번, 그 제공사에서 점검한 문제(판정 모델이 이미 본 인용과 요약)로 묶기 호출을 합니다(--no-grouping으로 건너뜀). 그리고 `self-update --check`는 GitHub에 최신 릴리스 태그를 묻습니다. 그 밖에는 네트워크에 연결하지 않습니다(자세한 내용은 `privacy`)."

var lowerTierKO = "아래 등급 판정 모델은 대화 기록에 없는 인용을 더 자주 지어냅니다. 인용된 위치를 직접 확인하세요."

var verdictKO = map[string]string{"agent_drift": "에이전트 이탈", "prompt_gap": "지시 부족", "minor_drift": "작은 이탈", "as_intended": "의도대로", "undeterminable": "판단 불가"}

// The English tables, kept for SetLang("en"). Set by variable initialization (which follows dependencies, not file
// names), so the merges in the init functions of other files may run in any order.
var (
	driftEN, cliEN, verdictEN = Drift, Cli, Verdict
	privacyEN, privacyAgyEN   = Privacy, PrivacyAgy
	lowerTierEN               = LowerTierWarning
)

func merged(en, ko map[string]string) map[string]string {
	out := make(map[string]string, len(en))
	for k, v := range en {
		out[k] = v
	}
	for k, v := range ko {
		if !KeepEnglish[k] {
			out[k] = v
		}
	}
	return out
}

// CliIn is a cli text in lang ("ko" or "en"), for a line said before SetLang (a key missing in Korean is English).
func CliIn(lang, key string) string {
	if v, ok := cliKO[key]; ok && lang == "ko" {
		return v
	}
	return cliEN[key]
}

// DriftEN is a drift text in English, whatever SetLang chose: for text that is stored (a judge log outcome, a
// results.jsonl error) while the screen shows Drift[key].
func DriftEN(key string) string { return driftEN[key] }

// SetLang switches the interface text of the drift and report commands (and the shared folder and privacy lines)
// to lang ("ko" or "en"). Text that is part of the judge input or of stored results stays English.
func SetLang(lang string) {
	if lang == "ko" {
		Drift, Cli, Verdict = merged(driftEN, driftKO), merged(cliEN, cliKO), merged(verdictEN, verdictKO)
		Privacy, PrivacyAgy, LowerTierWarning = privacyKO, privacyAgyKO, lowerTierKO
		return
	}
	Drift, Cli, Verdict = driftEN, cliEN, verdictEN
	Privacy, PrivacyAgy, LowerTierWarning = privacyEN, privacyAgyEN, lowerTierEN
}
