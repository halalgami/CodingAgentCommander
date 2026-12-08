"""Behaviour tests for the generated strip_thinking hook.

Run by TestHookPython (config_test.go) inside Commander's LiteLLM venv:
    python hook_test.py <dir containing strip_thinking.py>
with STRIP_THINKING_SKIP=bedrock-claude and COMMANDER_EFFORT_MAP holding an
"ergo" reasoning-object entry. Plain asserts; exits 1 on any failure.
"""
import asyncio
import copy
import sys
import traceback

import base64
import http.server
import json
import os
import tempfile
import threading

PNG_SIG = b"\x89PNG\r\n\x1a\n"

# A stand-in for Commander's capability endpoint (/capability/blocks). The hook
# reads its env at import, so the server and env are set up first.
CAP = {"mode": "ok", "requests": []}


class _CapHandler(http.server.BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["content-length"])))
        CAP["requests"].append({"path": self.path, "body": body, "auth": self.headers.get("authorization")})
        if CAP["mode"] == "down":
            self.send_response(500)
            self.end_headers()
            return
        reps = []
        for b in body["blocks"]:
            rawb = base64.b64decode(b["data"]) if b["data"] else b""
            if rawb.startswith(PNG_SIG):
                reps.append({"image": {"mediaType": "image/png", "data": base64.b64encode(b"FLAT").decode()}})
                continue
            raw = rawb.decode(errors="replace")
            reps.append({"keep": True} if raw.startswith("keep") else {"text": "[R:%s:%s]" % (b["kind"], raw)})
        out = json.dumps({"replacements": reps}).encode()
        self.send_response(200)
        self.send_header("content-type", "application/json")
        self.send_header("content-length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *a):
        pass


_srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), _CapHandler)
threading.Thread(target=_srv.serve_forever, daemon=True).start()
SESSIONS = os.path.join(tempfile.mkdtemp(), "capability-sessions.json")
os.environ["COMMANDER_CAPABILITY_URL"] = "http://127.0.0.1:%d" % _srv.server_address[1]
os.environ["COMMANDER_CAPABILITY_TOKEN"] = "captok"
os.environ["COMMANDER_SESSIONS_FILE"] = SESSIONS
os.environ["COMMANDER_NATIVE_MEDIA"] = json.dumps({"bedrock-claude": ["image", "document"], "ollama-kimi": ["image"]})

sys.path.insert(0, sys.argv[1])
import strip_thinking  # noqa: E402  (reads env at import, as the proxy does)

HOOK = strip_thinking.StripThinking()


def run(data):
    return asyncio.run(HOOK.async_pre_call_hook(None, None, copy.deepcopy(data), "anthropic_messages"))


def req(model, **kw):
    d = {"model": model, "max_tokens": 32000,
         "messages": [{"role": "user", "content": [{"type": "text", "text": "hi"}]}]}
    d.update(kw)
    return d


def test_effort_passed_through():
    out = run(req("ergo", output_config={"effort": "max"}, thinking={"type": "adaptive", "display": "omitted"}))
    assert out["reasoning"] == {"effort": "max"}, out.get("reasoning")
    assert "output_config" not in out and "thinking" not in out, out.keys()


def test_effort_missing_defaults():
    out = run(req("ergo"))
    assert out["reasoning"] == {"effort": "medium"}, out.get("reasoning")


def test_effort_unknown_defaults():
    out = run(req("ergo", output_config={"effort": "ultra"}))
    assert out["reasoning"] == {"effort": "medium"}, out.get("reasoning")


def test_min_output_raised():
    assert run(req("ergo", max_tokens=512))["max_tokens"] == 8192
    assert run(req("ergo", max_tokens=32000))["max_tokens"] == 32000


def test_other_models_untouched():
    out = run(req("bedrock-claude", thinking={"type": "adaptive"}, output_config={"effort": "high"}))
    assert out["thinking"] == {"type": "adaptive"} and out["output_config"] == {"effort": "high"}, out
    out = run(req("ollama-x", output_config={"effort": "high"}))
    assert "reasoning" not in out and "think" not in out, out


def test_summary_when_displayed():
    # No display key: Claude Code is showing thinking, so ask for Ergo's summary (E7).
    out = run(req("ergo", output_config={"effort": "high"}, thinking={"type": "adaptive"}))
    assert out["reasoning"] == {"effort": "high", "summary": "auto"}, out.get("reasoning")


def test_no_summary_when_omitted():
    out = run(req("ergo", output_config={"effort": "high"}, thinking={"type": "adaptive", "display": "omitted"}))
    assert out["reasoning"] == {"effort": "high"}, out.get("reasoning")
    out = run(req("ergo", output_config={"effort": "high"}))  # no thinking at all
    assert "summary" not in out["reasoning"], out.get("reasoning")


def test_replayed_summary_blocks_stripped():
    msgs = [{"role": "user", "content": [{"type": "text", "text": "hi"}]},
            {"role": "assistant", "content": [{"type": "thinking", "thinking": "summary text"},
                                              {"type": "redacted_thinking", "data": "x"},
                                              {"type": "text", "text": "hello"}]},
            {"role": "user", "content": [{"type": "text", "text": "again"}]}]
    out = run(req("ergo", messages=msgs, thinking={"type": "adaptive"}))
    kinds = [p["type"] for p in out["messages"][1]["content"]]
    assert kinds == ["text"], kinds


def test_reasoning_effort_style():
    out = run(req("gptoss", output_config={"effort": "max"}, thinking={"type": "adaptive"}))
    assert out["reasoning_effort"] == "high", out.get("reasoning_effort")
    assert "reasoning" not in out and "output_config" not in out and "thinking" not in out, out.keys()
    assert run(req("gptoss"))["reasoning_effort"] == "medium"


def test_ollama_think_set():
    out = run(req("ollama-glm", output_config={"effort": "max"}, thinking={"type": "adaptive"}))
    assert out.get("think") == "low", out.get("think")
    assert "output_config" not in out and "thinking" not in out and "reasoning" not in out, out.keys()


def test_reaches_converse_request():
    import litellm
    from litellm.utils import get_optional_params
    from litellm.llms.bedrock.chat.converse_transformation import AmazonConverseConfig
    out = run(req("ergo", output_config={"effort": "max"}))
    litellm.drop_params = True
    op = get_optional_params(model="converse/us.amazon.ergo-1.0", custom_llm_provider="bedrock",
                             max_tokens=out["max_tokens"], reasoning=out["reasoning"])
    body = AmazonConverseConfig()._transform_request(
        model="us.amazon.ergo-1.0", messages=[{"role": "user", "content": "hi"}],
        optional_params=dict(op), litellm_params={}, headers={})
    assert body["additionalModelRequestFields"]["reasoning"] == {"effort": "max"}, body


# --- Ollama tool-call restoration (phase B, Task 1) -------------------------

READ_TOOL = {"type": "function", "function": {"name": "Read", "parameters": {
    "type": "object", "properties": {"file_path": {"type": "string"}}}}}
BASH_TOOL = {"type": "function", "function": {"name": "Bash", "parameters": {
    "type": "object", "properties": {"command": {"type": "string"}}}}}


def ollama_body(messages, **kw):
    """Send messages through LiteLLM's ollama_chat path; return the JSON body
    it would POST (transport mocked, nothing leaves the machine)."""
    import litellm
    from unittest import mock
    captured = []

    async def fake_post(self, url, data=None, json=None, **k):
        captured.append(json if json is not None else data)
        raise RuntimeError("captured")

    async def go():
        with mock.patch("litellm.llms.custom_httpx.http_handler.AsyncHTTPHandler.post", fake_post):
            try:
                await litellm.acompletion(model="ollama_chat/glm-5.3", api_base="http://127.0.0.1:9",
                                          messages=messages, tools=[READ_TOOL, BASH_TOOL], **kw)
            except Exception:
                pass
    asyncio.run(go())
    assert captured, "no request body captured"
    import json as _json
    body = captured[-1]
    return _json.loads(body) if isinstance(body, (str, bytes)) else body


def call(cid, name, args):
    import json as _json
    return {"id": cid, "type": "function", "function": {"name": name, "arguments": _json.dumps(args)}}


def one_call_history(cid="call_abc"):
    return [{"role": "user", "content": "Read /tmp/demo.txt"},
            {"role": "assistant", "content": None, "tool_calls": [call(cid, "Read", {"file_path": "/tmp/demo.txt"})]},
            {"role": "tool", "tool_call_id": cid, "content": "The code word is PERIWINKLE."}]


def test_ollama_tool_calls_restored():
    msgs = ollama_body(one_call_history())["messages"]
    assert msgs[1].get("tool_calls") == [{"function": {"name": "Read", "arguments": {"file_path": "/tmp/demo.txt"}}}], msgs[1]


def test_ollama_tool_name_set():
    msgs = ollama_body(one_call_history())["messages"]
    assert msgs[2].get("tool_name") == "Read", msgs[2]
    assert msgs[2].get("content") == "The code word is PERIWINKLE.", msgs[2]


def test_ollama_parallel_tool_calls():
    hist = [{"role": "user", "content": "do both"},
            {"role": "assistant", "content": None, "tool_calls": [
                call("a", "Read", {"file_path": "/tmp/x"}), call("b", "Bash", {"command": "ls"})]},
            {"role": "tool", "tool_call_id": "b", "content": "file1"},
            {"role": "tool", "tool_call_id": "a", "content": "contents"}]
    msgs = ollama_body(hist)["messages"]
    assert [m.get("tool_name") for m in msgs[2:]] == ["Bash", "Read"], msgs[2:]
    assert [c["function"]["name"] for c in msgs[1]["tool_calls"]] == ["Read", "Bash"], msgs[1]


def test_ollama_foreign_ids():
    for cid in ("toolu_bdrk_01X", "tooluse_Ab9"):
        msgs = ollama_body(one_call_history(cid))["messages"]
        assert msgs[2].get("tool_name") == "Read", (cid, msgs[2])


def test_ollama_orphan_tool_result():
    hist = one_call_history()
    hist[2]["tool_call_id"] = "missing"
    msgs = ollama_body(hist)["messages"]
    assert "tool_name" not in msgs[2], msgs[2]
    assert msgs[2].get("content") == "The code word is PERIWINKLE."


def test_ollama_think_still_forwarded():
    body = ollama_body(one_call_history(), think="low")
    assert body.get("think") == "low", body.get("think")



# --- capability layer (phase C) ---

def b64(s):
    return base64.b64encode(s.encode()).decode()


def tagged(data, tag="t1"):
    data["proxy_server_request"] = {"headers": {"x-commander-tag": tag}, "body": copy.deepcopy({k: v for k, v in data.items()})}
    return data


def image(s):
    return {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": b64(s)}}


def document(s):
    return {"type": "document", "source": {"type": "base64", "media_type": "application/pdf", "data": b64(s)}}


def search_req(model="ollama-glm", tag="t1"):
    return tagged({"model": model, "max_tokens": 100, "stream": True,
                   "tools": [{"type": "web_search_20250305", "name": "web_search", "max_uses": 8}],
                   "tool_choice": {"type": "tool", "name": "web_search"},
                   "output_config": {"effort": "max"},
                   "messages": [{"role": "user", "content": "Perform a web search for the query: x"}]}, tag)


def fresh():
    CAP["mode"] = "ok"
    CAP["requests"].clear()


def test_search_rerouted():
    out = run(search_req())
    assert out["model"] == "commander-websearch", out["model"]
    assert out["extra_headers"] == {"X-Commander-Tag": "t1", "X-Commander-Model": "ollama-glm"}, out.get("extra_headers")


def test_search_rerouted_for_bedrock_claude():
    # Bedrock Claude is in STRIP_THINKING_SKIP; search must still reroute.
    assert run(search_req(model="bedrock-claude"))["model"] == "commander-websearch"


def test_search_skips_effort():
    out = run(search_req())
    assert "think" not in out and out.get("output_config") == {"effort": "max"}, out


def test_image_replaced_in_tool_result():
    fresh()
    d = tagged(req("ollama-glm", messages=[
        {"role": "user", "content": "read it"},
        {"role": "assistant", "content": [{"type": "tool_use", "id": "a", "name": "Read", "input": {}}]},
        {"role": "user", "content": [{"type": "tool_result", "tool_use_id": "a", "content": [
            {"type": "text", "text": "Image read"}, image("shot")]}]}]))
    out = run(d)
    inner = out["messages"][2]["content"][0]["content"]
    assert inner[0] == {"type": "text", "text": "Image read"}, inner
    assert inner[1] == {"type": "text", "text": "[R:image:shot]"}, inner
    r = CAP["requests"][0]
    assert r["path"] == "/capability/blocks", r["path"]  # never the token in a URL: it ends up in logs
    assert r["auth"] == "Bearer captok", r["auth"]
    assert r["body"]["tag"] == "t1" and r["body"]["model"] == "ollama-glm", r["body"]
    assert r["body"]["blocks"][0]["kind"] == "image" and r["body"]["blocks"][0]["mediaType"] == "image/png", r["body"]


def test_top_level_image_replaced():
    fresh()
    out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("pasted"), document("doc"), {"type": "text", "text": "what is this"}]}])))
    c = out["messages"][0]["content"]
    assert c[0]["text"] == "[R:image:pasted]" and c[1]["text"] == "[R:document:doc]" and c[2]["text"] == "what is this", c
    assert len(CAP["requests"]) == 1, "one call per request"


def test_native_media_not_sent():
    fresh()
    # An opaque PNG (RGB, no tRNS) for a vision model stays here.
    out = run(tagged(req("ollama-kimi", messages=[{"role": "user", "content": [raw_image(png(2)), document("doc")]}])))
    c = out["messages"][0]["content"]
    assert c[0]["type"] == "image", c
    assert c[1]["text"] == "[R:document:doc]", c
    assert [b["kind"] for b in CAP["requests"][0]["body"]["blocks"]] == ["document"], CAP["requests"]


def test_no_blocks_no_call():
    fresh()
    run(tagged(req("ollama-glm")))
    assert CAP["requests"] == [], CAP["requests"]


def test_keep_respected():
    fresh()
    out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("keepme")]}])))
    assert out["messages"][0]["content"][0]["type"] == "image", out["messages"]


def test_helper_tag_skips_blocks():
    fresh()
    out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("x")]}]), tag="commander-helper"))
    assert out["messages"][0]["content"][0]["type"] == "image" and CAP["requests"] == [], CAP["requests"]


def test_capability_service_down():
    import logging
    fresh()
    CAP["mode"] = "down"
    strip_thinking._warned.clear()
    records = []

    class Grab(logging.Handler):
        def emit(self, rec):
            records.append(rec.getMessage())

    h = Grab()
    logging.getLogger("commander").addHandler(h)
    try:
        out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("x"), document("y")]}])))
    finally:
        logging.getLogger("commander").removeHandler(h)
    assert records, "the failure is logged once"
    assert not any("captok" in r for r in records), records
    c = out["messages"][0]["content"]
    assert c[0] == {"type": "text", "text": "[Image not read: Commander's capability service didn't answer]"}, c
    assert c[1] == {"type": "text", "text": "[PDF not read: Commander's capability service didn't answer]"}, c
    fresh()


def test_body_copy_not_mutated():
    fresh()
    d = tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("x")]}]))
    data = copy.deepcopy(d)
    asyncio.run(HOOK.async_pre_call_hook(None, None, data, "anthropic_messages"))
    assert data["proxy_server_request"]["body"]["messages"][0]["content"][0]["type"] == "image", data["proxy_server_request"]["body"]
    assert data["messages"][0]["content"][0]["type"] == "text"


def write_sessions(obj):
    with open(SESSIONS, "w") as f:
        json.dump(obj, f)
    os.utime(SESSIONS, None)


def test_reasoning_follow_from_sessions_file():
    write_sessions({"t1": {"reasoning": "follow"}})
    out = run(tagged(req("ollama-glm", output_config={"effort": "max"})))
    assert out.get("think") == "max", out.get("think")
    write_sessions({})


def test_reasoning_off_default():
    write_sessions({"t1": {"reasoning": "follow"}})
    out = run(tagged(req("ollama-glm", output_config={"effort": "max"}), tag="other"))
    assert out.get("think") == "low", out.get("think")
    write_sessions({})


def test_no_capability_env_is_passthrough():
    fresh()
    saved = strip_thinking._CAP_URL
    strip_thinking._CAP_URL = ""
    try:
        out = run(search_req())
        assert out["model"] == "ollama-glm", out["model"]
        out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("x")]}])))
        assert out["messages"][0]["content"][0]["type"] == "image" and CAP["requests"] == []
    finally:
        strip_thinking._CAP_URL = saved



def test_blocks_batched():
    # Review #4: history media goes in several bounded requests, not one body
    # that can outgrow Commander's limit and fail every block of every turn.
    fresh()
    saved = strip_thinking._BATCH_BYTES
    strip_thinking._BATCH_BYTES = 20
    try:
        out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("aaaaaaaaaa"), image("bbbbbbbbbb"), image("cccccccccc")]}])))
    finally:
        strip_thinking._BATCH_BYTES = saved
    c = out["messages"][0]["content"]
    assert [b["text"] for b in c] == ["[R:image:aaaaaaaaaa]", "[R:image:bbbbbbbbbb]", "[R:image:cccccccccc]"], c
    assert len(CAP["requests"]) >= 2, len(CAP["requests"])


def test_oversize_block_placeholder():
    fresh()
    saved = strip_thinking._MAX_BLOCK
    strip_thinking._MAX_BLOCK = 10
    try:
        out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [image("a much longer image payload"), image("ok")]}])))
    finally:
        strip_thinking._MAX_BLOCK = saved
    c = out["messages"][0]["content"]
    assert c[0]["text"].startswith("[Image not read: too large to send to Commander"), c
    assert c[1]["text"] == "[R:image:ok]", c
    assert [len(r["body"]["blocks"]) for r in CAP["requests"]] == [1], CAP["requests"]



def png(color_type, trns=False):
    """A PNG header (signature, IHDR, optional tRNS) — enough for the sniff."""
    import struct
    import zlib

    def chunk(t, d):
        return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xffffffff)
    b = PNG_SIG + chunk(b"IHDR", struct.pack(">IIBBBBB", 4, 4, 8, color_type, 0, 0, 0))
    if trns:
        b += chunk(b"tRNS", b"\x00\x00\x00\x00\x00\x00")
    return b + chunk(b"IDAT", b"x")


def raw_image(data, media="image/png"):
    return {"type": "image", "source": {"type": "base64", "media_type": media, "data": base64.b64encode(data).decode()}}


def test_vision_model_transparent_png_flattened():
    # A model that reads images itself still gets a transparent PNG swapped
    # for Commander's flattened one (many vision models see clear as black).
    fresh()
    out = run(tagged(req("ollama-kimi", messages=[{"role": "user", "content": [raw_image(png(6)), raw_image(png(2, trns=True))]}])))
    c = out["messages"][0]["content"]
    for b in c:
        assert b == {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": base64.b64encode(b"FLAT").decode()}}, b
    assert len(CAP["requests"]) == 1 and len(CAP["requests"][0]["body"]["blocks"]) == 2, CAP["requests"]


def test_vision_model_opaque_images_not_sent():
    fresh()
    out = run(tagged(req("ollama-kimi", messages=[{"role": "user", "content": [
        raw_image(png(2)), raw_image(b"\xff\xd8\xff\xe0jpeg", "image/jpeg")]}])))
    c = out["messages"][0]["content"]
    assert c[0]["source"]["data"] == base64.b64encode(png(2)).decode() and c[1]["source"]["media_type"] == "image/jpeg", c
    assert CAP["requests"] == [], CAP["requests"]


def test_vision_model_gif_and_alpha_webp_sent():
    fresh()
    webp_alpha = b"RIFF\x00\x00\x00\x00WEBPVP8X\x0a\x00\x00\x00\x10\x00\x00\x00" + b"\x00" * 8
    webp_plain = b"RIFF\x00\x00\x00\x00WEBPVP8 \x0a\x00\x00\x00" + b"\x00" * 12
    run(tagged(req("ollama-kimi", messages=[{"role": "user", "content": [
        raw_image(b"GIF89a....", "image/gif"), raw_image(webp_alpha, "image/webp"), raw_image(webp_plain, "image/webp")]}])))
    sent = CAP["requests"][0]["body"]["blocks"]
    assert [b["mediaType"] for b in sent] == ["image/gif", "image/webp"], sent



def test_native_image_kept_when_service_down():
    # Review #8: an image the model reads itself, sent only to be checked for
    # transparency, stays as it was if Commander doesn't answer.
    fresh()
    CAP["mode"] = "down"
    out = run(tagged(req("ollama-kimi", messages=[{"role": "user", "content": [raw_image(png(6))]}])))
    c = out["messages"][0]["content"]
    assert c[0]["type"] == "image" and c[0]["source"]["data"] == base64.b64encode(png(6)).decode(), c
    fresh()


def test_native_image_kept_when_oversize():
    fresh()
    saved = strip_thinking._MAX_BLOCK
    strip_thinking._MAX_BLOCK = 4
    try:
        out = run(tagged(req("ollama-kimi", messages=[{"role": "user", "content": [raw_image(png(6))]}])))
    finally:
        strip_thinking._MAX_BLOCK = saved
    assert out["messages"][0]["content"][0]["type"] == "image", out["messages"]


def test_replacement_keeps_cache_control():
    # Review #9: a swapped block keeps Claude Code's cache breakpoint.
    fresh()
    blk = raw_image(png(6))
    blk["cache_control"] = {"type": "ephemeral"}
    txt = image("shot")
    txt["cache_control"] = {"type": "ephemeral"}
    out = run(tagged(req("ollama-kimi", messages=[{"role": "user", "content": [blk]}])))
    assert out["messages"][0]["content"][0].get("cache_control") == {"type": "ephemeral"}, out["messages"]
    out = run(tagged(req("ollama-glm", messages=[{"role": "user", "content": [txt]}])))
    c = out["messages"][0]["content"][0]
    assert c["type"] == "text" and c.get("cache_control") == {"type": "ephemeral"}, c


def main():
    failed = 0
    for name, fn in sorted(globals().items()):
        if name.startswith("test_") and callable(fn):
            try:
                fn()
                print("ok  ", name)
            except Exception:
                failed += 1
                print("FAIL", name)
                traceback.print_exc()
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
