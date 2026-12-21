package messages

// Antigravity CLI (agy) judging. It is off by default: Antigravity CLI sessions are judged only when the user
// chooses a judge for them, --model agy=agy (agy itself, Gemini 4 Neon Medium, on the user's agy plan) or
// agy=claude / agy=codex (that provider), on the command line or in settings.json "judge". Each choice has its
// consent text, shown in the plan before the confirmation; judging with agy itself starts it with agy_notice.
var driftAgy = map[string]map[string]string{
	"en": {
		"agy_off":          "{n} Antigravity CLI session(s) were not checked. Judging with agy itself is off by default (to turn it on: --model agy=agy).",
		"agy_off_why":      "The in-depth check of Antigravity CLI sessions is off by default; whether Leeway's use is permitted is for Google to decide. If you like, they can be judged with Claude Code or Codex (excerpts of your conversations go to that company), or judging with agy itself can be turned on.",
		"agy_notice":       "Check: Leeway runs your installed agy on your account. Whether this use is permitted under Google's terms is for Google to decide. https://antigravity.google/docs/faq",
		"agy_untested":     "agy {v} is not the version the judge lock-down was checked on ({tested}); its tool blocking may differ. Every call is still checked, and a tool that runs stops the check.",
		"by_tool_agy":      "Sessions in the window: Claude Code {claude} · Codex {codex} · Antigravity CLI {agy}",
		"by_tool_agy_only": "Sessions in the window: Antigravity CLI {agy}",
		"agy_consent_agy": "The {n} Antigravity CLI session(s) are judged by agy itself, on your own agy login, so they use your agy plan's usage. " +
			"Leeway asks agy to turn AI credits off for these runs and stops at the first credit or quota message. Tools are set to be blocked; " +
			"if a run shows that a tool ran, its result is dropped and the check stops. Each judge run stays in your agy conversation list; " +
			"Leeway leaves it out when it reads your logs.",
		"agy_consent_ext": "The {n} Antigravity CLI session(s) go to {provider}: to be judged, excerpts of your Gemini conversations (your " +
			"requests, the agent's last replies, counts of its commands and edited file names) are sent to {provider} through your {cli} " +
			"login, under that company's terms.",
		"plan_line_agy": "{n} sessions in the window; the {m} most recent not checked yet will be checked (one judge call per session). " +
			"They use your agy plan's usage; at API list prices that is about ${usd:.2f}.",
		"plan_line_mixed": "{n} sessions in the window; the {m} most recent not checked yet will be checked (one judge call per session). " +
			"The {k} checked with {cli}: on a subscription this counts against your plan's usage; with an API key it costs about ${usd:.2f} at list prices. " +
			"The {a} checked by agy use your agy plan's usage; at API list prices that is about ${ausd:.2f}.",
		"est_total_mixed": "  Estimated total ${usd:.2f}: the {cli} part, ${a:.2f} at API list prices, is billed to whatever account the CLI is logged in with " +
			"(plan quota on a subscription, money on an API key); the agy part, ${b:.2f} converted at API list prices, is judged on your agy plan's usage (AI credits off, as asked){budget}",
		"cli_both":                  "Claude Code and Codex",
		"est_total_agy":             "  Estimated total ${usd:.2f}, converted at API list prices. agy judges on your agy plan's usage (AI credits off, as asked){budget}",
		"cut_agy":                   "Antigravity CLI sessions: only the {k} most recent of the {total} not checked yet are taken (the default for agy; --max-sessions N sets another number, 0 = all).",
		"includes_instructions_agy": "Each Antigravity CLI excerpt includes the current GEMINI.md and AGENTS.md of ~/.gemini and of the project folder (--no-current-instructions turns this off).",
		"agy_blocked_tool":          "agy judging is refused: a tool may have run in the agy judge run {id} of {at} (agy {v}). It stays refused on this agy version until you allow it again with --agy-unlock, after checking why.",
		"agy_blocked_cut":           "agy judging is refused: the agy judge run {id} was not checked when it ended (the check that ran it did not record how it ended, for example because Leeway was ended mid-run or agy saved its transcript late; it could no longer be going after {at}), and its saved transcript has a tool step that is not shown as blocked (agy {v}). It stays refused on this agy version until you allow it again with --agy-unlock, after checking why.",
		"agy_pending_tool":          "agy judging is skipped in this run: an agy judge run started at {at} may still be going in another check, and its transcript already has a tool step that is not shown as blocked. That check records it. It can no longer be going after {deadline}; if it is still not recorded then, a later check reads its transcript again and refuses agy judging if a step there still may have run. Run this one again after that check ends.",
		"agy_cut_unrecorded":        "agy judge runs that an ended Leeway left unchecked could not be recorded, so the check stopped (nothing was judged):",
		"agy_blocked_perm":          "agy judging is refused: the agy judge run {id} of {at} ran in permission mode \"{perm}\", not request-review (agy {v}). It stays refused on this agy version until you allow it again with --agy-unlock, after checking why.",
		"agy_unlocked":              "agy judging is allowed again for these (recorded in the judge logs of this cache and the default one).",
		"agy_unlock_dry":            "--agy-unlock only records which refusals are released and judges nothing, so it is not used with --dry-run. Run it on its own, then the dry run.",
		"agy_unlock_none":           "Nothing to release: no agy judging refusal is left unreleased (nothing was written).",
		"agy_unlock_list":           "--agy-unlock releases these {n} refusal(s), each by its judge run:",
		"agy_unlock_item":           "  {id}  {at}  {kind}  agy {v}",
		"agy_unlock_unwritten":      "The release could not be written to {path}: {msg}",
		"agy_unlock_in_default":     "It was recorded in {paths}, the default cache's judge log, which every check reads, so the release holds for every check; this cache's judge log does not have it (above).",
		"agy_unlock_partial":        "It was recorded only in {paths}, not in the default cache's judge log: a check with another cache still refuses until it is written there too.",
		"agy_refusal_tool":          "a tool may have run",
		"agy_refusal_cut":           "cut, a tool step not shown as blocked",
		"agy_refusal_perm":          "another permission mode",
		"agy_log_unreadable":        "agy judging is refused: a judge log cannot be read ({msg}); a refusal in it would be missed. Fix its permissions or move it away, then run again.",
		"timeout_positive":          "--timeout must be longer than 0 (a time limit for each judge call).",
		"agy_no_effort":             "The agy judge model {model} has no thinking effort in its name; agy logs and bills a model by that full name. Name it with the effort, for example --model agy=agy:{model}-medium.",
		"agy_model_not_taken":       "agy did not take the model {model}, so the check stopped; the {done} sessions already checked are kept. To go on, choose the model yourself (--model agy=agy:<model>, agy=claude or agy=codex) and run the dry run again.",
		"agy_model_other":           "agy answered with another model than the one asked for, so the check stopped; the {done} sessions already checked are kept. To go on, choose the model yourself (--model agy=agy:<model>, agy=claude or agy=codex) and run the dry run again.",
		"agy_no_judge_model":        "{n} Antigravity CLI session(s) not judged: --model agy= names no model, and agy's own default model is not used without being named. Choose one with --model agy=agy (Gemini 4 Neon Medium), agy=agy:<model>, agy=claude or agy=codex.",
		"grouping_agy":              "Grouping is not available for Antigravity CLI sessions; the agy grouping setting is ignored.",
		"agy_shim":                  "the agy found is a batch shim ({name}), so agy judging cannot run: Leeway's own agy arguments (the --settings JSON) have characters cmd.exe would interpret. Put agy's native executable first on PATH, or judge agy sessions with --model agy=claude or agy=codex",
		"agy_perm_other":            "agy ran with permission mode {perm}, not the {want} that Leeway set; agy judging is stopped",
		"agy_perm_none":             "agy did not say which permission mode the run used, so it cannot be told it was the {want} that Leeway set; agy judging is stopped",
		"agy_log_unwritten":         "An agy judge record could not be written ({msg}); a later check may not know this judge run or what it tried. Check the cache folder before judging with agy again.",
	},
	"ko": {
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
		"agy_perm_none":             "agy가 이번 실행의 권한 모드를 알리지 않아 Leeway가 정한 {want}였는지 알 수 없습니다. agy 판정을 멈춥니다",
		"agy_log_unwritten":         "agy 판정 기록을 쓰지 못했습니다({msg}). 다음 점검이 이 판정 실행이나 그 실행이 시도한 것을 모를 수 있습니다. agy로 다시 판정하기 전에 캐시 폴더를 확인하세요.",
	},
}

func init() {
	for k, v := range driftAgy["en"] {
		Drift[k] = v // the same map as driftEN, whichever init runs first
	}
	for k, v := range driftAgy["ko"] {
		driftKO[k] = v
	}
}
