// Bundle entry for the embedded httpsnippet engine (see ../export.go).
//
// httpsnippet-lite converts a HAR request object into a ready-to-run code
// snippet (curl, fetch, python-requests, go, …). This file is the esbuild
// entry that wraps it behind two stable globals the Go side calls through
// goja:
//
//   wiretapSnippet(harJson, target, client) -> Promise<string>
//   wiretapTargets()                        -> string (JSON array)
//
// Rebuild the committed bundle with `make snippet-bundle` (or
// `npm run snippet-bundle`) after changing this file or bumping the
// httpsnippet-lite dependency. The bundle targets ES2017 because goja
// implements ES6+ but not the newest syntax; esbuild lowers everything
// else (async/await stays, which goja supports).
import { HTTPSnippet, availableTargets } from "httpsnippet-lite";

function upperApplication(value) {
  // Media types are case-insensitive. A different spelling bypasses the
  // generator's case-sensitive form branch while preserving the real type
  // and any parameters; generated snippets are restored to the exact input
  // below.
  return value.replace(/^\s*application\//i, "Application/");
}

function uniqueHeaderName(headers, base) {
  let candidate = base;
  for (let i = 1; ; i++) {
    const lower = candidate.toLowerCase();
    const taken = (headers || []).some(function (h) {
      return h.name.toLowerCase() === lower;
    });
    if (!taken) return candidate;
    candidate = base + "-" + i;
  }
}

function fixCSharpFormContentType(out, original, generated) {
  const generatedLiteral = 'new MediaTypeHeaderValue("' + generated + '")';
  if (out.indexOf(generatedLiteral) === -1) return out;
  const escaped = JSON.stringify(original);
  // MediaTypeHeaderValue's string constructor only accepts a bare media type;
  // Parse accepts the original value including parameters such as charset.
  const replacement =
    original.indexOf(";") === -1
      ? "new MediaTypeHeaderValue(" + escaped + ")"
      : "MediaTypeHeaderValue.Parse(" + escaped + ")";
  // A function replacement avoids treating `$` sequences in the captured
  // Content-Type value as String.prototype.replace tokens.
  return out.replace(generatedLiteral, () => replacement);
}

// wiretapSnippet renders one HAR request as a code snippet. `client` may be
// an empty string to use the target's default client. The promise resolves
// synchronously in practice: esbuild rewrites httpsnippet-lite's dynamic
// imports into plain requires, so the Go caller can read the settled value
// as soon as goja drains its job queue.
globalThis.wiretapSnippet = function (harJson, target, client) {
  const har = JSON.parse(harJson);
  const contentType = har.postData?.mimeType;
  const formType = "application/x-www-form-urlencoded";
  const isForm = contentType?.split(";", 1)[0].trim().toLowerCase() === formType;
  const isCurl = target === "shell" && (!client || client === "curl");
  let clojureFormHeader = null;
  if (isForm) {
    // httpsnippet discards text for form postData unless it has params, and
    // rebuilding params can change ordering, repeats, or percent escapes.
    // Select the raw-body branches while leaving the real HTTP header intact.
    if (target === "csharp") {
      // The HttpClient generator uses this value to build a
      // MediaTypeHeaderValue; restore the exact input (and use Parse when it
      // carries parameters) after conversion.
      har.postData.mimeType = upperApplication(contentType);
    } else if (target === "clojure") {
      // The clj-http text/plain branch emits :body but removes Content-Type.
      // Carry the header under a harmless name and rename it back afterwards
      // so the generated request keeps its original Content-Type.
      const original = (har.headers || []).find(function (h) {
        return h.name.toLowerCase() === "content-type";
      });
      if (original) {
        const synthetic = uniqueHeaderName(har.headers, "Wiretap-Content-Type");
        har.headers.push({ name: synthetic, value: original.value });
        clojureFormHeader = { original: original.name, synthetic: synthetic };
      }
      har.postData.mimeType = "text/plain";
    } else if (target === "java" || target === "kotlin" || target === "r") {
      har.postData.mimeType = upperApplication(contentType);
    } else {
      har.postData.mimeType = "text/plain";
    }
  }
  const snippet = new HTTPSnippet(har);
  const options = isForm && isCurl ? { binary: true } : undefined;
  return snippet.convert(target, client || undefined, options).then(function (out) {
    // convert() returns null for an unknown target (an unknown client throws
    // on its own) and string | string[] otherwise; we always pass a single
    // request, so unwrap the array form.
    if (out === null || out === undefined) {
      throw new Error("unknown target: " + target);
    }
    out = Array.isArray(out) ? out.join("\n") : String(out);
    if (isForm && clojureFormHeader) {
      const key = ":" + clojureFormHeader.synthetic;
      const at = out.indexOf(key);
      if (at !== -1) {
        out =
          out.slice(0, at) +
          ":" +
          clojureFormHeader.original +
          out.slice(at + key.length);
      }
    }
    if (isForm && target === "csharp" && client === "httpclient") {
      out = fixCSharpFormContentType(out, contentType, upperApplication(contentType));
    }
    return out;
  });
};

// wiretapTargets returns the target catalog as JSON:
//   [{key, title, default, clients: [{key, title}]}, …]
globalThis.wiretapTargets = function () {
  const list = availableTargets().map(function (t) {
    return {
      key: t.key,
      title: t.title,
      default: t.default,
      clients: t.clients.map(function (c) {
        return { key: c.key, title: c.title };
      }),
    };
  });
  return JSON.stringify(list);
};
