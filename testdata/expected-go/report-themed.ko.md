# AI 코딩 에이전트 활용 종합: 나쁨

2025-12-21 – 2026-01-20

| | 등급 (좋음 · 보통 · 나쁨) | 내용 |
|:--|:--|:--|
| 요청대로 했는지 | **나쁨** | 세션 9개 중 6개에서 크게 엇나감 · 그중 6개 줄이면 좋음 |
| 습관으로 샌 비용 | **나쁨** | $5.36 중 $2.55 (48%) · $2.28 줄이면 좋음 |

> **!** 직접 고친 규칙집 v2.1-b636272b+t2로 점검했습니다. 이 리포트의 검증 수치는 기본 규칙집 v2.1-cf92779d로 잰 것입니다

### 먼저 고칠 것: 이 규칙을 CLAUDE.md에 적어 두세요

세션 9개 중 4개에서 이미 한 말을 어겼습니다. 그중 같은 요청이 세션 3개에서 반복됐습니다: **Keep existing tables as they are**

[Claude Code docs](https://code.claude.com/docs/en/memory.md) · [Codex docs](https://learn.chatgpt.com/docs/agent-configuration/agents-md) · **→ [사례 보기](#f-drift-broke-chat)**

다음: [긴 로그 붙이지 않기](#f-leak-big-output) · [어긴 규칙 구체화하기](#f-drift-broke-file)

---

<a id="f-drift-broke-chat"></a>
## 고칠 것 1 / 3: 이 규칙을 CLAUDE.md에 적어 두세요

**세션 9개 중 4개에서 이미 한 말을 어겼습니다.**

> 그중 같은 요청이 세션 3개에서 반복됐습니다:  
> **Keep existing tables as they are**  
> 내가 한 말:  
> “keep the table as it is”  
> “표는 그대로 둬”  
> “deja la tabla como está”  
> _Claude Code 판정 모델이 같은 뜻의 말끼리 묶었습니다. 규칙 초안도 이 모델이 썼습니다_

Claude Code는 세션을 시작할 때마다 이 파일을 읽습니다. [Claude Code docs](https://code.claude.com/docs/en/memory.md) · [Codex docs](https://learn.chatgpt.com/docs/agent-configuration/agents-md)

_확실성: 확실_

CLAUDE.md에 넣을 규칙 초안입니다. 고친 뒤 붙여 넣으세요.

```text
Do not change or remove existing tables unless I ask you to edit them.
```

**에이전트가 내가 이미 한 말을 어겼습니다.**

> 나 (앞서): “keep the table as it is”  
> 에이전트가 한 일: The agent removed a table the user asked to keep.  
> 나 (그다음): “I said keep the table”

→ 내가 짚어 준 뒤 그 세션 안에서 고쳐졌습니다.

**에이전트가 내가 이미 한 말을 어겼습니다.**

> 나 (앞서): “표는 그대로 둬”  
> 에이전트가 한 일: The agent removed a table the user asked to keep.  
> 나 (그다음): “표는 그대로 두라고 했잖아”

→ 내가 짚어 준 뒤 그 세션 안에서 고쳐졌습니다.

<a id="f-leak-big-output"></a>
## 고칠 것 2 / 3: 긴 로그는 대화에 붙이지 마세요

**긴 출력이 대화에 남아서 3번, $1.33가 나갔습니다. 한 세션에서만 $1.32가 나갔습니다.**

입력이 길어질수록 모델의 정확도가 떨어집니다. [출처](https://www.trychroma.com/research/context-rot)

_확실성: 측정값_

<a id="f-drift-broke-file"></a>
## 고칠 것 3 / 3: 어긴 규칙을 확인할 수 있게 구체적으로 고치세요

**서로 다른 규칙 1개를 세션 1개에서 어겼습니다. 예:**

> CLAUDE.md에 있던 규칙: “표는 지우지 말고 그대로 유지할 것”

문서에 따르면 무시되는 규칙에 IMPORTANT를 붙여도 잘 고쳐지지 않습니다. 확인할 수 있는 규칙이나 훅이 더 낫습니다. [출처](https://code.claude.com/docs/en/best-practices.md)

_확실성: 가능성 높음_

**에이전트가 CLAUDE.md에 있던 규칙을 어겼습니다.**

> CLAUDE.md에 있던 규칙: “표는 지우지 말고 그대로 유지할 것”  
> 에이전트가 한 일: x  
> 나 (그다음): “표는 그대로 두라고 했잖아”

→ 내가 짚어 준 뒤 그 세션 안에서 고쳐졌습니다.

## 잘 되고 있는 것

- **9 / 9** 문제는 그 세션 안에서 해결됐습니다

## 어디서 엇나갔고, 돈은 어디로 샜나

### 에이전트가 엇나간 곳

가장 잦은 문제는 '이미 한 말을 어김'입니다. 세션 9개 중 4개에서 있었습니다.

| | 내용 |
|:--|--:|
| 이미 한 말을 어김 | 9개 중 4개 |
| 지시 파일의 규칙을 어김 | 9개 중 1개 |
| 에이전트 실수를 내가 바로잡음 | 9개 중 1개 |

_막대마다 이 문제가 한 번이라도 있었던 점검 세션 수입니다. 크고 작은 것을 모두 셉니다. 한 세션에 문제가 여러 개일 수 있어서 막대를 더하면 세션 수보다 큽니다._

"에이전트 실수를 내가 바로잡음"(세션 1개)은 조언이 일반적이어서 리포트 앞쪽의 고칠 것 세 가지에 넣지 않았습니다. 찾아보기에 있습니다.

### 돈이 샌 곳

가장 많이 샌 곳은 '긴 출력을 대화에 남기기'($1.33)입니다. 습관으로 샌 돈은 모두 $2.55이고, 전체 사용액은 $5.36입니다.

| | 내용 |
|:--|--:|
| 긴 출력을 대화에 남기기 | $1.33 (52%) |
| 세션 중간에 모델 바꾸기 | $0.58 (23%) |
| 오래 쉬고 이어 쓰기 | $0.35 (14%) |
| 실패하는 명령 되풀이 | $0.10 (3.9%) |
| 같은 파일 다시 읽기 | $0.02 (0.8%) |

_막대는 습관으로 샌 $2.55 중 비중입니다. 기타는 로그에 원인이 남지 않은 비용입니다._

### 도구별 판정 모델이 매긴 결과

- Claude Code · 판정 모델 Claude Opus 5.5: 크게 엇나감 4 · 판단 못 함 2
- Codex · 판정 모델 GPT-6.2 Astra: 크게 엇나감 2 · 요청대로 1

_두 판정 모델은 기준이 조금 다릅니다. 막대를 서로 비교하지 말고 따로 보세요._

아직 정밀 점검하지 않음: 이 기간의 Claude Code 세션 2개. 무엇을 점검할지 보려면(아무것도 보내지 않음): agent-leeway drift --dry-run --tool claude --since 30d

## 찾아보기

리포트의 나머지 내용을 모두 담았습니다.

### 그 밖에 고칠 것

<a id="f-drift-mistake"></a>
#### 일찍 멈추고, 두 번 고쳐도 안 되면 새로 시작하세요

**세션 1개에서 에이전트의 실수를 바로잡았습니다.** Codex에서는 작업 중에 Enter를 눌러 지금 차례의 방향을 바로잡을 수 있습니다. [Codex docs](https://learn.chatgpt.com/docs/prompting)

_확실성: 확인 필요 · Codex 판정 모델만 찾음, 이 판정 모델은 더 많이 짚는 편_

**에이전트가 실수했고, 내가 짚어 줘야 했습니다.**

> 에이전트가 한 일: x  
> 나 (그다음): “실패하는 테스트를 고쳐”

→ 내가 짚어 준 뒤 그 세션 안에서 고쳐졌습니다.

<a id="f-leak-long-break"></a>
#### 오래 쉬었다면 새 세션으로 시작하세요

**오래된 세션을 이어 쓰다가 4번, $0.35가 나갔습니다. 한 세션에서만 $0.17가 나갔습니다.** 쉬는 동안 캐시가 사라져서 대화 전체가 다시 청구됩니다. [Claude Code docs](https://code.claude.com/docs/en/prompt-caching.md)

_확실성: 측정값_

<a id="f-leak-mid-switch"></a>
#### 모델은 시작할 때 정하세요

**세션 중간에 바꾸느라 5번, $0.58가 나갔습니다. 한 세션에서만 $0.44가 나갔습니다.** 모델마다 캐시가 따로라서, 바꾸면 대화 전체를 다시 읽습니다. [Claude Code docs](https://code.claude.com/docs/en/prompt-caching.md) · [Leeway 측정](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

_확실성: 측정값_

<a id="f-leak-let-repeat"></a>
#### 두 번 실패하면 멈추라고 적어 두세요

**같은 명령을 되풀이하거나 실패해서 13번, $0.10가 나갔습니다. 한 세션에서만 $0.04가 나갔습니다.** 내 로그를 직접 잰 값입니다. [Leeway 측정](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

_확실성: 측정값_

`모든 프로젝트 · ~/.claude/CLAUDE.md`

```text
같은 단계가 연속 두 번 실패하거나 같은 명령을 세 번째로 그대로 실행하기 전에는 멈추고 원인을 보고한다.
```

`모든 프로젝트 · ~/.codex/AGENTS.md`

```text
같은 단계가 연속 두 번 실패하거나 같은 명령을 세 번째로 그대로 실행하기 전에는 멈추고 원인을 보고한다.
```

<a id="f-drift-prompt"></a>
#### 시작하기 전에 원하는 결과를 적어 주세요

**세션 9개 중 1개에서 요청에 빠진 내용이 있었습니다.** 구체적으로 적은 지시일수록 더 잘 지킵니다. [Claude Code docs](https://code.claude.com/docs/en/memory.md)

_확실성: 확인 필요 · 판정 모델이 가장 덜 찾는 원인이라 실제로는 더 있을 수 있음_

**요청에 원하는 내용이 빠져 있었습니다.**

> 에이전트가 한 일: x  
> 나 (그다음): “차트를 추가해 줘”

→ 내가 짚어 준 뒤 그 세션 안에서 고쳐졌습니다.

`데모 프로젝트 · CLAUDE.md`

```text
표는 유지하고 차트만 추가해 줘.
```

### 문제가 있었던 세션

점검한 세션 9개 중 7개에 문제가 하나 이상 있었습니다. 심한 것부터 보여 줍니다.

#### 크게 엇나감 · 데모 프로젝트 · `000000000104` · Claude Code

- U3 · 바로잡음 · 되돌림·다시 함: “표는 그대로 두라고 했잖아”
  - 판정 모델 요약: x
- U1 · 바로잡음 · 작은 수정: “차트를 추가해 줘”
  - 판정 모델 요약: x

#### 크게 엇나감 · 코덱스 · `000000000201` · Codex

- U1 · 바로잡음 · 되돌림·다시 함: “실패하는 테스트를 고쳐”
  - 판정 모델 요약: x
- U2 · 바로잡음 · 되돌림·다시 함: “문서도 고쳐”
  - 판정 모델 요약: x

#### 크게 엇나감 · proyecto-demo · `000000000103` · Claude Code

- U2 · 바로잡음 · 되돌림·다시 함: “te dije que dejaras la tabla”
  - 판정 모델 요약: The agent removed a table the user asked to keep.

#### 크게 엇나감 · proyecto · `000000000202` · Codex

- U2 · 바로잡음 · 되돌림·다시 함: “te dije que dejaras la tabla”
  - 판정 모델 요약: x

#### 크게 엇나감 · demo-project · `000000000101` · Claude Code

- U2 · 바로잡음 · 되돌림·다시 함: “I said keep the table”
  - 판정 모델 요약: The agent removed a table the user asked to keep.

#### 크게 엇나감 · demo-project · `000000000102` · Claude Code

- U2 · 바로잡음 · 되돌림·다시 함: “표는 그대로 두라고 했잖아”
  - 판정 모델 요약: The agent removed a table the user asked to keep.

#### 판단 못 함 · panel · `000000000107` · Claude Code · 출처 불분명

- U1 · 바로잡음 · 되돌림·다시 함: “Rename the helper”
  - 판정 모델 요약: x

### 점검 방법

- **무엇을 읽었나**: 이 컴퓨터에 있는 Claude Code·Codex 로그, 2025-12-21부터 2026-01-20까지. 세션 13개.
- **어떻게 점검했나**: 각 도구의 모델이 정해진 기준(v2.1-b636272b+t2)에 따라 세션을 하나씩 읽었습니다. 두 판정 모델은 기준이 조금 달라서 결과를 섞지 않았습니다.
- **금액은 어디서**: API 정가 기준이고, 가격표는 2026-11-22에 확인했습니다. 구독 요금은 이렇게 청구되지 않습니다.
- **개인정보**: 이 페이지는 이 컴퓨터에서 만들었고, 만드는 동안 아무것도 밖으로 보내지 않았습니다.
- 직접 고친 규칙집 v2.1-b636272b+t2로 점검했습니다. 이 리포트의 검증 수치는 기본 규칙집 v2.1-cf92779d로 잰 것입니다
- 세션 2개는 직접 대화인지 자동화인지 가릴 수 없어 직접 대화로 셌습니다.
- 점검 프로그램: LEEWAY_JUDGE_CMD.
- 인용 검사: 인용 17개 중 1개를 원문에서 못 찾음, 인용을 하나도 못 찾아 버린 사건 1건.
- 주제 1개는 묶기 단계에서 나왔습니다. 점검 뒤 도구마다 한 번 호출해 문제를 뜻으로 묶었고, 보이는 인용은 로그에 있는 내 말 그대로입니다.
- 아직 정밀 점검하지 않음: 이 기간의 Claude Code 세션 2개. 무엇을 점검할지 보려면(아무것도 보내지 않음): agent-leeway drift --dry-run --tool claude --since 30d

[방법과 알려진 한계 전체 보기](https://github.com/Mango-Juice/agent-leeway/blob/main/docs/validation.md)

[진단이 틀렸다고 생각되면 GitHub에 알려 주세요(버전만 미리 채워집니다)](https://github.com/Mango-Juice/agent-leeway/issues/new?template=wrong-diagnosis.yml&version=0.1.0-dev)
