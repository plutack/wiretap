// ExportSnippet renders the "Export as code" section shown in both detail
// panes (traffic captures and webhooks). It loads the httpsnippet target
// catalog once per session, lets the user pick a language + client, converts
// the selected exchange through the Go bindings (internal/export), and shows
// the result in a monospace block with a copy button.
//
// The component is detail-pane-agnostic: the parent passes `convert`, an
// async (target, client) => string callback bound to the selected row, plus
// `exportKey` — a stable identity for the row so switching selection resets
// the rendered snippet but keeps the chosen language.
import { html } from "../vendor/preact/index.js";
import { useEffect, useMemo, useState } from "../vendor/preact/index.js";
import { api } from "../lib/api.js";
import { copyText } from "../lib/clipboard.js";
import { Select } from "./ui.js";
import { decodeBodyBase64 } from "../lib/forms.js";
import { escapeHTML } from "../lib/format.js";

// Module-level cache: the catalog is static for the process lifetime.
let targetsPromise = null;
function loadTargets() {
  if (!targetsPromise) targetsPromise = api.exportTargets();
  return targetsPromise;
}

// Sticky selection across rows/panes — picking "python/requests" once should
// survive opening the next capture.
const sticky = { target: "shell", client: "" };

export function ExportSnippet({ exportKey, convert, loadBody, large = false }) {
  const [targets, setTargets] = useState([]);
  const [target, setTarget] = useState(sticky.target);
  const [client, setClient] = useState(sticky.client);
  const [snippet, setSnippet] = useState("");
  const [error, setError] = useState("");
  const [copyState, setCopyState] = useState("idle");
  const [saveState, setSaveState] = useState("idle");
  const needsBodyFile =
    snippet.includes("--data-binary '@wiretap-body.bin'") ||
    snippet.includes("--data-binary @wiretap-body.bin");
  // A large body is converted only when asked: the snippet embeds the whole
  // payload, so generating it on selection burns CPU and builds a
  // multi-hundred-KB string nobody requested.
  const [requested, setRequested] = useState(false);

  useEffect(() => {
    let alive = true;
    loadTargets().then(
      (ts) => alive && setTargets(ts || []),
      (e) => alive && setError("load targets: " + e),
    );
    return () => {
      alive = false;
    };
  }, []);

  const active = useMemo(() => targets.find((t) => t.key === target) || null, [targets, target]);

  // Opening a different row clears the snippet and any earlier request.
  useEffect(() => {
    setRequested(false);
    setSnippet("");
    setSaveState("idle");
  }, [exportKey]);

  // Re-convert whenever the row or the language/client selection changes — but
  // for a large body only after an explicit request.
  useEffect(() => {
    if (!active) return undefined;
    if (large && !requested) return undefined;
    let alive = true;
    setError("");
    setSnippet("");
    convert(target, client).then(
      (out) => alive && setSnippet(out),
      (e) => {
        if (!alive) return;
        setSnippet("");
        setError(String(e));
      },
    );
    return () => {
      alive = false;
    };
  }, [exportKey, target, client, active, large, requested]);

  const pickTarget = (key) => {
    sticky.target = key;
    sticky.client = "";
    setTarget(key);
    setClient("");
  };
  const pickClient = (key) => {
    sticky.client = key;
    setClient(key);
  };

  const copy = async () => {
    try {
      await copyText(snippet);
      setCopyState("copied");
    } catch (e) {
      console.error("copy snippet:", e);
      setCopyState("failed");
    }
    setTimeout(() => setCopyState("idle"), 1600);
  };

  const saveBody = async () => {
    setSaveState("saving");
    try {
      const result = await loadBody(0);
      if (!result || result.truncated) throw new Error("Incomplete body");
      const encoded = result.body_base64 || "";
      if (decodeBodyBase64(encoded).length !== result.body_len) throw new Error("Incomplete body");
      await api.saveBodyFile(encoded);
      setSaveState("idle");
    } catch {
      setSaveState("failed");
    }
  };

  const clientOptions = active
    ? [
        { value: "", label: `default (${active.default})` },
        ...active.clients.map((c) => ({ value: c.key, label: c.title })),
      ]
    : [{ value: "", label: "default" }];

  return html`<section class="inspector-section border-t border-neutral-800 pt-4">
    <div class="inspector-label">Export as code</div>
    <div class="flex gap-2">
      <${Select}
        aria-label="Snippet language"
        value=${target}
        onChange=${(e) => pickTarget(e.target.value)}
        options=${targets.map((t) => ({ value: t.key, label: t.title }))}
      />
      <${Select}
        aria-label="Snippet client"
        value=${client}
        onChange=${(e) => pickClient(e.target.value)}
        options=${clientOptions}
      />
    </div>
    ${
      error
        ? html`<p class="mt-2 text-xs text-rose-400">${error}</p>`
        : large && !requested
          ? html`<div class="mt-2 flex items-center gap-2">
            <button class="body-action" onClick=${() => setRequested(true)}>Generate snippet</button>
            <span class="text-xs text-neutral-500">Large body — generated on demand.</span>
          </div>`
          : html`<div class="mt-2 overflow-hidden rounded-md border border-neutral-800 bg-neutral-950">
          <div class="flex items-center gap-2 border-b border-neutral-800 bg-neutral-900/60 px-2 py-1">
            <span class="chip bg-brand-500/15 text-brand-300">${target}${client ? "/" + client : ""}</span>
            <div class="ml-auto">
              <button
                disabled=${!snippet}
                onClick=${copy}
                class="rounded px-1.5 py-0.5 text-xs text-neutral-400 hover:bg-neutral-800 hover:text-neutral-200"
              >
                ${copyState === "copied" ? "Copied" : copyState === "failed" ? "Copy failed" : needsBodyFile && target === "shell" ? "Copy as cURL" : "Copy"}
              </button>
            </div>
          </div>
          ${
            needsBodyFile
              ? html`<div class="body-large-warning">
            Save the original body as <code>wiretap-body.bin</code> in the directory where you run the snippet.
            ${loadBody ? html`<button class="body-action" disabled=${saveState === "saving"} onClick=${saveBody}>${saveState === "saving" ? "Loading…" : "Save original body"}</button>` : null}
            ${saveState === "failed" ? html`<span role="alert">Could not save the complete body. Try again.</span>` : null}
          </div>`
              : null
          }
          <pre
            class="max-h-72 overflow-auto p-3 font-mono text-xs leading-relaxed whitespace-pre-wrap break-words"
            dangerouslySetInnerHTML=${{ __html: escapeHTML(snippet) }}
          ></pre>
        </div>`
    }
  </section>`;
}
