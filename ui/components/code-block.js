// BodyViewer renders bounded previews. Syntax highlighting is reserved for
// small bodies; larger bodies render as one plain-text node. Base64/hex data
// runs are collapsed into chips that expand only on an explicit click — laying
// out a multi-hundred-KB token inline is what used to freeze the inspector.
import { html } from "../vendor/preact/index.js";
import { useEffect, useMemo, useRef, useState } from "../vendor/preact/index.js";
import {
  prettyBody,
  highlightJSON,
  collapseRuns,
  fmtBytes,
  formatFormBody,
  FORM_URLENCODED,
} from "../lib/format.js";
import { copyText } from "../lib/clipboard.js";
import { api } from "../lib/api.js";
import { encodeBodyBase64, FORM_LIMIT, MULTIPART, readFormFields } from "../lib/forms.js";
import { requestSyntaxHighlight, supportsSyntaxHighlights } from "../lib/syntax.js";
import { Dropdown } from "./dropdown.js";

const HIGHLIGHT_LIMIT = 100 * 1024;
const PREVIEW_STEP = 256 * 1024;
// Minimum length of a base64/hex data run that is worth collapsing into a chip.
const BLOB_MIN = 2048;
// Largest blob turned into an inline thumbnail (base64 characters).
const THUMB_MAX = 1024 * 1024;

function mediaType(contentType) {
  return String(contentType || "")
    .split(";", 1)[0]
    .trim()
    .toLowerCase();
}

function autoMode(type) {
  if (/^image\/(png|jpe?g|gif|webp|svg\+xml)$/.test(type)) return "image";
  if (/json|javascript|xml|html|css|yaml|toml|graphql/.test(type)) return "pretty";
  if (type === FORM_URLENCODED) return "form";
  if (type === MULTIPART) return "multipart";
  if (type.startsWith("text/") || !type) return "text";
  return "hex";
}

function syntaxLanguage(type) {
  if (/json/.test(type)) return "json";
  if (/javascript|ecmascript/.test(type)) return "javascript";
  if (/html|xml/.test(type)) return "html";
  if (/css/.test(type)) return "css";
  if (/ya?ml/.test(type)) return "yaml";
  if (/toml/.test(type)) return "toml";
  if (/graphql/.test(type)) return "graphql";
  return "";
}

function decodeBase64(encoded) {
  if (!encoded) return new Uint8Array();
  const raw = atob(encoded);
  const bytes = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i += 1) bytes[i] = raw.charCodeAt(i);
  return bytes;
}

function bytesToText(bytes) {
  return new TextDecoder("utf-8", { fatal: false }).decode(bytes);
}

function hexDump(bytes) {
  const lines = [];
  for (let offset = 0; offset < bytes.length; offset += 16) {
    const chunk = bytes.slice(offset, offset + 16);
    const hex = Array.from(chunk, (b) => b.toString(16).padStart(2, "0")).join(" ");
    const ascii = Array.from(chunk, (b) =>
      b >= 32 && b <= 126 ? String.fromCharCode(b) : ".",
    ).join("");
    lines.push(`${offset.toString(16).padStart(8, "0")}  ${hex.padEnd(47, " ")}  |${ascii}|`);
  }
  return lines.join("\n");
}

export function BodyViewer({
  body,
  bodyBase64,
  bodyLength,
  truncated = false,
  contentType,
  loadBody,
  maxHeightClass = "max-h-72",
}) {
  const [mode, setMode] = useState("auto");
  const [copyState, setCopyState] = useState("idle");
  const [previewBase64, setPreviewBase64] = useState(bodyBase64 || "");
  const [previewTruncated, setPreviewTruncated] = useState(truncated);
  const [loadState, setLoadState] = useState("idle");
  const [expanded, setExpanded] = useState(() => new Set());
  const loadID = useRef(0);
  const type = mediaType(contentType);

  useEffect(() => {
    loadID.current += 1;
    setPreviewBase64(bodyBase64 || "");
    setPreviewTruncated(truncated);
    setLoadState("idle");
    setExpanded(new Set());
  }, [bodyBase64, truncated]);

  const bytes = useMemo(
    () => (previewBase64 ? decodeBase64(previewBase64) : new TextEncoder().encode(body || "")),
    [body, previewBase64],
  );
  const text = useMemo(() => bytesToText(bytes), [bytes]);
  const selectedMode = mode === "auto" ? autoMode(type) : mode;
  const canHighlight = bytes.length <= HIGHLIGHT_LIMIT && !previewTruncated;
  const [multipart, setMultipart] = useState(null);
  useEffect(() => {
    if (selectedMode !== "multipart" || previewTruncated || bytes.length > FORM_LIMIT) return;
    let current = true;
    readFormFields(bytes, contentType).then(
      (fields) => {
        if (current) setMultipart({ bytes, contentType, fields });
      },
      () => {
        if (current) setMultipart({ bytes, contentType, failed: true });
      },
    );
    return () => {
      current = false;
    };
  }, [selectedMode, previewTruncated, bytes, contentType]);
  const formPreview =
    multipart?.bytes === bytes && multipart.contentType === contentType ? multipart : null;

  // Pretty-printing stays available past the highlight cap: the indented shape
  // is what makes a collapsed blob readable in context. Only the *highlighting*
  // is size-limited.
  const pretty = useMemo(() => prettyBody(text, contentType), [text, contentType]);
  const form = useMemo(
    () => (selectedMode === "form" ? formatFormBody(text, previewTruncated) : null),
    [selectedMode, text, previewTruncated],
  );
  let effectiveMode = selectedMode;
  if (
    (selectedMode === "pretty" && !pretty.isJSON) ||
    (selectedMode === "form" && form === null) ||
    (selectedMode === "image" && !/^image\//.test(type))
  ) {
    effectiveMode = "text";
  }
  const showingPretty = effectiveMode === "pretty";

  const bodyText = useMemo(() => {
    if (effectiveMode === "hex") return hexDump(bytes);
    if (effectiveMode === "form") return form;
    return showingPretty ? pretty.text : text;
  }, [effectiveMode, bytes, form, showingPretty, pretty.text, text]);

  const segments = useMemo(() => collapseRuns(bodyText, { minRun: BLOB_MIN }), [bodyText]);
  const blobCount = segments.reduce((n, s) => n + (s.blob ? 1 : 0), 0);
  const hasBlobs = blobCount > 0;

  // Data URLs for image blobs are built once per body so the browser decodes
  // each thumbnail a single time.
  const thumbs = useMemo(() => {
    const out = new Map();
    segments.forEach((seg, i) => {
      if (seg.blob && seg.kind.startsWith("image/") && seg.bytes <= THUMB_MAX) {
        out.set(i, `data:${seg.kind};base64,${seg.text}`);
      }
    });
    return out;
  }, [segments]);

  const totalLength = bodyLength ?? bytes.length;
  const language = showingPretty ? syntaxLanguage(type) : "";
  // Microlighter and the span-based highlighter both need the whole body as one
  // string; skip them when blobs are collapsed so the chips stay authoritative.
  const useMicrolighter =
    Boolean(language) && canHighlight && !hasBlobs && supportsSyntaxHighlights();
  const highlightHTML =
    showingPretty && canHighlight && !useMicrolighter && !hasBlobs
      ? highlightJSON(pretty.text)
      : "";

  useEffect(() => {
    if (useMicrolighter) requestSyntaxHighlight();
  }, [bodyText, language, useMicrolighter]);

  const imageURL = useMemo(() => {
    if (effectiveMode !== "image" || previewTruncated || !bytes.length || !/^image\//.test(type))
      return "";
    return URL.createObjectURL(new Blob([bytes], { type: type || "application/octet-stream" }));
  }, [bytes, effectiveMode, previewTruncated, type]);
  useEffect(
    () => () => {
      if (imageURL) URL.revokeObjectURL(imageURL);
    },
    [imageURL],
  );

  if (!bytes.length && !previewTruncated) return html`<p class="body-empty">(empty)</p>`;

  const toggleBlob = (index) => {
    setExpanded((prev) => {
      const next = new Set(prev);
      if (next.has(index)) next.delete(index);
      else next.add(index);
      return next;
    });
  };

  const fetchBody = async (limit, purpose) => {
    if (!loadBody) return null;
    const id = ++loadID.current;
    setLoadState(purpose);
    try {
      const result = await loadBody(limit);
      if (id !== loadID.current) return null;
      if (purpose === "preview") {
        setPreviewBase64(result.body_base64 || "");
        setPreviewTruncated(Boolean(result.truncated));
      }
      setLoadState("idle");
      return result;
    } catch {
      if (id === loadID.current) setLoadState("failed");
      return null;
    }
  };

  const showMore = async () => {
    const nextLimit = Math.min(totalLength, Math.max(PREVIEW_STEP, bytes.length * 2));
    await fetchBody(nextLimit, "preview");
  };
  const copy = async () => {
    try {
      // Copy the replayable form payload, not the decoded inspection view.
      let value = type === FORM_URLENCODED ? text : bodyText;
      if (previewTruncated && loadBody) {
        const result = await fetchBody(0, "copy");
        if (!result || result.truncated) {
          // Don't report success when the clipboard would contain a partial body.
          setLoadState("idle");
          setCopyState("failed");
          return;
        }
        value = bytesToText(decodeBase64(result.body_base64));
      }
      await copyText(value);
      setCopyState("copied");
    } catch {
      setCopyState("failed");
    }
  };
  const download = async () => {
    const result = previewTruncated && loadBody ? await fetchBody(0, "save") : null;
    if (previewTruncated && loadBody && (!result || result.truncated)) {
      setLoadState("idle");
      setCopyState("save-failed");
      return;
    }
    if (type === MULTIPART) {
      if (previewTruncated && !loadBody) return;
      setLoadState("save");
      try {
        await api.saveBodyFile(result?.body_base64 || previewBase64 || encodeBodyBase64(bytes));
        setCopyState("idle");
        setLoadState("idle");
      } catch {
        setLoadState("idle");
        setCopyState("save-failed");
      }
      return;
    }
    const downloadBytes = result ? decodeBase64(result.body_base64) : bytes;
    const url = URL.createObjectURL(
      new Blob([downloadBytes], { type: type || "application/octet-stream" }),
    );
    const a = document.createElement("a");
    a.href = url;
    a.download = `wiretap-body.${type.split("/")[1]?.split("+")[0] || "bin"}`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 0);
  };

  const modeLabel =
    mode === "auto" && selectedMode !== effectiveMode
      ? `Auto (${effectiveMode} preview)`
      : `Auto (${effectiveMode})`;

  // One collapsed chip per blob: label + size, a thumbnail for images, and the
  // run rendered only once the user opens it.
  const renderSegment = (seg, index) => {
    if (!seg.blob) return seg.text;
    const label = `${seg.kind} · ${fmtBytes(seg.bytes)}`;
    if (expanded.has(index)) {
      return html`<span
        key=${index}
        class="blob-open"
        title="Collapse this value"
        onClick=${() => toggleBlob(index)}
      >${seg.text}</span>`;
    }
    const thumb = thumbs.get(index);
    return html`<button
      key=${index}
      type="button"
      class="blob-chip"
      title=${`${label} — click to render inline`}
      onClick=${() => toggleBlob(index)}
    >
      ${thumb ? html`<img class="blob-thumb" src=${thumb} alt="" />` : null}
      <span>${label}</span>
    </button>`;
  };

  return html`<div class="body-viewer">
    <div class="body-viewer-toolbar">
      <span class="body-type">${type || "unknown type"}</span>
      <${Dropdown}
        value=${mode}
        options=${[
          { value: "auto", label: modeLabel },
          { value: "pretty", label: "Pretty" },
          ...(type === FORM_URLENCODED ? [{ value: "form", label: "Form fields" }] : []),
          ...(type === MULTIPART ? [{ value: "multipart", label: "Form fields and files" }] : []),
          { value: "text", label: "Text" },
          { value: "image", label: "Image" },
          { value: "raw", label: "Raw" },
          { value: "hex", label: "Hex" },
        ]}
        onChange=${(event) => setMode(event.target.value)}
        aria-label="Body view mode"
        class="body-viewer-mode"
      />
      <button class="body-action" disabled=${loadState !== "idle"} onClick=${download}>
        ${loadState === "save" ? "Loading…" : copyState === "save-failed" ? "Retry saving body" : type === MULTIPART ? "Save original body" : "Save"}
      </button>
      ${
        effectiveMode !== "image" && type !== MULTIPART
          ? html`<button class="body-action" disabled=${loadState !== "idle"} onClick=${copy}>
        ${loadState === "copy" ? "Loading…" : copyState === "copied" ? "Copied" : copyState === "failed" ? "Copy failed" : previewTruncated && loadBody ? "Copy all" : previewTruncated ? "Copy preview" : type === FORM_URLENCODED ? "Copy encoded" : "Copy"}
      </button>`
          : null
      }
    </div>
    ${
      previewTruncated
        ? html`<div class="body-large-warning">
      Showing ${Math.round(bytes.length / 1024)} KB of ${Math.round(totalLength / 1024)} KB as plain text to keep the inspector responsive.
      ${
        loadBody
          ? html`<button class="body-action" disabled=${loadState !== "idle"} onClick=${showMore}>
        ${loadState === "preview" ? "Loading…" : "Show more"}
      </button>`
          : null
      }
      ${loadState === "failed" ? html`<span>Could not load more.</span>` : null}
    </div>`
        : hasBlobs
          ? html`<div class="body-large-warning">
      ${blobCount === 1 ? "1 embedded value is" : `${blobCount} embedded values are`} collapsed.
      Click a chip to render it inline.
    </div>`
          : showingPretty && !canHighlight
            ? html`<div class="body-large-warning">
      Syntax highlighting is disabled above ${Math.round(HIGHLIGHT_LIMIT / 1024)} KB; displaying one plain-text node.
    </div>`
            : null
    }
    ${
      effectiveMode === "multipart"
        ? previewTruncated
          ? html`<p class="body-empty">Load the complete body to inspect its fields, or save the original bytes.</p>`
          : bytes.length > FORM_LIMIT
            ? html`<p class="body-empty">This form is too large to inspect here. Save the original body to inspect it separately.</p>`
            : formPreview?.failed
              ? html`<p class="body-empty">Could not parse multipart fields. The original body can still be saved.</p>`
              : formPreview
                ? html`<pre class="${maxHeightClass} body-code">${formPreview.fields
                    .slice(0, 250)
                    .map(({ name, value }) => {
                      const detail =
                        typeof value === "string"
                          ? JSON.stringify(value.length > 2048 ? value.slice(0, 2048) + "…" : value)
                          : `${JSON.stringify(value.name)} · ${value.type || "unknown type"} · ${fmtBytes(value.size)}`;
                      return `${JSON.stringify(name)}: ${detail}\n`;
                    })}${formPreview.fields.length > 250 ? "… additional fields not shown" : ""}</pre>`
                : html`<p class="body-empty" role="status">Reading form fields…</p>`
        : effectiveMode === "image" && previewTruncated
          ? html`<p class="body-empty">The image exceeds the automatic preview limit. Save it to inspect the complete file.</p>`
          : effectiveMode === "image" && imageURL
            ? html`<div class="body-image-wrap"><img class="body-image" src=${imageURL} alt="Captured ${type} body" /></div>`
            : useMicrolighter
              ? html`<pre class="${maxHeightClass} body-code"><code class="language-${language}" data-language=${language}>${pretty.text}</code></pre>`
              : highlightHTML
                ? html`<pre class="${maxHeightClass} body-code" dangerouslySetInnerHTML=${{ __html: highlightHTML }}></pre>`
                : html`<pre class="${maxHeightClass} body-code">${segments.map(renderSegment)}</pre>`
    }
  </div>`;
}

export const CodeBlock = BodyViewer;
