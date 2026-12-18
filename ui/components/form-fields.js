import { html } from "../vendor/preact/index.js";
import { Button, Input } from "./ui.js";
import { fmtBytes } from "../lib/format.js";
import { FORM_LIMIT, MULTIPART } from "../lib/forms.js";

export function FormFields({ fields, type, onChange, onApply, onClose, applying, dirty }) {
  const update = (index, field) => onChange(fields.map((item, i) => (i === index ? field : item)));
  return html`<section class="composer-form" aria-label="Form fields">
    <div class="composer-form-actions">
      <${Button} disabled=${applying} onClick=${() => onChange([...fields, { name: "", value: "" }])}>Add field</>
      ${type === MULTIPART ? html`<${Button} disabled=${applying} onClick=${() => onChange([...fields, { name: "", value: null }])}>Add attachment</>` : null}
      <${Button} disabled=${applying} onClick=${onClose}>${dirty ? "Discard field edits" : "Back to body"}</>
      <${Button} variant="primary" disabled=${applying || !dirty || fields.some(({ value }) => value === null)} onClick=${onApply}>${applying ? "Encoding…" : "Apply to body"}</>
    </div>
    <p class="composer-tab-hint">${fields.length ? "Applying edits re-encodes the form and updates Content-Type." : "No form fields yet. Add a field to start."}</p>
    ${fields.map(
      (field, index) => html`<div class="composer-form-row">
      <${Input} aria-label=${`Field ${index + 1} name`} placeholder="Field name" value=${field.name} disabled=${applying}
        onInput=${(event) => update(index, { ...field, name: event.target.value })} />
      ${
        typeof field.value === "string"
          ? html`<textarea aria-label=${`Field ${index + 1} value`} class="composer-editor composer-form-value" rows="2" placeholder="Value (optional)" value=${field.value} disabled=${applying}
            onInput=${(event) => update(index, { ...field, value: event.target.value })}></textarea>`
          : html`<div class="composer-form-file">
            ${field.value ? html`<span>${field.value.name} · ${fmtBytes(field.value.size)}</span>` : null}
            <input type="file" aria-label=${`Choose attachment for field ${index + 1}`} disabled=${applying} onChange=${(
              event,
            ) => {
              const file = event.target.files?.[0];
              if (file) update(index, { ...field, value: file });
            }} />
            ${field.value?.size > FORM_LIMIT ? html`<span>This attachment exceeds 8 MiB.</span>` : null}
          </div>`
      }
      <${Button} aria-label=${`Remove field ${index + 1}`} disabled=${applying} onClick=${() => onChange(fields.filter((_, i) => i !== index))}>Remove</>
    </div>`,
    )}
  </section>`;
}
