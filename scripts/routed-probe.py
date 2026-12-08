#!/usr/bin/env python3
"""Probe Commander's running LiteLLM proxy the way Claude Code talks to it.

Usage:
  python3 -I scripts/routed-probe.py <check> (<model_name> | --all) [--stream] [--extra JSON]

Checks:
  tools            one Read tool; pass = tool_use "Read" and usage.input_tokens > 0
  cache            ~9k-token cached system prompt sent twice; reports cache reads
  effort <level>   output_config.effort=<level>; pass = 200 with text
  thinking         thinking {type: adaptive}, display not omitted; reports thinking text
  image            dark text on a transparent PNG ("PERIWINKLE 4127"); pass = 200 and the
                   reply reads it, or says it wasn't read (a confident wrong answer fails)
  image-white      white text on a transparent PNG ("SAFFRON 2210"); same rule
  image-opaque     dark text on an opaque PNG ("HERON 3381"); same rule
  roundtrip        a Read call plus its text tool_result; pass = 200 and the answer uses the result
  document         a one-line PDF inside a tool_result, as Claude Code's Read sends it;
                   pass = 200 and the reply has the phrase, or says the PDF wasn't read
  websearch        Claude Code's server web_search tool; pass = server_tool_use and
                   web_search_tool_result blocks, or an explicit "no search was run" note

  --tag <tag>      send X-Commander-Tag (the session tag Commander gives each routed
                   session), so the capability layer applies that session's profile

The proxy port and master key are read from Commander's state dir. The key is
never printed. Prompts are synthetic; no project data is sent.
"""
import argparse
import base64
import concurrent.futures
import json
import os
import re
import sys
import urllib.error
import urllib.request

STATE = os.path.expanduser("~/.local/state/commander")
# A one-page PDF whose text is "Probe phrase: blue heron".
PDF_B64 = base64.b64encode(
    b"%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n"
    b"2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n"
    b"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 300 100]/Contents 4 0 R"
    b"/Resources<</Font<</F1 5 0 R>>>>>>endobj\n"
    b"4 0 obj<</Length 52>>stream\nBT /F1 14 Tf 10 50 Td (Probe phrase: blue heron) Tj ET\nendstream endobj\n"
    b"5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\n"
    b"trailer<</Root 1 0 R>>\n%%EOF\n").decode()
_FIX = os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "internal", "extract", "testdata")
# Image checks: fixture and the word it reads (the extraction fixtures).
#   image         dark text on a transparent background ("PERIWINKLE 4127")
#   image-white   white text on a transparent background ("SAFFRON 2210")
#   image-opaque  dark text on opaque white ("HERON 3381")
IMAGES = {"image": ("text.png", "periwinkle"), "image-white": ("white-on-clear.png", "saffron"),
          "image-opaque": ("opaque.png", "heron")}


def image_b64(name):
    with open(os.path.join(_FIX, name), "rb") as f:
        return base64.b64encode(f.read()).decode()
# Replies that admit content wasn't seen: a pass, unlike a confident wrong answer.
ADMITS = ("not read", "wasn't read", "no text", "couldn't", "could not", "can't see", "cannot see",
          "unable", "not able", "no search was run", "web search failed", "needs an ollama")
TAG = ""
READ_TOOL = {"name": "Read", "description": "Read a file from disk",
             "input_schema": {"type": "object", "properties": {"file_path": {"type": "string"}},
                              "required": ["file_path"]}}


def proxy():
    port = None
    with open(os.path.join(STATE, "litellm.log"), errors="replace") as f:
        for line in f:
            m = re.search(r"Uvicorn running on http://127\.0\.0\.1:(\d+)", line)
            if m:
                port = m.group(1)
    key = None
    names = []
    with open(os.path.join(STATE, "litellm.yaml")) as f:
        for line in f:
            m = re.match(r"\s*master_key:\s*(\S+)", line)
            if m:
                key = m.group(1)
            m = re.match(r"\s*-\s*model_name:\s*(\S+)", line)
            if m:
                names.append(m.group(1))
    if not port or not key:
        sys.exit("proxy port or key not found: is Commander running a routed session?")
    return port, key, names


def call(port, key, body):
    """POST /v1/messages; returns (status, blocks, usage, error)."""
    req = urllib.request.Request(
        f"http://127.0.0.1:{port}/v1/messages", data=json.dumps(body).encode(),
        headers={"content-type": "application/json", "authorization": f"Bearer {key}",
                 "anthropic-version": "2023-06-01", **({"X-Commander-Tag": TAG} if TAG else {})})
    try:
        with urllib.request.urlopen(req, timeout=240) as r:
            status, raw = r.status, r.read().decode(errors="replace")
    except urllib.error.HTTPError as e:
        return e.code, [], {}, e.read().decode(errors="replace")[:300]
    except Exception as e:  # transport failure
        return 0, [], {}, str(e)[:300]
    if not body.get("stream"):
        d = json.loads(raw)
        return status, d.get("content", []), d.get("usage", {}), None
    blocks, usage = [], {}
    for line in raw.splitlines():
        if not line.startswith("data: "):
            continue
        try:
            ev = json.loads(line[6:])
        except ValueError:
            continue
        t = ev.get("type")
        if t == "message_start":
            usage.update(ev["message"].get("usage") or {})
        elif t == "content_block_start":
            blocks.append(dict(ev["content_block"]))
        elif t == "content_block_delta" and blocks:
            d, b = ev["delta"], blocks[-1]
            if d.get("type") == "text_delta":
                b["text"] = b.get("text", "") + d["text"]
            elif d.get("type") == "thinking_delta":
                b["thinking"] = b.get("thinking", "") + d["thinking"]
            elif d.get("type") == "signature_delta":
                b["signature"] = b.get("signature", "") + d["signature"]
            elif d.get("type") == "input_json_delta":
                b["_json"] = b.get("_json", "") + d["partial_json"]
        elif t == "content_block_stop" and blocks:
            b = blocks[-1]
            if "_json" in b:
                b["input"] = json.loads(b.pop("_json") or "{}")
        elif t == "message_delta":
            usage.update(ev.get("usage") or {})
        elif t == "error":
            return status, blocks, usage, json.dumps(ev)[:300]
    return status, blocks, usage, None


def summary(blocks):
    out = []
    for b in blocks:
        t = b.get("type")
        if t == "tool_use":
            out.append(f"tool_use:{b.get('name')}")
        elif t == "web_search_tool_result":
            c = b.get("content")
            out.append(f"web_search_tool_result:{len(c) if isinstance(c, list) else 'error'}")
        elif t == "thinking":
            out.append(f"thinking:{len(b.get('thinking') or '')}ch")
        elif t == "text":
            out.append(f"text:{len(b.get('text') or '')}ch")
        else:
            out.append(t)
    return out


def run(check, arg, model, port, key, stream, extra):
    base = {"model": model, "max_tokens": 8192, "stream": stream}
    base.update(extra)
    res = {"model": model, "check": check, "stream": stream}
    if check == "tools":
        body = dict(base, tools=[READ_TOOL], messages=[
            {"role": "user", "content": "Read the file /tmp/demo.txt using the Read tool."}])
        st, bl, us, err = call(port, key, body)
        ok = st == 200 and any(b.get("type") == "tool_use" and b.get("name") == "Read" for b in bl) \
            and (us.get("input_tokens") or 0) > 0
    elif check == "cache":
        big = " ".join(f"Rule {i}: keep functions small and test edge case {i}." for i in range(700))
        body = dict(base, system=[{"type": "text", "text": big, "cache_control": {"type": "ephemeral"}}],
                    messages=[{"role": "user", "content": "Reply with the word ok."}])
        call(port, key, body)
        st, bl, us, err = call(port, key, body)
        res["cache_read_input_tokens"] = us.get("cache_read_input_tokens", 0)
        ok = st == 200
    elif check == "effort":
        body = dict(base, output_config={"effort": arg},
                    messages=[{"role": "user", "content": "What is 17*23? Answer with just the number."}])
        st, bl, us, err = call(port, key, body)
        ok = st == 200 and any(b.get("type") == "text" and b.get("text") for b in bl)
    elif check == "thinking":
        body = dict(base, thinking={"type": "adaptive"},
                    messages=[{"role": "user", "content": "Is 391 prime? Answer yes or no, then one sentence why."}])
        st, bl, us, err = call(port, key, body)
        res["has_thinking_text"] = any(b.get("type") == "thinking" and b.get("thinking") for b in bl)
        ok = st == 200
    elif check in IMAGES:
        fixture, word = IMAGES[check]
        body = dict(base, messages=[{"role": "user", "content": [
            {"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": image_b64(fixture)}},
            {"type": "text", "text": "What word and number are written in this image? If you can't see the image, say so."}]}])
        st, bl, us, err = call(port, key, body)
        t = " ".join(b.get("text") or "" for b in bl).lower()
        res["read"] = word in t
        ok = st == 200 and (res["read"] or any(a in t for a in ADMITS))
    elif check == "roundtrip":
        body = dict(base, tools=[READ_TOOL], messages=[
            {"role": "user", "content": "Read /tmp/demo.txt and tell me the code word in it."},
            {"role": "assistant", "content": [{"type": "tool_use", "id": "toolu_r1", "name": "Read",
                                               "input": {"file_path": "/tmp/demo.txt"}}]},
            {"role": "user", "content": [{"type": "tool_result", "tool_use_id": "toolu_r1",
                                          "content": "The code word is PERIWINKLE."}]}])
        st, bl, us, err = call(port, key, body)
        ok = st == 200 and "periwinkle" in " ".join(b.get("text") or "" for b in bl).lower()
    elif check == "realtrip":
        # Faithful Claude Code turn: the model's own tool_use (its id and
        # content, unchanged) goes back with a text tool_result.
        ask = {"role": "user", "content": "Read /tmp/demo.txt using the Read tool, then tell me the code word in it."}
        st, bl, us, err = call(port, key, dict(base, tools=[READ_TOOL], messages=[ask]))
        tu = next((b for b in bl if b.get("type") == "tool_use"), None)
        if st == 200 and tu:
            asst = [b for b in bl if b.get("type") in ("text", "tool_use", "thinking", "redacted_thinking")]
            for b in asst:
                if b.get("type") == "tool_use" and isinstance(b.get("input"), str):
                    b["input"] = json.loads(b["input"] or "{}")
            res["tool_use_id"] = tu.get("id")
            st, bl, us, err = call(port, key, dict(base, tools=[READ_TOOL], messages=[
                ask, {"role": "assistant", "content": asst},
                {"role": "user", "content": [{"type": "tool_result", "tool_use_id": tu["id"],
                                              "content": "The code word is PERIWINKLE."}]}]))
        ok = st == 200 and "periwinkle" in " ".join(b.get("text") or "" for b in bl).lower()
    elif check == "document":
        body = dict(base, tools=[READ_TOOL], messages=[
            {"role": "user", "content": "Read /tmp/doc.pdf and tell me the phrase in it."},
            {"role": "assistant", "content": [{"type": "tool_use", "id": "toolu_p1", "name": "Read",
                                               "input": {"file_path": "/tmp/doc.pdf"}}]},
            {"role": "user", "content": [{"type": "tool_result", "tool_use_id": "toolu_p1", "content": [
                {"type": "text", "text": "PDF file read: /tmp/doc.pdf"},
                {"type": "document", "source": {"type": "base64", "media_type": "application/pdf", "data": PDF_B64}}]}]}])
        st, bl, us, err = call(port, key, body)
        t = " ".join(b.get("text") or "" for b in bl).lower()
        ok = st == 200 and ("heron" in t or any(a in t for a in ADMITS))
    elif check == "websearch":
        body = dict(base, tools=[{"type": "web_search_20250305", "name": "web_search", "max_uses": 8}],
                    tool_choice={"type": "tool", "name": "web_search"},
                    messages=[{"role": "user", "content": "Perform a web search for the query: Go programming language latest release"}])
        st, bl, us, err = call(port, key, body)
        types = {b.get("type") for b in bl}
        t = " ".join(b.get("text") or "" for b in bl).lower()
        res["searched"] = {"server_tool_use", "web_search_tool_result"} <= types
        ok = st == 200 and (res["searched"] or any(a in t for a in ADMITS))
    else:
        sys.exit(f"unknown check {check}")
    res["text"] = " ".join(b.get("text") or "" for b in bl if b.get("type") == "text")[:160]
    res.update(ok=ok, status=st, blocks=summary(bl),
               usage={k: v for k, v in us.items() if isinstance(v, int)}, error=err)
    return res


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("check")
    ap.add_argument("rest", nargs="*")
    ap.add_argument("--all", action="store_true")
    ap.add_argument("--stream", action="store_true")
    ap.add_argument("--extra", default="{}")
    ap.add_argument("--tag", default="")
    a = ap.parse_args()
    global TAG
    TAG = a.tag
    arg = a.rest[0] if a.check == "effort" and a.rest else None
    models = a.rest[1:] if a.check == "effort" else a.rest
    port, key, names = proxy()
    if a.all:
        models = [n for n in names if n != "commander-websearch"]
    if not models:
        sys.exit("name a model_name or pass --all")
    extra = json.loads(a.extra)
    failed = 0
    with concurrent.futures.ThreadPoolExecutor(4) as ex:
        for r in ex.map(lambda m: run(a.check, arg, m, port, key, a.stream, extra), models):
            failed += not r["ok"]
            print(json.dumps(r), flush=True)
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
