import test from "node:test";
import assert from "node:assert/strict";
import { FORM_URLENCODED } from "./format.js";
import {
  MULTIPART,
  FORM_LIMIT,
  multipartAttachmentError,
  readFormFields,
  encodeFormFields,
  withContentType,
  decodeBodyBase64,
} from "./forms.js";

const bytes = (text) => new TextEncoder().encode(text);

test("incomplete and oversized attachments block both applying and encoding", async () => {
  const fields = [{ name: "upload", value: null }];
  assert.equal(multipartAttachmentError(fields), "Choose a file for each attachment.");
  await assert.rejects(encodeFormFields(fields, MULTIPART), /Choose a file/);

  const file = new File([new Uint8Array(FORM_LIMIT / 2 + 1)], "sample.bin");
  fields[0].value = file;
  assert.equal(multipartAttachmentError(fields), "");
  fields.push({ name: "upload", value: file });
  assert.equal(multipartAttachmentError(fields), "The attachments exceed 8 MiB.");
  await assert.rejects(encodeFormFields(fields, MULTIPART), /attachments exceed/);
});

test("URL-encoded editing preserves field order, repeats, and empty values", async () => {
  const fields = await readFormFields(bytes("?name=one+two&x=&%3Fname=%2b"), FORM_URLENCODED);
  assert.deepEqual(fields, [
    { name: "?name", value: "one two" },
    { name: "x", value: "" },
    { name: "?name", value: "+" },
  ]);
  fields[0].value = "edited & value";
  assert.equal(
    (await encodeFormFields(fields, FORM_URLENCODED)).body,
    "%3Fname=edited+%26+value&x=&%3Fname=%2B",
  );
  await assert.rejects(readFormFields(bytes("x=%G0"), FORM_URLENCODED));
});

test("multipart rebuild pairs its boundary header with ordered fields and file bytes", async () => {
  const attachment = Uint8Array.of(0, 255, 128, 13, 10);
  const file = new File([attachment], "sample.bin", { type: "application/octet-stream" });
  const fields = [
    { name: "tag", value: "first" },
    { name: "upload", value: file },
    { name: "tag", value: "" },
  ];
  const encoded = await encodeFormFields(fields, MULTIPART);
  assert.match(encoded.contentType, /^multipart\/form-data; boundary=/);
  const result = await readFormFields(decodeBodyBase64(encoded.body_base64), encoded.contentType);
  assert.deepEqual(
    result.map(({ name }) => name),
    ["tag", "upload", "tag"],
  );
  assert.equal(result[0].value, "first");
  assert.equal(result[1].value.name, "sample.bin");
  assert.deepEqual(new Uint8Array(await result[1].value.arrayBuffer()), attachment);
  assert.equal(result[2].value, "");
  assert.deepEqual(
    withContentType({ "content-type": ["stale"], Accept: ["*/*"] }, encoded.contentType),
    {
      Accept: ["*/*"],
      "Content-Type": [encoded.contentType],
    },
  );
});

test("multipart inspection preserves the original case-sensitive boundary", async () => {
  const raw = '--MiXeD\r\nContent-Disposition: form-data; name="x"\r\n\r\nvalue\r\n--MiXeD--\r\n';
  assert.deepEqual(await readFormFields(bytes(raw), "multipart/form-data; boundary=MiXeD"), [
    { name: "x", value: "value" },
  ]);
});
