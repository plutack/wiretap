// wiretap GUI root. Composes the Preact + htm component tree, owns app state
// (active tab, polled status, fetched rows, filters, selection) and wires the
// Wails bindings through lib/api.js. No build step: everything loads as ES
// modules, htm provides the tagged-template markup.
import { html, render } from "./vendor/preact/index.js";
import { useEffect, useRef, useState } from "./vendor/preact/index.js";
import { api } from "./lib/api.js";
import { StatusBar } from "./components/status-bar.js";
import { Sidebar } from "./components/sidebar.js";
import { SearchBar } from "./components/search-bar.js";
import { WebhookList } from "./components/webhook-list.js";
import { WebhookDetail } from "./components/webhook-detail.js";
import { TrafficList } from "./components/traffic-list.js";
import { TrafficDetail } from "./components/traffic-detail.js";
import { ScriptEditor } from "./components/script-editor.js";
import { Settings } from "./components/settings.js";
import { RequestComposer } from "./components/request-composer.js";
import { CommandPalette } from "./components/palette.js";
import { copyText } from "./lib/clipboard.js";
import { applyDisplayPrefs, loadDisplayPrefs } from "./lib/prefs.js";
import { downloadText } from "./lib/download.js";

applyDisplayPrefs(loadDisplayPrefs());

function Toast({ message }) {
  if (!message) return null;
  return html`<div class="workbench-toast">${message}</div>`;
}

function CommandDeck({
  activeTab,
  onChange,
  counts,
  onSearch,
  searchReset,
  project,
  filtered,
  total,
  bodySearch,
  onBodySearchChange,
  followControl,
}) {
  const tab = (id, label, glyph) => html`<button
    onClick=${() => onChange(id)}
    class="mode-tab ${activeTab === id ? "active" : ""}"
  >
    <span aria-hidden="true">${glyph}</span>
    <span>${label}</span>
    ${counts[id] == null ? null : html`<span class="mode-count">${counts[id]}</span>`}
  </button>`;

  return html`<div class="command-deck">
    <div class="command-topline">
      <nav class="mode-tabs" aria-label="Signal stream">
        ${tab("webhooks", "Ingress", "↘")}
        ${tab("traffic", "Traffic", "⇄")}
        ${tab("composer", "Compose", "↗")}
      </nav>
      ${
        activeTab === "composer"
          ? html`<div class="workspace-summary">Manual HTTP request workbench</div>`
          : html`<div class="search-cluster">
              <${SearchBar}
                onSearch=${onSearch}
                resetToken=${searchReset}
                placeholder=${activeTab === "webhooks" ? "Filter source, method, or route…" : "Filter method, host, URL, or status…"}
                showBodySearch=${activeTab === "traffic"}
                bodySearch=${bodySearch}
                onBodySearchChange=${onBodySearchChange}
              />
            </div>`
      }
      ${
        activeTab === "composer"
          ? null
          : html`<div class="workspace-summary">
              ${project ? `source:${project} · ` : ""}${total > filtered ? `${filtered} of ${total} matches` : `${filtered} visible`}
              ${followControl}
            </div>`
      }
    </div>
  </div>`;
}

function App() {
  const [activeTab, setActiveTab] = useState("webhooks");
  const [status, setStatus] = useState(null);
  const [webhooks, setWebhooks] = useState([]);
  const [webhookTotal, setWebhookTotal] = useState(0);
  const [captures, setCaptures] = useState([]);
  const [captureTotal, setCaptureTotal] = useState(0);
  const [scripts, setScripts] = useState([]);
  const [composeRecipes, setComposeRecipes] = useState([]);
  const [composerRequest, setComposerRequest] = useState(null);

  const [project, setProject] = useState("");
  const [sessions, setSessions] = useState([]);
  const [sessionTotal, setSessionTotal] = useState(0);
  const [sessionFilter, setSessionFilter] = useState(0); // 0 = all sessions
  const [methodFilter, setMethodFilter] = useState("");
  const [statusFilter, setStatusFilter] = useState("");
  const [search, setSearch] = useState("");
  const [searchReset, setSearchReset] = useState(0);
  // Only meaningful for traffic: extends the query to request/response bodies.
  const [searchBodies, setSearchBodies] = useState(false);

  const [selection, setSelection] = useState(null);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [follow, setFollow] = useState(true);
  const [queuedCount, setQueuedCount] = useState(0);
  const [pausedRows, setPausedRows] = useState(null);
  const lastVisibleCount = useRef(0);
  const selectionRequest = useRef(0);

  const [toast, setToast] = useState("");
  const toastTimer = useRef(null);
  const showToast = (msg, ms = 3000) => {
    setToast(msg);
    clearTimeout(toastTimer.current);
    toastTimer.current = setTimeout(() => setToast(""), ms);
  };

  // --- data loaders ------------------------------------------------------
  const loadStatus = async () => {
    try {
      setStatus(await api.status());
    } catch (e) {
      showToast("status: " + e);
    }
  };
  // The search text, method and status travel to SQLite with each request. They
  // are deliberately NOT applied again over the returned rows: the server
  // matches more fields than any local pass would (status for captures, source
  // IP for webhooks), so re-filtering locally would hide rows the query
  // legitimately matched.
  const loadWebhooks = async () => {
    try {
      const page = await api.listWebhooks({ project, query: search, method: methodFilter });
      setWebhooks((page && page.webhooks) || []);
      setWebhookTotal((page && page.total) || 0);
    } catch (e) {
      showToast("list webhooks: " + e);
    }
  };
  const loadCaptures = async () => {
    try {
      const page = await api.listCaptures({
        session_id: sessionFilter,
        query: search,
        method: methodFilter,
        status: statusFilter,
        body: searchBodies,
      });
      setCaptures((page && page.captures) || []);
      setCaptureTotal((page && page.total) || 0);
    } catch (e) {
      showToast("list captures: " + e);
    }
  };
  const loadSessions = async (beforeID = 0) => {
    try {
      const page = await api.listSessions(beforeID, 20);
      const rows = page.sessions || [];
      setSessionTotal(page.total || 0);
      setSessions((current) => {
        if (beforeID) {
          const seen = new Set(current.map((session) => session.id));
          return [...current, ...rows.filter((session) => !seen.has(session.id))];
        }
        const fresh = new Set(rows.map((session) => session.id));
        return [...rows, ...current.filter((session) => !fresh.has(session.id))];
      });
      return rows.length;
    } catch (e) {
      showToast("list sessions: " + e);
      return 0;
    }
  };
  const loadMoreSessions = () => {
    const oldest = sessions[sessions.length - 1];
    if (!oldest || sessions.length >= sessionTotal) return Promise.resolve(0);
    return loadSessions(oldest.id);
  };
  const loadScripts = async () => {
    try {
      setScripts((await api.listScripts()) || []);
    } catch (e) {
      showToast("list scripts: " + e);
    }
  };
  const loadComposeRecipes = async () => {
    try {
      setComposeRecipes((await api.listComposeRecipes()) || []);
    } catch (e) {
      showToast("list compose recipes: " + e);
    }
  };

  // Status and transform metadata have their own slower refresh cadence.
  useEffect(() => {
    loadStatus();
    loadScripts();
    loadComposeRecipes();
    const s = setInterval(loadStatus, 5000);
    return () => clearInterval(s);
  }, []);

  // Keep both stream counts warm so switching tabs never starts from an empty
  // count. Settings pauses the stream polling because it has no live rows.
  //
  // Every query input is a dependency, so changing the search or a lens re-runs
  // the effect instead of leaving the interval calling a stale closure. The
  // first run is debounced so a burst of keystrokes issues one query after the
  // last one rather than one per character.
  useEffect(() => {
    if (activeTab === "settings" || activeTab === "composer") return undefined;
    const tick = () => {
      loadWebhooks();
      loadCaptures();
      loadSessions();
    };
    const first = setTimeout(tick, 200);
    const t = setInterval(tick, 2000);
    return () => {
      clearTimeout(first);
      clearInterval(t);
    };
  }, [activeTab, project, sessionFilter, search, methodFilter, statusFilter, searchBodies]);

  useEffect(() => {
    if (!selection) return undefined;

    const closeOnEscape = (event) => {
      if (event.key === "Escape") {
        selectionRequest.current += 1;
        setSelection(null);
      }
    };
    window.addEventListener("keydown", closeOnEscape);
    return () => window.removeEventListener("keydown", closeOnEscape);
  }, [selection]);

  useEffect(() => {
    const onKeyDown = (event) => {
      if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteOpen(true);
      }
      if (event.key === "Escape") setPaletteOpen(false);
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

  useEffect(() => {
    if (activeTab === "composer" || activeTab === "settings") return;
    const count = activeTab === "webhooks" ? webhooks.length : captures.length;
    if (count > lastVisibleCount.current && !follow) {
      setQueuedCount((n) => n + count - lastVisibleCount.current);
    }
    if (follow) setQueuedCount(0);
    lastVisibleCount.current = count;
  }, [webhooks, captures, activeTab, follow]);

  // --- selection handlers ------------------------------------------------
  const openWebhook = async (proj, seq) => {
    const request = ++selectionRequest.current;
    try {
      const w = await api.getWebhook(proj, seq);
      if (request !== selectionRequest.current) return;
      setSelection({ kind: "webhook", data: w });
    } catch (e) {
      if (request !== selectionRequest.current) return;
      showToast("get webhook: " + e);
    }
  };
  const openCapture = async (id) => {
    const request = ++selectionRequest.current;
    try {
      const c = await api.getCapture(id);
      if (request !== selectionRequest.current) return;
      setSelection({ kind: "traffic", data: c });
    } catch (e) {
      if (request !== selectionRequest.current) return;
      showToast("get capture: " + e);
    }
  };
  const openScript = async (s) => {
    const request = ++selectionRequest.current;
    try {
      const full = await api.getScript(s.id);
      if (request !== selectionRequest.current) return;
      setSelection({ kind: "script", data: full });
    } catch (e) {
      if (request !== selectionRequest.current) return;
      showToast("get script: " + e);
    }
  };
  const newScript = () => {
    selectionRequest.current += 1;
    setSelection({
      kind: "script",
      data: {
        id: 0,
        name: "",
        trigger: "on_request",
        body: "",
        priority: 0,
        enabled: true,
        editor_key: Date.now(),
      },
    });
  };

  const importScript = async (file) => {
    try {
      const draft = await api.parseTransformFile(await file.text());
      selectionRequest.current += 1;
      setSelection({
        kind: "script",
        data: { ...draft, id: 0, editor_key: Date.now(), imported_from: file.name },
      });
      showToast(`Loaded ${file.name}. Review and save to import.`, 5000);
    } catch (e) {
      showToast(`Import failed: ${String(e)}`, 6000);
    }
  };

  const exportScript = async (input) => {
    const contents = await api.formatTransformFile(input);
    const slug =
      String(input.name || "transform")
        .trim()
        .toLowerCase()
        .replace(/[^a-z0-9]+/g, "-")
        .replace(/^-|-$/g, "") || "transform";
    downloadText(`${slug}.wiretap-transform.json`, contents);
  };

  const duplicateScript = (input) => {
    const sourceName = String(input.name || "Unnamed transform").trim() || "Unnamed transform";
    selectionRequest.current += 1;
    setSelection({
      kind: "script",
      data: {
        ...input,
        id: 0,
        name: `${sourceName} copy`,
        enabled: false,
        editor_key: Date.now(),
        draft_note: `Copy of ${sourceName} · disabled · unsaved`,
      },
    });
    showToast("Created a disabled draft. Review and save when ready.", 5000);
  };

  const openComposer = (request = null) => {
    selectionRequest.current += 1;
    setSelection(null);
    setComposerRequest(request ? { ...request, nonce: Date.now() } : null);
    setActiveTab("composer");
  };

  const decodeBase64Text = (value) => {
    const raw = atob(value || "");
    const bytes = Uint8Array.from(raw, (char) => char.charCodeAt(0));
    return new TextDecoder().decode(bytes);
  };

  const toggleScript = async (id, enabled) => {
    try {
      await api.setScriptEnabled(id, enabled);
      loadScripts();
      loadComposeRecipes();
    } catch (e) {
      showToast("toggle script: " + e);
    }
  };
  const saveScript = async (input) => {
    const id = await api.saveScript(input);
    setSelection((current) => {
      if (current?.kind !== "script" || current.data.id !== input.id) return current;
      return { kind: "script", data: { ...input, id, editor_key: current.data.editor_key } };
    });
    await loadScripts();
    await loadComposeRecipes();
    showToast(input.id ? `Updated script ${id}` : `Created script ${id}`);
    return id;
  };
  const deleteScript = async (id) => {
    await api.deleteScript(id);
    await loadScripts();
    await loadComposeRecipes();
    showToast(`Deleted script ${id}`);
  };

  // --- display rows ------------------------------------------------------
  // The rows are already the matching set: filtering happens in SQLite, so
  // there is no local pass to apply. Staying out of the way here also keeps the
  // method/status lens honest, since it now narrows the query rather than the
  // newest page.
  const displayedWebhooks = pausedRows ? pausedRows.webhooks : webhooks;
  const displayedCaptures = pausedRows ? pausedRows.captures : captures;

  const closeDetail = () => {
    selectionRequest.current += 1;
    setSelection(null);
  };

  const detailPane = () => {
    if (!selection) return null;
    if (selection.kind === "webhook")
      return html`<${WebhookDetail}
        webhook=${selection.data}
        defaultTarget=${(status && status.forward_url) || ""}
        onReplay=${api.replayWebhook}
        onLoadBody=${(limit) =>
          api.getWebhookBody(selection.data.project, selection.data.seq, limit)}
        onCompose=${async () => {
          const webhook = selection.data;
          try {
            const full = await api.getWebhookBody(webhook.project, webhook.seq, 0);
            if (full.truncated) throw new Error("the complete webhook body is unavailable");
            openComposer({
              method: webhook.method || "POST",
              url: (status && status.forward_url) || "",
              headers: webhook.headers || {},
              body: decodeBase64Text(full.body_base64),
              body_base64: full.body_base64 || "",
              apply_transforms: false,
            });
          } catch (e) {
            showToast("Could not open webhook in composer: " + e, 5000);
          }
        }}
        onExport=${(target, client) =>
          api.exportWebhook(selection.data.project, selection.data.seq, target, client)}
        onClose=${closeDetail}
      />`;
    if (selection.kind === "traffic")
      return html`<${TrafficDetail}
        capture=${selection.data}
        onExport=${(target, client) => api.exportCapture(selection.data.id, target, client)}
        onLoadBody=${(part, limit) => api.getCaptureBody(selection.data.id, part, limit)}
        onCompose=${async () => {
          const capture = selection.data;
          try {
            const body = await api.getCaptureBody(capture.id, "request", 0);
            if (body.truncated) throw new Error("the complete captured body is unavailable");
            openComposer({
              method: capture.method || "GET",
              url: capture.url || "",
              headers: capture.req_headers || {},
              body: decodeBase64Text(body.body_base64),
              body_base64: body.body_base64 || "",
              // A capture is already what Wiretap sent. Preserve it by default.
              apply_transforms: false,
            });
          } catch (e) {
            showToast("Could not open capture in composer: " + e, 5000);
          }
        }}
        onClose=${closeDetail}
      />`;
    if (selection.kind === "script")
      return html`<${ScriptEditor}
        script=${selection.data}
        onSave=${saveScript}
        onDelete=${deleteScript}
        onTest=${api.testScript}
        onExport=${exportScript}
        onDuplicate=${duplicateScript}
        onClose=${closeDetail}
      />`;
    return null;
  };

  const changeTab = (tab) => {
    selectionRequest.current += 1;
    setActiveTab(tab);
    setSelection(null);
  };

  const toggleSettings = () => {
    selectionRequest.current += 1;
    setSelection(null);
    setActiveTab((tab) => (tab === "settings" ? "webhooks" : "settings"));
  };

  const paletteActions = [
    { id: "webhooks", label: "Show ingress", glyph: "↘", run: () => changeTab("webhooks") },
    { id: "traffic", label: "Show traffic", glyph: "⇄", run: () => changeTab("traffic") },
    { id: "composer", label: "Compose request", glyph: "↗", run: () => openComposer() },
    { id: "settings", label: "Open settings", glyph: "⚙", run: toggleSettings },
    { id: "transform", label: "New transform", glyph: "+", run: newScript },
    {
      id: "clear",
      label: "Clear filters",
      glyph: "×",
      run: () => {
        setSearch("");
        setSearchReset((reset) => reset + 1);
        setSearchBodies(false);
        setMethodFilter("");
        setStatusFilter("");
        setProject("");
        setSessionFilter(0);
      },
    },
    ...(selection?.kind === "traffic"
      ? [
          {
            id: "copy-url",
            label: "Copy selected URL",
            glyph: "↗",
            run: () => copyText(selection.data.url).then(() => showToast("URL copied")),
          },
        ]
      : []),
    ...(selection?.kind === "webhook"
      ? [
          {
            id: "replay",
            label: "Replay selected webhook",
            glyph: "↻",
            run: async () => {
              const target = (status && status.forward_url) || "";
              if (!target) {
                showToast("Set a default forward URL in Settings first");
                return;
              }
              try {
                const result = await api.replayWebhook(
                  selection.data.project,
                  selection.data.seq,
                  target,
                );
                showToast(`Replayed → HTTP ${result.status}`);
              } catch (e) {
                showToast("replay: " + e, 5000);
              }
            },
          },
        ]
      : []),
  ];

  const followButton = html`<button class="follow-control ${follow ? "active" : ""}" onClick=${() => {
    if (follow) setPausedRows({ webhooks, captures });
    else setPausedRows(null);
    setFollow((v) => !v);
    setQueuedCount(0);
  }}>
    <span class="live-dot ${follow ? "online" : ""}"></span>${follow ? "Following" : "Paused"}
  </button>`;

  return html`<div class="workbench">
    <${StatusBar}
      status=${status}
      settingsActive=${activeTab === "settings"}
      onOpenSettings=${toggleSettings}
      onOpenPalette=${() => setPaletteOpen(true)}
      onRefresh=${() => {
        loadStatus();
        loadScripts();
        loadComposeRecipes();
        if (activeTab === "webhooks") loadWebhooks();
        else if (activeTab === "traffic") loadCaptures();
      }}
    />
    <div class="workbench-body">
      <${Sidebar}
        projects=${(status && status.connected_projects) || []}
        selectedProject=${project}
        onSelectProject=${setProject}
        sessions=${sessions}
        sessionTotal=${sessionTotal}
        sessionsHaveMore=${sessions.length < sessionTotal}
        onLoadMoreSessions=${loadMoreSessions}
        selectedSession=${sessionFilter}
        onSelectSession=${(id) => {
          setSessionFilter(id);
          if (activeTab !== "traffic") changeTab("traffic");
        }}
        scripts=${scripts}
        onScriptToggle=${toggleScript}
        onScriptSelect=${openScript}
        onNewScript=${newScript}
        onImportScript=${importScript}
        methodFilter=${methodFilter}
        onMethodFilterChange=${setMethodFilter}
        statusFilter=${statusFilter}
        onStatusFilterChange=${setStatusFilter}
      />
      <div class="workspace">
        ${
          activeTab === "settings"
            ? html`<main class="workspace-main full">
              <section class="event-stage">
                <${Settings} onToast=${showToast} onSaved=${loadStatus} />
              </section>
            </main>`
            : html`<${CommandDeck}
                activeTab=${activeTab}
                onChange=${changeTab}
                counts=${{ webhooks: displayedWebhooks.length, traffic: displayedCaptures.length, composer: null }}
                onSearch=${setSearch}
                searchReset=${searchReset}
                project=${project}
                filtered=${activeTab === "webhooks" ? displayedWebhooks.length : activeTab === "traffic" ? displayedCaptures.length : 0}
                total=${activeTab === "webhooks" ? webhookTotal : activeTab === "traffic" ? captureTotal : 0}
                bodySearch=${searchBodies}
                onBodySearchChange=${setSearchBodies}
                followControl=${html`<span class="follow-cluster">
                  ${followButton}
                  ${
                    queuedCount > 0
                      ? html`<button class="new-events-pill" onClick=${() => {
                          setFollow(true);
                          setPausedRows(null);
                          setQueuedCount(0);
                        }}>${queuedCount} new event${queuedCount === 1 ? "" : "s"}</button>`
                      : null
                  }
                </span>`}
              />
              <main class="workspace-main">
                <section class="event-stage">
                  ${
                    activeTab === "composer"
                      ? html`<${RequestComposer}
              initialRequest=${composerRequest}
              recipes=${composeRecipes}
              onApplyRecipe=${api.applyComposeRecipe}
              onSend=${api.sendComposedRequest}
              onToast=${showToast}
              compact=${selection?.kind === "script"}
            />`
                      : activeTab === "webhooks"
                        ? html`<${WebhookList}
                        webhooks=${displayedWebhooks}
                        onSelect=${openWebhook}
                        selectedKey=${
                          selection && selection.kind === "webhook"
                            ? `${selection.data.project}-${selection.data.seq}`
                            : null
                        }
                      />`
                        : html`<${TrafficList}
                        captures=${displayedCaptures}
                        onSelect=${openCapture}
                        selectedId=${
                          selection && selection.kind === "traffic" ? selection.data.id : null
                        }
                      />`
                  }
                </section>
        ${detailPane()}
              </main>`
        }
      </div>
    </div>
    <${Toast} message=${toast} />
    ${paletteOpen ? html`<${CommandPalette} actions=${paletteActions} onClose=${() => setPaletteOpen(false)} />` : null}
  </div>`;
}

render(html`<${App} />`, document.getElementById("app"));
