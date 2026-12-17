// Package router manages a local LiteLLM proxy for routed (non-Anthropic) models.
package router

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/halalgami/CodingAgentCommander/internal/bedrock"
	"github.com/halalgami/CodingAgentCommander/internal/config"
)

// litellmModel maps a catalog upstream to the LiteLLM model string. Claude Code
// only speaks the Anthropic protocol, so LiteLLM bridges every request through
// its /v1/messages handler. For "openai/*" upstreams that bridge routes to the
// OpenAI *Responses* API (/responses), which OpenAI-compatible gateways like
// OpenCode Go/Zen don't serve (they serve /chat/completions) — yielding a 404.
// Rewriting to LiteLLM's "hosted_vllm/*" provider forces /chat/completions,
// which those gateways do serve. Users still write the natural "openai/<id>".
func litellmModel(upstream string) string {
	if rest, ok := strings.CutPrefix(upstream, "openai/"); ok {
		return "hosted_vllm/" + rest
	}
	return upstream
}

type llmParams struct {
	Model              string `yaml:"model"`
	APIBase            string `yaml:"api_base,omitempty"`
	APIKey             string `yaml:"api_key,omitempty"`
	AWSAccessKeyID     string `yaml:"aws_access_key_id,omitempty"`
	AWSSecretAccessKey string `yaml:"aws_secret_access_key,omitempty"`
	AWSSessionToken    string `yaml:"aws_session_token,omitempty"`
	AWSRegionName      string `yaml:"aws_region_name,omitempty"`
	// Think disables Ollama's reasoning mode. A POINTER because false is the
	// meaningful value: a plain bool with omitempty would be dropped, which is
	// exactly the failure this field exists to prevent.
	Think *bool `yaml:"think,omitempty"`
	// Ollama on this machine only: the context chosen at install (Ollama's own
	// default silently truncates), how long the model stays loaded, and a
	// request timeout long enough for a cold load.
	NumCtx    int    `yaml:"num_ctx,omitempty"`
	KeepAlive string `yaml:"keep_alive,omitempty"`
	Timeout   int    `yaml:"timeout,omitempty"`
}

// LocalKeepAlive and LocalTimeout are the same for every local entry, so a
// role change never changes the yaml (and never restarts the shared proxy).
const (
	LocalKeepAlive = "15m"
	LocalTimeout   = 600
)

// ollamaCloudKeyEnv is the name the Ollama Cloud key goes by inside the
// proxy. Not OLLAMA_API_KEY: LiteLLM's ollama paths read that env on their
// own for any request that has no key (main.py ollama_chat, and the startup
// /api/show lookup), which would send the cloud key to a local server.
const ollamaCloudKeyEnv = "COMMANDER_OLLAMA_CLOUD_KEY"

// ProxyEnvName is the env var name a keychain ref is given in the proxy
// process. Only the Ollama Cloud key is renamed (see ollamaCloudKeyEnv).
func ProxyEnvName(ref string) string {
	if ref == config.OllamaKeyEnv {
		return ollamaCloudKeyEnv
	}
	return ref
}

// Options carries runtime-dependent bits GenerateConfig can't derive from the
// model catalog alone.
type Options struct {
	// AWSSessionToken wires aws_session_token from the env for bedrock models.
	// Set only when a token is actually present — an empty token breaks SigV4.
	AWSSessionToken bool
	// CapabilityURL and CapabilityToken point the commander-websearch entry at
	// Commander's own Anthropic-compatible search endpoint (phase C, C-E11).
	// Empty URL: no entry (the delegate proxy).
	CapabilityURL   string
	CapabilityToken string
}

// Capability layer env for the hook (phase C). The hook skips the layer when
// CapabilityURLEnv is unset.
const (
	CapabilityURLEnv   = "COMMANDER_CAPABILITY_URL"
	CapabilityTokenEnv = "COMMANDER_CAPABILITY_TOKEN"
	SessionsFileEnv    = "COMMANDER_SESSIONS_FILE"
	NativeMediaEnv     = "COMMANDER_NATIVE_MEDIA"
)

// WebsearchModel is the model entry the hook reroutes Claude Code's WebSearch
// side call to; its upstream is Commander's /capability/anthropic endpoint.
const WebsearchModel = "commander-websearch"

// NativeMedia lists, per routed model, the block kinds it reads itself
// ("image", "document"); the hook doesn't send those to Commander. Models that
// read neither are absent.
func NativeMedia(models []config.Model) map[string][]string {
	out := map[string][]string{}
	for _, m := range models {
		if !m.IsRouted() {
			continue
		}
		var kinds []string
		if config.SupportsVision(m) {
			kinds = append(kinds, "image")
		}
		if config.SupportsPDF(m) {
			kinds = append(kinds, "document")
		}
		if len(kinds) > 0 {
			out[m.ID] = kinds
		}
	}
	return out
}

// OllamaAPIBaseEnv is the env var LiteLLM's ollama provider falls back to when
// no api_base is passed.
const OllamaAPIBaseEnv = "OLLAMA_API_BASE"

// ModelInfoEnv returns the env the proxy needs so its STARTUP model-info lookup
// reaches the same host the models are served from.
//
// While building the router, LiteLLM calls get_model_info for every ollama_chat
// model, and that path (llms/ollama/completion/transformation.py) ignores the
// model's litellm_params api_base: it posts to OLLAMA_API_BASE, else
// http://localhost:11434/api/show. With no local Ollama running, Windows takes
// ~4s to report a refused loopback connection, sequentially per model: 17
// Ollama Cloud models measured 74s to healthy against a 20s deadline, surfacing
// as "LiteLLM did not become healthy". Pointed at the cloud base it was 12s.
//
// It keys on the upstream prefix, which is what sends LiteLLM down that path,
// not on the provider. The first such model's api_base wins: the lookup only
// needs a host that answers, and requests still use each model's own api_base.
// An OLLAMA_API_BASE already in Commander's environment is left alone, since
// the proxy env is appended after it and would otherwise override it.
//
// Local models (ollama-local): the lookup posts every model's NAME to this
// base, so whenever a local model exists the local base wins: local names
// never go to ollama.com, and no key goes along (see ollamaCloudKeyEnv). The
// choice never depends on whether the runtime is running: this env is part of
// the proxy's config hash, and a value that followed it would restart the
// shared proxy whenever Ollama started or stopped. A refused loopback
// connection is immediate on macOS (the 4 s cost above was Windows).
func ModelInfoEnv(models []config.Model) []string {
	if os.Getenv(OllamaAPIBaseEnv) != "" {
		return nil
	}
	var local string
	for _, m := range models {
		if m.Provider == config.ProviderOllamaLocal && m.APIBase != "" {
			local = m.APIBase
			break
		}
	}
	if local != "" {
		return []string{OllamaAPIBaseEnv + "=" + local}
	}
	for _, m := range models {
		if m.Provider == config.ProviderOllamaLocal {
			continue
		}
		if !m.IsRouted() || m.APIBase == "" {
			continue
		}
		if strings.HasPrefix(m.Upstream, "ollama_chat/") || strings.HasPrefix(m.Upstream, "ollama/") {
			return []string{OllamaAPIBaseEnv + "=" + m.APIBase}
		}
	}
	if local != "" {
		return []string{OllamaAPIBaseEnv + "=" + local}
	}
	return nil
}

// ToolModelsEnv names the env var the hook reads for the base ids of
// Converse-routed Bedrock models to register as tool-capable (comma-separated).
//
// Why: LiteLLM only passes `tools` to a Bedrock Converse model whose base id
// starts with a hard-coded family (anthropic, mistral, cohere, meta.llama3-x,
// meta.llama4, amazon.nova) or that its model map marks
// supports_function_calling. For any other model, drop_params silently strips
// the tool list, and the model, seeing no tools, writes pseudo tool calls as
// text and loops (observed with amazon.ergo-1.0, litellm 1.83.9). Per-model
// `model_info` in the proxy config does not help: the router registers it under
// "bedrock/converse/<profile>", a key the tool check never looks up; the base id
// is one it does.
const ToolModelsEnv = "COMMANDER_TOOL_MODELS"

// ToolModelIDs returns the base model ids of the Converse-routed Bedrock models
// in models, sorted and deduplicated, for wiring into ToolModelsEnv. Only
// models that reached the catalog are listed, and Discover adds only
// tool-capable families; the hook skips ids LiteLLM already knows.
func ToolModelIDs(models []config.Model) []string {
	seen := map[string]bool{}
	var ids []string
	for _, m := range models {
		if !m.IsRouted() || m.Provider != config.ProviderBedrock {
			continue
		}
		rest, ok := strings.CutPrefix(m.Upstream, "bedrock/converse/")
		if !ok || rest == "" {
			continue
		}
		id := bedrock.BaseModelID(rest)
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// SkipThinkingEnv names the env var the strip_thinking hook reads to learn which
// model_names must NOT have their thinking blocks stripped (comma-separated).
const SkipThinkingEnv = "STRIP_THINKING_SKIP"

// ThinkingSkipIDs returns the catalog IDs whose extended thinking the proxy hook
// must preserve (Bedrock Claude), for wiring into SkipThinkingEnv.
func ThinkingSkipIDs(models []config.Model) []string {
	var ids []string
	for _, m := range models {
		if m.IsRouted() && m.PreservesThinking() {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

type llmEntry struct {
	ModelName string    `yaml:"model_name"`
	Params    llmParams `yaml:"litellm_params"`
}

type llmConfig struct {
	ModelList       []llmEntry     `yaml:"model_list"`
	GeneralSettings map[string]any `yaml:"general_settings"`
	LitellmSettings map[string]any `yaml:"litellm_settings,omitempty"`
}

// HookModule/HookFile name the LiteLLM pre-call hook written next to the config.
// GenerateConfig references it as a callback; the controller runs litellm with
// its cwd set to the config dir so the module imports.
const (
	HookModule = "strip_thinking"
	HookFile   = HookModule + ".py"
)

// HookSource is a LiteLLM pre-call hook that makes OpenCode Go's open-weight
// models work through LiteLLM's Anthropic->OpenAI bridge. Two upstream breakages
// it repairs, both triggered by extended-thinking data Claude Code round-trips:
//   - Moonshot (kimi) rejects assistant message parts of type "thinking"
//     (LiteLLM manufactures them from reasoning_content on the way out, then
//     forwards them verbatim on the next turn) -> strip those parts.
//   - Console Go (deepseek) rejects the translated top-level thinking/reasoning
//     request params -> drop them (models still reason internally).
func HookSource() []byte {
	return []byte(`import json
import os
from litellm.integrations.custom_logger import CustomLogger

_DROP_KEYS = ("thinking", "reasoning", "reasoning_effort")

# model_names that speak thinking natively (e.g. Bedrock Claude) — skip them so
# their extended-thinking mode isn't disabled by the strip below.
_SKIP = {s for s in os.environ.get("` + SkipThinkingEnv + `", "").split(",") if s}

# Base ids of Converse-routed Bedrock models LiteLLM doesn't know: mark them
# tool-capable, or drop_params strips Claude Code's tool list (see
# ToolModelsEnv in router/config.go). Known models are left exactly as
# LiteLLM has them.
import litellm

for _id in [s for s in os.environ.get("` + ToolModelsEnv + `", "").split(",") if s]:
    if _id not in litellm.model_cost:
        litellm.register_model(model_cost={_id: {
            "litellm_provider": "bedrock_converse",
            "mode": "chat",
            "supports_function_calling": True,
        }})


# Ollama tool calls: LiteLLM 1.83.9's OllamaChatConfig.transform_request
# converts an assistant's tool_calls in place (dropping their ids) and then
# builds the outgoing message without them, and never sets tool_name on tool
# results. Models then see an empty assistant turn and an orphaned result, and
# many re-call the tool. Snapshot the calls first, then restore both.
import logging

_log = logging.getLogger("commander")
_warned_shape = False


def _snapshot_tool_calls(messages):
    snap = []
    for m in messages or []:
        if not isinstance(m, dict):
            m = getattr(m, "model_dump", lambda **k: {})(exclude_none=True)
        calls = []
        for tc in m.get("tool_calls") or []:
            if not isinstance(tc, dict):
                tc = getattr(tc, "model_dump", lambda **k: {})(exclude_none=True)
            fn = tc.get("function") or {}
            if tc.get("id") and fn.get("name"):
                calls.append((tc["id"], fn["name"], fn.get("arguments")))
        snap.append(calls)
    return snap


def _args_dict(a):
    if isinstance(a, dict):
        return a
    try:
        v = json.loads(a) if a else {}
        return v if isinstance(v, dict) else {}
    except (TypeError, ValueError):
        return {}


def _restore(snapshot, messages, data):
    global _warned_shape
    out = data.get("messages")
    if not isinstance(out, list) or len(out) != len(snapshot):
        if not _warned_shape:
            _warned_shape = True
            _log.warning("commander: ollama tool-call fix skipped — message shape changed")
        return
    names = {}
    for i, calls in enumerate(snapshot):
        msg = out[i]
        if calls:
            msg["tool_calls"] = [{"function": {"name": n, "arguments": _args_dict(a)}} for _, n, a in calls]
            for cid, n, _ in calls:
                names[cid] = n
        if msg.get("role") == "tool":
            src = messages[i]
            if not isinstance(src, dict):
                src = getattr(src, "model_dump", lambda **k: {})(exclude_none=True)
            n = names.get(src.get("tool_call_id"))
            if n:
                msg["tool_name"] = n


def _patch_ollama():
    try:
        from litellm.llms.ollama.chat.transformation import OllamaChatConfig
        original = OllamaChatConfig.transform_request
    except Exception as e:  # LiteLLM moved it: skip, don't break the proxy
        _log.warning("commander: ollama tool-call fix not installed: %s", e)
        return
    if getattr(original, "_commander_patched", False):
        return

    def transform_request(self, model, messages, optional_params, litellm_params, headers):
        snap = _snapshot_tool_calls(messages)
        data = original(self, model, messages, optional_params, litellm_params, headers)
        try:
            _restore(snap, messages, data)
        except Exception as e:  # never fail a request over the fix
            _log.warning("commander: ollama tool-call fix failed: %s", e)
        return data

    transform_request._commander_patched = True
    OllamaChatConfig.transform_request = transform_request


_patch_ollama()

# Per-model effort translation, computed in Go (router.EffortMap):
# {model_name: {"style", "levels": {claude level|"default": upstream value}, "min_output"}}.
import json

_EFFORT = json.loads(os.environ.get("` + EffortMapEnv + `") or "{}")
_LEVELS = ("low", "medium", "high", "xhigh", "max")


def _clean(messages):
    for m in messages or []:
        c = m.get("content")
        if isinstance(c, list):
            m["content"] = [
                p for p in c
                if not (isinstance(p, dict) and p.get("type") in ("thinking", "redacted_thinking"))
            ]
    return messages


# Capability layer (phase C): Commander's loopback endpoint turns image and
# document blocks a model can't read into text, and answers Claude Code's
# WebSearch side call. The session is identified by the X-Commander-Tag header
# Claude Code sends (ANTHROPIC_CUSTOM_HEADERS). Unset URL (the delegate
# proxy): the layer is off.
_CAP_URL = os.environ.get("` + CapabilityURLEnv + `", "")
_CAP_TOKEN = os.environ.get("` + CapabilityTokenEnv + `", "")
_NATIVE = json.loads(os.environ.get("` + NativeMediaEnv + `") or "{}")
_SESSIONS_FILE = os.environ.get("` + SessionsFileEnv + `", "")
_HELPER_TAG = "commander-helper"
# Media goes to Commander in bounded batches (review #4): Claude Code resends
# the whole history each turn, and one body over Commander's 64 MiB limit
# would fail every block of every later turn. Base64 characters.
_BATCH_BYTES = 16 << 20
_MAX_BLOCK = 48 << 20
_MEDIA = ("image", "document")
_warned = set()


def _warn_once(key, msg, *args):
    if key not in _warned:
        _warned.add(key)
        _log.warning(msg, *args)


def _tag(data):
    h = (data.get("proxy_server_request") or {}).get("headers") or {}
    for k, v in h.items():
        if str(k).lower() == "x-commander-tag":
            return v
    return ""


def _is_search(data):
    return any(isinstance(t, dict) and str(t.get("type", "")).startswith("web_search_")
               for t in data.get("tools") or [])


def _may_be_transparent(b):
    """Cheap header sniff for an image a vision model would read itself: could
    it have transparent pixels? Generous on purpose: Commander decodes and
    decides; only "surely opaque" (JPEG, RGB/grey PNG without tRNS, plain
    WebP) skips the trip."""
    import base64
    import struct

    src = b.get("source") or {}
    if src.get("type") != "base64":
        return False
    mt = src.get("media_type", "")
    if mt in ("image/jpeg", "image/jpg"):
        return False
    if mt == "image/gif":
        return True
    try:
        head = base64.b64decode((src.get("data") or "")[:87384] + "===")
    except Exception:
        return True
    if mt == "image/webp":
        if head[12:16] == b"VP8X":
            return len(head) > 20 and bool(head[20] & 0x10)
        return head[12:16] == b"VP8L"  # lossless may carry alpha
    if mt == "image/png":
        if head[:8] != b"\x89PNG\r\n\x1a\n" or len(head) < 26:
            return True
        if head[25] in (4, 6):  # grey+alpha, RGBA
            return True
        i = 8
        while i + 8 <= len(head):
            n = struct.unpack(">I", head[i:i + 4])[0]
            t = head[i + 4:i + 8]
            if t == b"tRNS":
                return True
            if t == b"IDAT":
                return False
            i += 12 + n
        return True
    return True


def _block_info(b):
    src = b.get("source") or {}
    st = src.get("type", "")
    return {"kind": b.get("type"), "mediaType": src.get("media_type", ""),
            "data": src.get("data", "") if st == "base64" else "", "sourceType": st}


async def _rewrite_blocks(data, tag):
    msgs = data.get("messages")
    if not isinstance(msgs, list):
        return
    native = set(_NATIVE.get(data.get("model")) or [])

    def wanted(b):
        if not isinstance(b, dict) or b.get("type") not in _MEDIA:
            return False
        if b.get("type") not in native:
            return True
        # Read natively — but a transparent image reaches many vision models
        # as black, so it goes to Commander to be flattened.
        return b.get("type") == "image" and _may_be_transparent(b)

    pending = []  # (list, index, block): rebuilt lists, never the originals
    new_msgs = []
    for m in msgs:
        if not isinstance(m, dict) or m.get("role") != "user" or not isinstance(m.get("content"), list):
            new_msgs.append(m)
            continue
        content = []
        for b in m["content"]:
            if wanted(b):
                content.append(b)
                pending.append((content, len(content) - 1, b))
            elif isinstance(b, dict) and b.get("type") == "tool_result" and isinstance(b.get("content"), list):
                inner = []
                for ib in b["content"]:
                    inner.append(ib)
                    if wanted(ib):
                        pending.append((inner, len(inner) - 1, ib))
                nb = dict(b)
                nb["content"] = inner
                content.append(nb)
            else:
                content.append(b)
        nm = dict(m)
        nm["content"] = content
        new_msgs.append(nm)
    if not pending:
        return
    def placeholder(b, why):
        # A block the model reads itself (sent only for the transparency
        # check) stays as it was rather than becoming a placeholder.
        if b.get("type") in native:
            return {"keep": True}
        kind = "PDF" if b.get("type") == "document" else "Image"
        return {"text": "[%s not read: %s]" % (kind, why)}

    reps = [None] * len(pending)
    batches, cur, size = [], [], 0
    for j, (_, _, b) in enumerate(pending):
        n = len(((b.get("source") or {}).get("data")) or "")
        if n > _MAX_BLOCK:
            reps[j] = placeholder(b, "too large to send to Commander (%d MB)" % (n >> 20))
            continue
        if cur and size + n > _BATCH_BYTES:
            batches.append(cur)
            cur, size = [], 0
        cur.append(j)
        size += n
    if cur:
        batches.append(cur)
    if batches:
        import httpx

        async with httpx.AsyncClient(timeout=120) as client:
            for idx in batches:
                try:
                    # Bearer header, never the URL: httpx error text includes
                    # the URL, and that text is logged.
                    r = await client.post(_CAP_URL + "/capability/blocks",
                                          headers={"Authorization": "Bearer " + _CAP_TOKEN},
                                          json={"tag": tag, "model": data.get("model"),
                                                "blocks": [_block_info(pending[j][2]) for j in idx]})
                    r.raise_for_status()
                    got = r.json().get("replacements")
                    if not isinstance(got, list) or len(got) != len(idx):
                        raise ValueError("unexpected reply shape")
                    for j, rep in zip(idx, got):
                        reps[j] = rep
                except Exception as e:  # never leave the block as is, never fail the request
                    status = getattr(getattr(e, "response", None), "status_code", None)
                    _warn_once("capability", "commander: capability service didn't answer (%s%s)",
                               type(e).__name__, " %s" % status if status else "")
                    for j in idx:
                        reps[j] = placeholder(pending[j][2], "Commander's capability service didn't answer")
    for (lst, i, orig), rep in zip(pending, reps):
        if isinstance(rep, dict) and rep.get("keep"):
            continue
        img = (rep or {}).get("image") if isinstance(rep, dict) else None
        if isinstance(img, dict) and img.get("data"):
            nb = {"type": "image", "source": {"type": "base64", "media_type": img.get("mediaType", "image/png"), "data": img["data"]}}
        else:
            nb = {"type": "text", "text": (rep or {}).get("text", "")}
        if "cache_control" in orig:  # keep Claude Code's cache breakpoint
            nb["cache_control"] = orig["cache_control"]
        lst[i] = nb
    data["messages"] = new_msgs


_sessions = {"mtime": None, "data": {}}


def _reasoning(tag):
    """The session's reasoning mode from Commander's state file: "follow" or "off"."""
    if not _SESSIONS_FILE or not tag:
        return "off"
    try:
        mt = os.stat(_SESSIONS_FILE).st_mtime_ns
        if mt != _sessions["mtime"]:
            with open(_SESSIONS_FILE) as f:
                _sessions["data"] = json.load(f)
            _sessions["mtime"] = mt
    except Exception:
        return "off"
    return ((_sessions["data"] or {}).get(tag) or {}).get("reasoning", "off")


class StripThinking(CustomLogger):
    async def async_pre_call_hook(self, user_api_key_dict, cache, data, call_type):
        tag = _tag(data)
        if _CAP_URL:
            if _is_search(data):
                data["extra_headers"] = {"X-Commander-Tag": tag, "X-Commander-Model": data.get("model")}
                data["model"] = "` + WebsearchModel + `"
                return data
            if tag != _HELPER_TAG:
                await _rewrite_blocks(data, tag)
        if data.get("model") in _SKIP:
            return data
        entry = _EFFORT.get(data.get("model"))
        if entry:
            return _apply_effort(data, entry, tag)
        if "messages" in data:
            data["messages"] = _clean(data["messages"])
        for k in _DROP_KEYS:
            data.pop(k, None)
        return data


def _apply_effort(data, entry, tag=""):
    levels = entry.get("levels") or {}
    oc = data.pop("output_config", None)
    want = oc.get("effort") if isinstance(oc, dict) else None
    value = levels[want] if want in _LEVELS and want in levels else levels.get("default")
    if entry.get("style") == "ollama-think" and _reasoning(tag) != "follow":
        # Reasoning off unless the session's profile follows effort. No off
        # value: send nothing (the config's think:false pin applies).
        value = entry.get("off") if entry.get("hasOff") else None
    thinking = data.pop("thinking", None)
    # Claude Code marks display "omitted" when it won't show thinking; without
    # that it is displaying it, so ask for a readable summary.
    shown = isinstance(thinking, dict) and thinking.get("display") != "omitted"
    for k in _DROP_KEYS:
        data.pop(k, None)
    if entry.get("style") == "reasoning-object" and value is not None:
        data["reasoning"] = {"effort": value}
        if shown:
            data["reasoning"]["summary"] = "auto"
    elif entry.get("style") == "reasoning-effort" and value is not None:
        data["reasoning_effort"] = value
    elif entry.get("style") == "ollama-think" and value is not None:
        # Per-request value; overrides the config's think:false pin (B-E4).
        data["think"] = value
    floor = entry.get("min_output") or 0
    if floor and (data.get("max_tokens") or 0) < floor:
        data["max_tokens"] = floor
    if "messages" in data:
        data["messages"] = _clean(data["messages"])
    return data


proxy_handler_instance = StripThinking()
`)
}

// GenerateConfig builds a LiteLLM config.yaml for the routed models in the
// catalog. Native (anthropic) models are excluded. Keys are referenced via
// os.environ/<KeyEnv> so the literal key never lands in the file.
func GenerateConfig(models []config.Model, masterKey string, opts Options) ([]byte, error) {
	cfg := llmConfig{
		GeneralSettings: map[string]any{"master_key": masterKey},
		// Claude Code sends Anthropic-only params (e.g. context_management) that
		// non-Anthropic upstreams reject; drop them instead of erroring. The
		// strip_thinking callback repairs thinking-block breakage the bridge
		// can't (see HookSource).
		//
		// modify_params: Claude Code sends some requests (summaries, titles,
		// compaction) whose history holds tool calls but which carry no tool
		// list. Bedrock Converse rejects those ("The toolConfig field must be
		// defined when using toolUse and toolResult content blocks"); with this
		// set LiteLLM adds a placeholder tool instead of failing. It is global
		// to the proxy and also: drops `thinking` when the last tool-call turn
		// has no thinking blocks, inserts a "." first user turn where one is
		// required, sanitizes orphaned tool calls/results, and clips max_tokens
		// to a known model's context (litellm 1.83.9).
		LitellmSettings: map[string]any{
			"drop_params":   true,
			"modify_params": true,
			"callbacks":     HookModule + ".proxy_handler_instance",
		},
	}
	for _, m := range models {
		if !m.IsRouted() {
			continue
		}
		p := llmParams{Model: litellmModel(m.Upstream)}
		if m.Provider == config.ProviderBedrock {
			// Bedrock authenticates with AWS SigV4, not a bearer key. LiteLLM
			// reads the credentials from these env refs and the region literal;
			// no api_base (the SDK derives the regional endpoint).
			p.AWSAccessKeyID = "os.environ/" + config.AWSAccessKeyEnv
			p.AWSSecretAccessKey = "os.environ/" + config.AWSSecretKeyEnv
			p.AWSRegionName = m.Region
			if opts.AWSSessionToken {
				p.AWSSessionToken = "os.environ/" + config.AWSSessionTokenEnv
			}
		} else if m.Provider == config.ProviderOllamaLocal {
			// A literal, non-secret key: with none, LiteLLM's ollama_chat
			// falls back to env keys (D-E8). Base resolved from the runtime.
			off := false
			p.APIBase = m.APIBase
			p.APIKey = config.LocalAPIKey
			p.Think = &off
			p.NumCtx = m.NumCtx
			p.KeepAlive = LocalKeepAlive
			p.Timeout = LocalTimeout
		} else {
			p.APIBase = m.APIBase
			if m.KeyEnv != "" {
				p.APIKey = "os.environ/" + ProxyEnvName(m.KeyEnv)
			}
			if m.Provider == config.ProviderOllama {
				// Ollama enables thinking by default, and LiteLLM's ollama_chat
				// only sends a `think` field when reasoning_effort is present —
				// which the strip_thinking hook pops. So the ONLY way to keep
				// thinking off is to state it here, in litellm_params, where the
				// pre-call hook cannot reach it. Removing this line silently
				// doubles token spend against a 5-hour session limit.
				off := false
				p.Think = &off
			}
		}
		cfg.ModelList = append(cfg.ModelList, llmEntry{ModelName: m.ID, Params: p})
	}
	if opts.CapabilityURL != "" {
		cfg.ModelList = append(cfg.ModelList, llmEntry{ModelName: WebsearchModel, Params: llmParams{
			Model:   "anthropic/" + WebsearchModel,
			APIBase: strings.TrimRight(opts.CapabilityURL, "/") + "/capability/anthropic",
			APIKey:  opts.CapabilityToken,
		}})
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, fmt.Errorf("marshal litellm config: %w", err)
	}
	return out, nil
}
