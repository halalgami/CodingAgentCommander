# Routed-session probe baseline

Produced by `scripts/routed-probe.py` against Commander's live LiteLLM proxy (LiteLLM 1.83.9,
Claude Code 2.1.335) on 2026-12-03, before the native-feel plan
(`docs/superpowers/plans/2026-12-03-ergo-native.md`). Later tasks compare against this.
Prompts are synthetic.

## `tools` — one Read tool; pass = `tool_use:Read` and `usage.input_tokens > 0`

Plain and `--stream` gave the same pass/fail for every model.

| Result | Models |
| --- | --- |
| Pass (31) | Bedrock Claude Haiku 5.5, Opus 5.5, Sonnet 5.5; Bedrock Mistral Large 3, gpt-oss-120b, Qwen3-VL-235B, Qwen3-Coder-30B; Ergo (`bedrock-us-amazon-ergo-1-0`); Ollama deepseek-v4-pro:0813, glm-5.3, kimi-k2.6, minimax-m3, kimi-k3, gpt-oss:20b, nemotron-3-super, deepseek-v4.1-flash, glm-5.3-flash, mistral-large-4, glm-5.2, kimi-k2.7-code, gpt-oss:120b, gemma4:31b, nemotron-3-ultra |
| Fail: retired upstream | Ollama minimax-m2.7, nemotron-3-nano:30b, mistral-large-3:675b. Ollama returns 500 `"<model> was retired on November 9, 2026. Try glm-5.3-flash:cloud."` |
| Fail: account policy | Bedrock Claude Fable 5.1: 400 `data retention mode 'default' is not available for this model`. Fable on Bedrock requires the account/project data-retention mode `aws_review` (Bedrock "Data retention" docs). This is an account governance decision, not a Commander defect. |

Reasoning text visible despite Ollama `think: false`: gpt-oss:20b, gpt-oss:120b, mistral-large-4 (non-streamed only).
gpt-oss publishes no "off" level (`["low","medium","high"]`); mistral-large-4 publishes no levels. Input to Task 8c.

## `cache` — ~9k-token cached system prompt, second call

| Family | `cache_read_input_tokens` |
| --- | --- |
| Bedrock Claude (Sonnet 5.5) | 13303 |
| Ergo | 12411 |
| Bedrock Mistral Large 3 | 0 |
| Bedrock gpt-oss-120b | 0 |
| Bedrock Qwen3-Coder-30B | 0 |
| Ollama glm-5.3 | 0 |

## `image` — 1×1 PNG in the user turn

| Model | Result |
| --- | --- |
| Bedrock Claude Sonnet 5.5 | 200 |
| Ollama kimi-k3 | 200 |
| Ergo | 400 `This model doesn't support the image content block that you provided` |
| Ollama glm-5.3 | 500 `this model does not support image input` |

## `websearch` — Claude Code's server tool `web_search_20250305`

| Model | Result |
| --- | --- |
| Bedrock Claude Sonnet 5.5 | 400 `Input tag 'web_search_20250305' found using 'type' does not match any of the expected tags` |
| Ergo | 200, text only: no search result blocks, so no search happened |
| Ollama glm-5.3 | 200, text only: no search result blocks, so no search happened |

WebSearch is not functional on any routed model today (plan: "Later").

## Manual (Task 0 step 3)

Pending: one interactive Bedrock Claude and one Ollama session, each doing one tool call and then `/compact`.

## Phase B verification — 2026-12-05 (branch `feat/ollama-path`, installed build)

Same proxy and Claude Code versions as above. Owner's in-app checks: all passed.

- **`tools --all`:** unchanged from the baseline. The only failures were the 3 retired Ollama models and Fable 5.1 (account policy).
  - kimi-k3 failed once: it wrote that it had read the file but made no tool call.
  - Three reruns passed 3/3, so that failure was the model's own variance.
- **`realtrip --all` (plain):** every non-retired model passes, which meets the Phase B gate.
  - Before the Ollama tool-call fix, 8 of 19 Ollama models failed here.
- **`realtrip --all --stream`:** every non-retired model passes.
  - The first streamed run had failures caused by the probe itself: its stream parser dropped `input_json_delta` and `signature_delta`, so it replayed tool calls with empty input.
  - The parser was fixed in the same branch, and the streamed run was repeated.
- **Ollama "off":** results match how each model publishes its levels.
  - glm-5.2 and kimi-k3 return no thinking (31 and 35 output tokens).
  - glm-5.3 publishes no "off" level and still thinks, which is expected.
- **Effort:** Ergo and Bedrock gpt-oss accept `low` and `high` (200).
  - The probe's `effort` prompt (17×23) is too easy to separate the levels by token count.
  - The evidence that the levels take effect is the earlier gpt-oss run: low used 142–249 output tokens, high used 2510–4728.
- **Ergo `thinking`:** the summary text is returned when the display is not omitted.

## Phase C verification — 2026-12-05/06 (branch `feat/capability-layer`, installed build)

Probes used `--tag` with a live session's tag (profile "Ollama Cloud first", AWS guard on). Owner checks:
- WebSearch in a routed session showed "Did 1 search" with sources.
- The "Starting/Resuming…" card showed while a session launched.

- **`websearch`:** Ollama models get `server_tool_use` and `web_search_tool_result` with 8 results, plain and streamed.
  - Bedrock models get the explicit note "Web search is blocked by the AWS guard in profile Ollama Cloud first…", which is the intended guard behaviour.
  - Commander's log showed the session's tag arriving on a real search: `kind=search backend=ollama status=ok`.
- **`document --all`:** every model reads the PDF phrase, with two exceptions:
  - Bedrock Claude Fable 5.1 (account data-retention policy, as before).
  - Bedrock Mistral Large 3 rejects the probe's synthetic tool-call id `toolu_p1` (it needs 9 alphanumeric characters). The PDF text itself was extracted fine. This is a known LiteLLM/Mistral id-format issue that can also appear after swapping a Claude session to Mistral.
- **`image` / `image-white` / `image-opaque` --all** (dark text on transparent, white text on transparent, dark text on opaque):
  - First run: about ten Ollama vision models saw the transparent image as solid black, and two invented text ("GOOD 50", "giraffe").
  - **Fix:** transparent images for vision models are now flattened onto a contrasting background.
  - Second run: every Ollama vision model reads all three images.
  - The Bedrock OCR-path models (Qwen3-VL, Qwen3-Coder, gpt-oss) then refused. All three images have text under the 40-character threshold, and the short-text message began "Little or no text was found…".
  - **Fix:** the text first, then a caveat. Wording was chosen by a live A/B test.
  - Final run on the affected models (Bedrock Qwen3-VL, Qwen3-Coder, gpt-oss and Ergo; Ollama gpt-oss:120b and glm-5.4): **18/18 read**.
- **`realtrip --all`:** 34/35 plain, 33/35 streamed. The failures are Fable, plus muse-spark-open once, which asked permission instead of answering. No regressions.

**Open items:**
- **Proxy after a restart:** when Commander restarts, surviving tmux sessions have no proxy until a routed launch or swap starts it. Their next message fails with a connection error. This is Phase B lifecycle.
- **Subagent tag (C-E9): verified on 2026-12-06.** An Explore subagent in a routed session ran 9 web searches, and every one reached Commander with the parent session's tag (`kind=search backend=ollama status=ok`). The log holds no untagged capability request. Subagents therefore get the same profile and guard as their session. Native Anthropic sessions never use the proxy.
