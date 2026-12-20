import { html, useId, useLayoutEffect, useRef } from "../vendor/preact/index.js";
import { Button, Input } from "./ui.js";
import { fmtBytes } from "../lib/format.js";
import { FORM_LIMIT, MULTIPART, multipartAttachmentError } from "../lib/forms.js";

function Attachment({ file, index, disabled, onChoose }) {
  const input = useRef(null);
  const label = file ? "Replace" : "Choose file…";
  return html`<div class="composer-form-file">
    <span class="composer-form-label">Local file</span>
    <div class="composer-file-selection">
      <${Button}
        disabled=${disabled}
        aria-label=${file ? `Replace file for field ${index + 1}` : `Choose file for field ${index + 1}`}
        onClick=${() => input.current.click()}
      >${label}</>
      <span role="status">
        ${file ? html`<strong>${file.name}</strong> · ${fmtBytes(file.size)}` : "No file selected"}
      </span>
    </div>
    <input
      type="file"
      hidden
      ref=${input}
      disabled=${disabled}
      onChange=${(event) => {
        const file = event.currentTarget.files?.[0];
        event.currentTarget.value = "";
        if (file) onChoose(file);
      }}
    />
    ${
      file?.size > FORM_LIMIT
        ? html`<span class="composer-file-error">This file exceeds 8 MiB.</span>`
        : null
    }
  </div>`;
}

export function FormFields({ fields, type, onChange, onApply, onClose, applying, dirty }) {
  const hintId = useId();
  const section = useRef(null);
  const focusAfterEdit = useRef(null);
  const attachmentError = type === MULTIPART ? multipartAttachmentError(fields) : "";
  const hint =
    attachmentError ||
    (dirty
      ? "Applying edits re-encodes the form and updates Content-Type."
      : "Edit a field to enable Apply to body.");

  useLayoutEffect(() => {
    if (focusAfterEdit.current) {
      section.current.querySelector(focusAfterEdit.current)?.focus();
      focusAfterEdit.current = null;
    }
  }, [fields]);

  const add = (value) => {
    focusAfterEdit.current = `[data-form-row="${fields.length}"] ${value === null ? ".composer-file-selection button" : "input"}`;
    onChange([...fields, { name: "", value }]);
  };
  const update = (index, field) => onChange(fields.map((item, i) => (i === index ? field : item)));
  const remove = (index, attachment) => {
    focusAfterEdit.current =
      fields.length > 1
        ? `[data-form-row="${Math.min(index, fields.length - 2)}"] input`
        : attachment
          ? "[data-add-attachment]"
          : "[data-add-field]";
    onChange(fields.filter((_, i) => i !== index));
  };

  return html`<section class="composer-form" aria-label="Form fields" ref=${section}>
    <div class="composer-form-actions">
      <${Button} data-add-field disabled=${applying} onClick=${() => add("")}>Add field</>
      ${type === MULTIPART ? html`<${Button} data-add-attachment disabled=${applying} onClick=${() => add(null)}>Add attachment</>` : null}
      <${Button} disabled=${applying} onClick=${onClose}>${dirty ? "Discard field edits" : "Back to body"}</>
      <${Button} variant="primary" disabled=${applying || !dirty || Boolean(attachmentError)} aria-describedby=${hintId} onClick=${onApply}>${applying ? "Encoding…" : "Apply to body"}</>
    </div>
    <p class="composer-tab-hint" id=${hintId} role="status">${hint}</p>
    ${fields.map((field, index) => {
      const attachment = typeof field.value !== "string";
      return html`<div class="composer-form-row" data-form-row=${index}>
        <label class="composer-form-control">
          <span class="composer-form-label">Field name</span>
          <${Input} aria-label=${`Field ${index + 1} name`} value=${field.name} disabled=${applying}
            onInput=${(event) => update(index, { ...field, name: event.target.value })} />
        </label>
        ${
          attachment
            ? html`<${Attachment} file=${field.value} index=${index} disabled=${applying}
              onChoose=${(file) => update(index, { ...field, value: file })} />`
            : html`<label class="composer-form-control">
              <span class="composer-form-label">Value</span>
              <textarea aria-label=${`Field ${index + 1} value`} class="composer-editor composer-form-value" rows="2" placeholder="Optional" value=${field.value} disabled=${applying}
                onInput=${(event) => update(index, { ...field, value: event.target.value })}></textarea>
            </label>`
        }
        <${Button} class="composer-form-remove" aria-label=${`Remove ${attachment ? "attachment" : "field"} ${index + 1}`}
          disabled=${applying} onClick=${() => remove(index, attachment)}>Remove</>
      </div>`;
    })}
  </section>`;
}
