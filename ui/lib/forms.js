import { FORM_URLENCODED } from "./format.js";

export const MULTIPART = "multipart/form-data";
export const FORM_LIMIT = 8 * 1024 * 1024;

export function mediaType(contentType) {
  return String(contentType || "")
    .split(";", 1)[0]
    .trim()
    .toLowerCase();
}

export function contentTypeHeader(headers) {
  const pair = Object.entries(headers || {}).find(([key]) => key.toLowerCase() === "content-type");
  return pair?.[1]?.[0] || "";
}

export function withContentType(headers, type) {
  return {
    ...Object.fromEntries(
      Object.entries(headers).filter(([key]) => key.toLowerCase() !== "content-type"),
    ),
    "Content-Type": [type],
  };
}

export function decodeBodyBase64(value) {
  return Uint8Array.from(atob(value || ""), (char) => char.charCodeAt(0));
}

export function encodeBodyBase64(bytes) {
  let raw = "";
  for (let i = 0; i < bytes.length; i += 8192) {
    raw += String.fromCharCode(...bytes.subarray(i, i + 8192));
  }
  return btoa(raw);
}

export async function readFormFields(bytes, contentType) {
  if (bytes.length > FORM_LIMIT)
    throw new Error("Form editing and inspection are limited to 8 MiB.");
  const type = mediaType(contentType);
  if (!bytes.length) return [];
  if (type === FORM_URLENCODED) {
    const text = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes);
    // Parse each component strictly. URLSearchParams(string) accepts malformed
    // encoding and treats a leading '?' as a query delimiter, not a field name.
    const decode = (part) => decodeURIComponent(part.replace(/\+/g, " "));
    return text
      .split("&")
      .filter(Boolean)
      .map((field) => {
        const equals = field.indexOf("=");
        return {
          name: decode(equals < 0 ? field : field.slice(0, equals)),
          value: equals < 0 ? "" : decode(field.slice(equals + 1)),
        };
      });
  }
  if (type !== MULTIPART) throw new Error("This body is not a supported form.");
  // Pass the header directly. A Blob's type lowercases the boundary too.
  const response = new Response(bytes, { headers: { "Content-Type": contentType } });
  const form = await response.formData();
  return Array.from(form, ([name, value]) => ({ name, value }));
}

export function multipartAttachmentError(fields) {
  let fileBytes = 0;
  let missing = false;
  for (const { value } of fields) {
    if (value === null) missing = true;
    else if (typeof value !== "string") fileBytes += value.size;
  }
  if (fileBytes > FORM_LIMIT) return "The attachments exceed 8 MiB.";
  if (missing) return "Choose a file for each attachment.";
  return "";
}

export async function encodeFormFields(fields, type) {
  if (type === FORM_URLENCODED) {
    const params = new URLSearchParams();
    for (const { name, value } of fields) {
      if (typeof value !== "string") throw new Error("URL-encoded forms cannot contain files.");
      params.append(name, value);
    }
    const body = params.toString();
    if (body.length > FORM_LIMIT) throw new Error("The encoded form exceeds 8 MiB.");
    return { body, body_base64: "", contentType: type };
  }
  if (type !== MULTIPART) throw new Error("This body is not a supported form.");
  const attachmentError = multipartAttachmentError(fields);
  if (attachmentError) throw new Error(attachmentError);
  const form = new FormData();
  for (const { name, value } of fields) form.append(name, value);
  const response = new Response(form);
  const bytes = new Uint8Array(await response.arrayBuffer());
  if (bytes.length > FORM_LIMIT) throw new Error("The encoded form exceeds 8 MiB.");
  return {
    body: "",
    body_base64: encodeBodyBase64(bytes),
    contentType: response.headers.get("Content-Type"),
  };
}
