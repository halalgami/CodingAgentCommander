<script>
  // Read a past conversation before resuming it (owner, 2026-11-23). Opened
  // from the launch box over a project's last chat. Every message sets its own
  // direction (dir="auto"), so Arabic reads right to left here even though the
  // terminal cannot lay it out.
  import { app, closeChatLog, confirmLaunch } from "../stores.svelte.js";

  const cl = $derived(app.chatLog);
  let closeBtn = $state(null);
  let body = $state(null);

  $effect(() => { if (cl) queueMicrotask(() => closeBtn?.focus()); });
  // Land on the newest messages: that is where a resume carries on from.
  $effect(() => {
    if (cl?.msgs?.length && body) queueMicrotask(() => { body.scrollTop = body.scrollHeight; });
  });

  function onkeydown(e) {
    if (e.key === "Escape") { e.stopPropagation(); closeChatLog(); }
  }
  function when(t) {
    const d = t ? new Date(t) : null;
    return d && !isNaN(d) ? d.toLocaleString([], { dateStyle: "medium", timeStyle: "short" }) : "";
  }
</script>

{#if cl}
  <div class="backdrop" onclick={closeChatLog} aria-hidden="true"></div>
  <div class="log" data-testid="chat-log" role="dialog" aria-modal="true" tabindex="-1"
       aria-label="Chat log" {onkeydown}>
    <header>
      <div class="hd">
        <h2 dir="auto">{cl.info.title || cl.info.firstPrompt || "Last chat"}</h2>
        <span class="sub">{cl.folder} · {cl.info.messages} message{cl.info.messages === 1 ? "" : "s"}</span>
      </div>
      <button class="ghost" data-testid="chat-log-close" bind:this={closeBtn}
              onclick={closeChatLog}>Close</button>
    </header>
    <div class="body" bind:this={body}>
      {#if cl.error}
        <p class="err" data-testid="chat-log-error">{cl.error}</p>
      {:else if !cl.msgs}
        <p class="dim">Reading the chat…</p>
      {:else if !cl.msgs.length}
        <p class="dim">Nothing readable in this chat.</p>
      {:else}
        {#if cl.info.messages > cl.msgs.length}
          <p class="dim">Showing the last {cl.msgs.length} of {cl.info.messages} messages.</p>
        {/if}
        {#each cl.msgs as m, i (i)}
          <div class="msg" data-testid="chat-msg" data-role={m.role}>
            <span class="who">{m.role === "user" ? "You" : "Claude"}{#if when(m.time)}<span class="t"> · {when(m.time)}</span>{/if}</span>
            <div class="text" dir="auto">{m.text}</div>
          </div>
        {/each}
      {/if}
    </div>
    <footer>
      <span class="dim">{cl.missing ? "The folder is gone, so this chat cannot be resumed."
        : cl.info.running ? "This chat is still running in a window."
        : "Resume carries on with this conversation."}</span>
      <button class="go" data-testid="chat-log-resume"
              disabled={cl.missing || cl.info.running || !cl.modelID}
              onclick={() => confirmLaunch(cl.folder, cl.modelID, cl.info.id, { profile: "", remember: false })}>Resume</button>
    </footer>
  </div>
{/if}

<style>
  .backdrop { position: fixed; inset: 0; background: oklch(0% 0 0 / 0.45); z-index: var(--layer-palette); }
  .log {
    position: fixed; top: 6vh; bottom: 6vh; left: 50%; transform: translateX(-50%);
    width: min(760px, 92vw); z-index: var(--layer-palette);
    background: var(--surface-1); border: 1px solid var(--border-1); border-radius: var(--r-3);
    box-shadow: 0 16px 48px oklch(0% 0 0 / 0.5);
    display: flex; flex-direction: column; min-height: 0;
  }
  header, footer {
    display: flex; align-items: center; gap: var(--sp-2); padding: var(--sp-3) var(--sp-4);
  }
  header { border-bottom: 1px solid var(--border-0); }
  footer { border-top: 1px solid var(--border-0); justify-content: space-between; }
  .hd { display: flex; flex-direction: column; gap: 2px; flex: 1; min-width: 0; }
  h2 {
    margin: 0; font-size: var(--fs-2); font-weight: 600;
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .sub {
    font-family: var(--font-mono); font-size: var(--fs-0); color: var(--text-2);
    overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
  }
  .body {
    flex: 1; min-height: 0; overflow-y: auto; padding: var(--sp-3) var(--sp-4);
    display: flex; flex-direction: column; gap: var(--sp-3);
  }
  .msg { display: flex; flex-direction: column; gap: 4px; }
  .who { font-size: var(--fs-0); color: var(--text-2); text-transform: uppercase; letter-spacing: 0.08em; }
  .t { text-transform: none; letter-spacing: 0; }
  .text {
    white-space: pre-wrap; overflow-wrap: anywhere; line-height: 1.55; font-size: var(--fs-1);
    color: var(--text-0); text-align: start;
  }
  .msg[data-role="user"] .text {
    background: var(--surface-2); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 8px 10px;
  }
  .dim { color: var(--text-2); font-size: var(--fs-0); margin: 0; }
  .err { color: var(--crit); font-size: var(--fs-1); margin: 0; }
  .ghost {
    background: var(--surface-2); color: var(--text-1); border: 1px solid var(--border-0);
    border-radius: var(--r-2); padding: 6px 14px; cursor: pointer; font-size: var(--fs-1);
  }
  .ghost:hover { color: var(--text-0); background: var(--surface-3); }
  .go {
    background: var(--accent); color: var(--on-accent); border: 0;
    border-radius: var(--r-2); padding: 6px 18px; cursor: pointer;
    font-weight: 600; letter-spacing: 0.06em; font-size: var(--fs-1);
  }
  .go:hover:not(:disabled) { background: var(--accent-hover); }
  .go:disabled { background: var(--accent-dim); cursor: default; }
</style>
