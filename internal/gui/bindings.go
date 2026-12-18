// Package gui exposes the Wails binding surface for the wiretap GUI. It is a
// thin, marshaling-only adapter over the already-tested composition root
// (internal/app): every method delegates straight to *app.App and reshapes
// the store row types into JSON-friendly views for the frontend.
//
// Design notes:
//   - This package does NOT import Wails. Keeping the Wails runtime out of the
//     binding layer means it compiles and tests with the default build (no
//     `gui` build tag, no webkit2gtk/CGO), so `go test -race ./...` stays green
//     on machines that lack the GUI toolchain. The only file that imports Wails
//     is internal/cli/gui.go, build-tagged `gui`.
//   - Detailed capture views include bounded Base64 body previews. Full bytes
//     cross the bridge only after an explicit Save/Copy request.
//   - DTOs flatten store.WebhookRow / store.TrafficCaptureRow so the frontend
//     never sees SQL/relayproto types (same isolation localapi uses).
package gui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/plutack/wiretap/internal/app"
	"github.com/plutack/wiretap/internal/secretstore"
	"github.com/plutack/wiretap/internal/store"
)

// listLimit is the row cap for list calls. Matches the localapi default; big
// enough for an MVP dashboard, small enough to keep payload sane.
const (
	listLimit        = 100
	bodyPreviewLimit = 256 * 1024
)

// Bindings is the struct registered with wails.Run as the bound App. Every
// exported method becomes a callable in the frontend's wailsjs bindings.
type Bindings struct {
	app                  *app.App
	version              string
	onTitlebarModeChange func(string)
	saveBodyFile         func(string, []byte) error
	secrets              secretstore.Store
}

// Option configures a Bindings.
type Option func(*Bindings)

// WithVersion sets the version string reported by Status (from the build).
func WithVersion(v string) Option { return func(b *Bindings) { b.version = v } }

// WithTitlebarModeChanged applies a saved titlebar mode to the live desktop
// window. Keeping the callback generic preserves this package's Wails-free
// test surface.
func WithTitlebarModeChanged(fn func(string)) Option {
	return func(b *Bindings) { b.onTitlebarModeChange = fn }
}

// WithBodyFileSaver installs the native save-dialog handler.
func WithBodyFileSaver(fn func(string, []byte) error) Option {
	return func(b *Bindings) { b.saveBodyFile = fn }
}

// WithSecretStore replaces the OS keyring for tests.
func WithSecretStore(store secretstore.Store) Option { return func(b *Bindings) { b.secrets = store } }

// New builds a binding layer over a (already-Open) *app.App. The caller owns the
// App lifecycle (Open/StartTunnel/Close); the bindings are read-only w.r.t. it
// except for ReplayWebhook, which mutates an external target URL, not the store.
func New(a *app.App, opts ...Option) *Bindings {
	b := &Bindings{app: a, version: "dev", secrets: secretstore.System{}}
	for _, o := range opts {
		o(b)
	}
	return b
}

// --- Views ---------------------------------------------------------------

// WebhookView is the GUI + wailsjs DTO for a webhook row. Body content is never
// inlined: list responses carry BodyLen only, and GetWebhook adds a bounded
// BodyBase64 preview (see webhookPreviewBytes) plus BodyTruncated. The full
// body is fetched on demand through GetWebhookBody, so a large payload cannot
// cross the IPC boundary just because a row was selected.
type WebhookView struct {
	Project       string              `json:"project"`
	Seq           int64               `json:"seq"`
	ReceivedAt    string              `json:"received_at"` // RFC3339 UTC
	SourceIP      string              `json:"source_ip,omitempty"`
	Method        string              `json:"method,omitempty"`
	Path          string              `json:"path,omitempty"`
	Headers       map[string][]string `json:"headers,omitempty"`
	BodyBase64    string              `json:"body_base64,omitempty"`
	BodyLen       int                 `json:"body_len"`
	BodyTruncated bool                `json:"body_truncated,omitempty"`
}

// webhookPreviewBytes caps the body prefix GetWebhook ships to the webview.
// The detail pane renders this immediately and offers "show more" through
// GetWebhookBody; anything larger is a one-click, explicitly bounded fetch.
// Same value as the traffic-capture preview step so both panes page alike.
const webhookPreviewBytes = 256 * 1024

// CaptureView is the GUI DTO for a traffic capture. Bodies are omitted in list
// responses; GetCapture fills bounded Base64 previews for the detail pane.
type CaptureView struct {
	ID                int64               `json:"id"`
	SessionID         int64               `json:"session_id,omitempty"`
	At                string              `json:"at"` // RFC3339 UTC
	Method            string              `json:"method,omitempty"`
	URL               string              `json:"url,omitempty"`
	Status            int                 `json:"status,omitempty"`
	ReqHeaders        map[string][]string `json:"req_headers,omitempty"`
	ReqBodyBase64     string              `json:"req_body_base64,omitempty"`
	ReqBodyLen        int                 `json:"req_body_len"`
	ReqBodyTruncated  bool                `json:"req_body_truncated,omitempty"`
	RespHeaders       map[string][]string `json:"resp_headers,omitempty"`
	RespBodyBase64    string              `json:"resp_body_base64,omitempty"`
	RespBodyLen       int                 `json:"resp_body_len"`
	RespBodyTruncated bool                `json:"resp_body_truncated,omitempty"`
}

// CaptureBodyView is one bounded or complete body fetched on demand.
type CaptureBodyView struct {
	BodyBase64 string `json:"body_base64,omitempty"`
	BodyLen    int    `json:"body_len"`
	Truncated  bool   `json:"truncated,omitempty"`
}

// StatusView is the status-bar payload: build version plus the resolved app
// state the GUI shows in its header.
type StatusView struct {
	Version           string   `json:"version"`
	StoreOpen         bool     `json:"store_open"`
	RelayURL          string   `json:"relay_url,omitempty"`
	ForwardURL        string   `json:"forward_url,omitempty"`
	TunnelRunning     bool     `json:"tunnel_running"`
	ConnectedProjects []string `json:"connected_projects,omitempty"`
}

// SessionView is the GUI DTO for one interception session (a `wiretap
// intercept start` run). EndedAt is empty only while the session is still
// running; Interrupted marks a session that ended without a clean shutdown,
// which startup closes out with a backfilled EndedAt.
type SessionView struct {
	ID          int64  `json:"id"`
	StartedAt   string `json:"started_at"`         // RFC3339 UTC
	EndedAt     string `json:"ended_at,omitempty"` // empty = still running
	Shell       string `json:"shell,omitempty"`
	ProxyAddr   string `json:"proxy_addr,omitempty"`
	Captures    int    `json:"captures"`
	Running     bool   `json:"running"`
	Interrupted bool   `json:"interrupted"`
}

type SessionPageView struct {
	Sessions []SessionView `json:"sessions"`
	Total    int           `json:"total"`
	HasMore  bool          `json:"has_more"`
}

// CaptureQueryInput is the GUI's capture list request. The zero value lists the
// newest page with no filtering, which is what the dashboard shows by default.
//
// The filter travels to SQLite rather than being applied in the frontend,
// because the frontend only ever holds one page: matching there could never find
// a capture older than that page.
type CaptureQueryInput struct {
	SessionID int64  `json:"session_id"`
	Query     string `json:"query,omitempty"`
	Method    string `json:"method,omitempty"`
	Status    string `json:"status,omitempty"`
	// Body extends Query matching to request/response bodies. Opt-in: no index
	// can serve a substring match, so it reads every body it scans.
	Body bool `json:"body,omitempty"`
	// BeforeID pages backwards from a previous page's last row.
	BeforeID int64 `json:"before_id,omitempty"`
	// Limit caps the page; 0 uses the GUI list cap.
	Limit int `json:"limit,omitempty"`
}

// CapturePageView is one page of capture rows plus the size of the whole
// filtered set, so the deck can show "100 of 1,432 matches".
type CapturePageView struct {
	Captures []CaptureView `json:"captures"`
	Total    int64         `json:"total"`
	HasMore  bool          `json:"has_more"`
}

// WebhookQueryInput is the GUI's webhook list request; the counterpart of
// CaptureQueryInput.
type WebhookQueryInput struct {
	Project   string `json:"project,omitempty"`
	Query     string `json:"query,omitempty"`
	Method    string `json:"method,omitempty"`
	BeforeSeq int64  `json:"before_seq,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

// WebhookPageView is one page of webhook summaries plus the filtered-set size.
type WebhookPageView struct {
	Webhooks []WebhookView `json:"webhooks"`
	Total    int64         `json:"total"`
	HasMore  bool          `json:"has_more"`
}

// ReplayResult is the return value of ReplayWebhook: the upstream HTTP status.
type ReplayResult struct {
	Status int `json:"status"`
}

// ComposeRequestInput is an arbitrary request authored in the GUI.
type ComposeRequestInput struct {
	Method          string              `json:"method"`
	URL             string              `json:"url"`
	Headers         map[string][]string `json:"headers"`
	Body            string              `json:"body"`
	BodyBase64      string              `json:"body_base64,omitempty"` // original or file-backed bytes
	ApplyTransforms bool                `json:"apply_transforms"`
}

// ComposeResponseView is the bounded response shown by the composer.
type ComposeResponseView struct {
	Status     int                 `json:"status"`
	Headers    map[string][]string `json:"headers"`
	BodyBase64 string              `json:"body_base64,omitempty"`
	BodyLen    int                 `json:"body_len"`
	Truncated  bool                `json:"truncated,omitempty"`
	DurationMS int64               `json:"duration_ms"`
}

// ComposeRecipeView describes an enabled, user-authored source-to-request
// adapter available in the composer.
type ComposeRecipeView struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ComposeRecipeInput is raw source text plus the base destination supplied to
// a selected preparation recipe.
type ComposeRecipeInput struct {
	RecipeID string `json:"recipe_id"`
	Source   string `json:"source"`
	BaseURL  string `json:"base_url"`
}

// ComposeRecipeDraftView is the editable request produced by a recipe. Recipe
// application never sends it and deliberately disables the automatic replay
// chain until the user opts back in.
type ComposeRecipeDraftView struct {
	Method          string              `json:"method"`
	URL             string              `json:"url"`
	Headers         map[string][]string `json:"headers"`
	Body            string              `json:"body"`
	ApplyTransforms bool                `json:"apply_transforms"`
	Logs            []string            `json:"logs,omitempty"`
}

// ScriptView is the GUI + wailsjs DTO for a stored script. It mirrors
// store.ScriptRow with JSON-friendly field names; timestamps are RFC3339 UTC.
type ScriptView struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Trigger   string `json:"trigger"`
	Body      string `json:"body"`
	Priority  int    `json:"priority"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// ScriptInput is the payload the editor sends to SaveScript. ID == 0 means
// "create"; a non-zero ID updates that row.
type ScriptInput struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Trigger  string `json:"trigger"`
	Body     string `json:"body"`
	Priority int    `json:"priority"`
	Enabled  bool   `json:"enabled"`
}

// TransformFileView is an imported portable transform. ID is intentionally
// absent: the GUI opens this as an unsaved draft for review and testing.
type TransformFileView struct {
	Name     string `json:"name"`
	Trigger  string `json:"trigger"`
	Body     string `json:"body"`
	Priority int    `json:"priority"`
	Enabled  bool   `json:"enabled"`
}

// ScriptTestRequest is the test-run payload: the script body plus a sample
// exchange (usually filled from the selected capture/webhook).
type ScriptTestRequest struct {
	Body    string            `json:"body"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	ReqBody string            `json:"req_body"`
	Status  int               `json:"status"`
}

// ScriptTestView is the test-run outcome the editor renders: the mutated
// request/response plus console logs and rejection state. Error, when set, is
// the script exception message (logs are still populated up to the failure).
type ScriptTestView struct {
	Method       string              `json:"method"`
	URL          string              `json:"url"`
	ReqHeaders   map[string][]string `json:"req_headers"`
	ReqBody      string              `json:"req_body"`
	Status       int                 `json:"status"`
	RespHeaders  map[string][]string `json:"resp_headers"`
	RespBody     string              `json:"resp_body"`
	Logs         []string            `json:"logs"`
	Rejected     bool                `json:"rejected"`
	RejectReason string              `json:"reject_reason,omitempty"`
	Error        string              `json:"error,omitempty"`
}

// --- Bound methods -------------------------------------------------------

// ListWebhooks returns one page of webhooks matching in, newest-first. The
// predicate runs in SQLite, so a match older than any page already held is still
// found. Body/Headers are omitted (use GetWebhook for the full payload).
func (b *Bindings) ListWebhooks(in WebhookQueryInput) (WebhookPageView, error) {
	page, err := b.app.Webhooks(context.Background(), store.WebhookFilter{
		Project:   in.Project,
		Query:     in.Query,
		Method:    in.Method,
		BeforeSeq: in.BeforeSeq,
		Limit:     clampListLimit(in.Limit),
	})
	if err != nil {
		return WebhookPageView{}, fmt.Errorf("list webhooks: %w", err)
	}
	return WebhookPageView{
		Webhooks: webhookSummary(page.Rows),
		Total:    page.Total,
		HasMore:  page.HasMore,
	}, nil
}

// clampListLimit keeps a caller-supplied page size within the GUI's list cap.
func clampListLimit(limit int) int {
	if limit <= 0 || limit > listLimit {
		return listLimit
	}
	return limit
}

// SendComposedRequest validates and sends one arbitrary request from the GUI.
func (b *Bindings) SendComposedRequest(in ComposeRequestInput) (ComposeResponseView, error) {
	if strings.TrimSpace(in.URL) == "" {
		return ComposeResponseView{}, errors.New("send request: URL is required")
	}
	headers := http.Header{}
	for key, values := range in.Headers {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		for _, value := range values {
			headers.Add(key, value)
		}
	}
	body := []byte(in.Body)
	if in.BodyBase64 != "" {
		var err error
		body, err = base64.StdEncoding.DecodeString(in.BodyBase64)
		if err != nil {
			return ComposeResponseView{}, fmt.Errorf("send request: invalid body encoding: %w", err)
		}
	}
	result, err := b.app.SendRequest(context.Background(), in.Method, strings.TrimSpace(in.URL), headers, body, in.ApplyTransforms)
	if err != nil {
		return ComposeResponseView{}, err
	}
	return ComposeResponseView{
		Status: result.Status, Headers: map[string][]string(result.Headers),
		BodyBase64: base64.StdEncoding.EncodeToString(result.Body), BodyLen: result.BodyLen,
		Truncated: result.Truncated, DurationMS: result.DurationMS,
	}, nil
}

// ListComposeRecipes returns enabled user-authored preparation recipes.
func (b *Bindings) ListComposeRecipes() ([]ComposeRecipeView, error) {
	rows, err := b.app.ComposeRecipes(context.Background())
	if err != nil {
		return nil, fmt.Errorf("list compose recipes: %w", err)
	}
	out := make([]ComposeRecipeView, 0, len(rows))
	for _, row := range rows {
		out = append(out, ComposeRecipeView{ID: row.ID, Name: row.Name, Description: row.Description})
	}
	return out, nil
}

// ApplyComposeRecipe prepares an editable request from arbitrary source text.
// It is side-effect free: no HTTP request is sent from this method.
func (b *Bindings) ApplyComposeRecipe(in ComposeRecipeInput) (ComposeRecipeDraftView, error) {
	if strings.TrimSpace(in.RecipeID) == "" {
		return ComposeRecipeDraftView{}, errors.New("apply compose recipe: recipe is required")
	}
	if strings.TrimSpace(in.Source) == "" {
		return ComposeRecipeDraftView{}, errors.New("apply compose recipe: source is required")
	}
	draft, err := b.app.ApplyComposeRecipe(context.Background(), in.RecipeID, in.Source, in.BaseURL)
	if err != nil {
		return ComposeRecipeDraftView{}, err
	}
	return ComposeRecipeDraftView{
		Method: draft.Method, URL: draft.URL, Headers: map[string][]string(draft.Headers),
		Body: draft.Body, ApplyTransforms: false, Logs: draft.Logs,
	}, nil
}

// GetCapture returns capture metadata, headers, and bounded body previews.
func (b *Bindings) GetCapture(id int64) (CaptureView, error) {
	c, err := b.app.CapturePreviewByID(context.Background(), id, bodyPreviewLimit)
	if err != nil {
		return CaptureView{}, fmt.Errorf("get capture %d: %w", id, err)
	}
	return captureDetail(c), nil
}

// GetCaptureBody returns a request or response body prefix. limit <= 0 returns
// the complete body and should only be used for explicit user actions.
func (b *Bindings) GetCaptureBody(id int64, part string, limit int) (CaptureBodyView, error) {
	if part != "request" && part != "response" {
		return CaptureBodyView{}, fmt.Errorf("get capture body: invalid part %q", part)
	}
	body, bodyLen, err := b.app.CaptureBody(context.Background(), id, part == "response", limit)
	if err != nil {
		return CaptureBodyView{}, fmt.Errorf("get capture %d %s body: %w", id, part, err)
	}
	return CaptureBodyView{
		BodyBase64: base64.StdEncoding.EncodeToString(body),
		BodyLen:    bodyLen,
		Truncated:  len(body) < bodyLen,
	}, nil
}

// SaveBodyFile decodes exact bytes and hands them to the desktop save dialog.
// The caller cannot supply a filesystem path; the dialog owns that choice.
func (b *Bindings) SaveBodyFile(bodyBase64 string) error {
	if b.saveBodyFile == nil {
		return errors.New("save body: native save dialog unavailable")
	}
	body, err := base64.StdEncoding.DecodeString(bodyBase64)
	if err != nil {
		return fmt.Errorf("save body: invalid body encoding: %w", err)
	}
	return b.saveBodyFile("wiretap-body.bin", body)
}

// ListCaptures returns one page of traffic captures matching in, newest-first.
// The predicate runs in SQLite, so a capture older than any page already held is
// still found. Bodies and full header maps are omitted (use GetCapture for the
// detail payload).
func (b *Bindings) ListCaptures(in CaptureQueryInput) (CapturePageView, error) {
	page, err := b.app.CaptureSummaries(context.Background(), store.CaptureFilter{
		SessionID: in.SessionID,
		Query:     in.Query,
		Method:    in.Method,
		Status:    in.Status,
		Body:      in.Body,
		BeforeID:  in.BeforeID,
		Limit:     clampListLimit(in.Limit),
	})
	if err != nil {
		return CapturePageView{}, fmt.Errorf("list captures: %w", err)
	}
	return CapturePageView{
		Captures: captureSummary(page.Rows),
		Total:    page.Total,
		HasMore:  page.HasMore,
	}, nil
}

// ListSessions returns one cursor-paginated page of recorded interception
// sessions, newest-first, plus the unpaginated total for the sidebar count.
func (b *Bindings) ListSessions(beforeID int64, limit int) (SessionPageView, error) {
	if limit <= 0 || limit > listLimit {
		limit = 20
	}
	rows, total, err := b.app.InterceptSessionsPage(context.Background(), beforeID, limit+1)
	if err != nil {
		return SessionPageView{}, fmt.Errorf("list sessions: %w", err)
	}
	hasMore := len(rows) > limit
	if hasMore {
		rows = rows[:limit]
	}
	activeSessionID := b.app.ActiveInterceptSessionID()
	out := make([]SessionView, 0, len(rows))
	for _, r := range rows {
		v := SessionView{
			ID:          r.ID,
			StartedAt:   r.StartedAt.Format(time.RFC3339),
			Shell:       r.Shell,
			ProxyAddr:   r.ProxyAddr,
			Captures:    r.Captures,
			Running:     r.ID == activeSessionID,
			Interrupted: r.Interrupted,
		}
		if !r.EndedAt.IsZero() {
			v.EndedAt = r.EndedAt.Format(time.RFC3339)
		}
		out = append(out, v)
	}
	return SessionPageView{Sessions: out, Total: total, HasMore: hasMore}, nil
}

// GetWebhook returns one webhook with headers and a bounded body preview for the
// detail view and the replay form. Returns an error suitable for the frontend
// when the row is absent (errors.Is, store.ErrNotFound).
func (b *Bindings) GetWebhook(project string, seq int64) (WebhookView, error) {
	wh, err := b.app.WebhookBySeq(context.Background(), project, seq)
	if err != nil {
		return WebhookView{}, fmt.Errorf("get webhook %s/%d: %w", project, seq, err)
	}
	return webhookDetail(wh), nil
}

// GetWebhookBody returns a bounded webhook body prefix. limit <= 0 returns the
// complete body and should only be used for explicit user actions (render all,
// copy all, save).
func (b *Bindings) GetWebhookBody(project string, seq int64, limit int) (CaptureBodyView, error) {
	body, bodyLen, err := b.app.WebhookBody(context.Background(), project, seq, limit)
	if err != nil {
		return CaptureBodyView{}, fmt.Errorf("get webhook %s/%d body: %w", project, seq, err)
	}
	return CaptureBodyView{
		BodyBase64: base64.StdEncoding.EncodeToString(body),
		BodyLen:    bodyLen,
		Truncated:  len(body) < bodyLen,
	}, nil
}

// ReplayWebhook re-POSTs a stored webhook to targetURL and returns the upstream
// HTTP status. Delegates to app.App.ReplayWebhook (byte-exact body + hop-by-hop
// stripping already handled there).
func (b *Bindings) ReplayWebhook(project string, seq int64, targetURL string) (ReplayResult, error) {
	if targetURL == "" {
		return ReplayResult{}, errors.New("replay: target URL is required")
	}
	status, err := b.app.ReplayWebhook(context.Background(), project, seq, targetURL)
	if err != nil {
		return ReplayResult{}, err
	}
	return ReplayResult{Status: status}, nil
}

// Status reports build version + app state for the GUI header. It is best-effort
// about config (a missing config file is not an error here — falls back to
// defaults, same as the TUI).
//
// ConnectedProjects mirrors app.App.ConnectedProjects — the list the relay
// says this client subscribes to, set by the tunnel's OnConnect callback. It is nil when
// no tunnel is attached, so the GUI can render "watching: tunnel down".
func (b *Bindings) Status() StatusView {
	v := StatusView{Version: b.version, StoreOpen: b.app.Store() != nil}
	if cfg, err := b.app.Config(); err == nil {
		v.RelayURL = cfg.Relay.URL
		v.ForwardURL = cfg.Relay.ForwardURL
	}
	v.TunnelRunning = b.app.TunnelRunning()
	v.ConnectedProjects = b.app.ConnectedProjects()
	return v
}

// --- scripts -------------------------------------------------------------

// ListScripts returns every stored script (all triggers) for the editor
// sidebar, ordered by trigger then priority.
func (b *Bindings) ListScripts() ([]ScriptView, error) {
	rows, err := b.app.ScriptSummaries(context.Background())
	if err != nil {
		return nil, fmt.Errorf("list scripts: %w", err)
	}
	out := make([]ScriptView, 0, len(rows))
	for _, r := range rows {
		out = append(out, scriptView(r))
	}
	return out, nil
}

// GetScript returns one script by id (the editor loads the full body on
// selection). Wraps store.ErrNotFound when absent.
func (b *Bindings) GetScript(id int64) (ScriptView, error) {
	sc, err := b.app.ScriptByID(context.Background(), id)
	if err != nil {
		return ScriptView{}, fmt.Errorf("get script %d: %w", id, err)
	}
	return scriptView(*sc), nil
}

// ParseTransformFile validates a portable transform file and returns an
// unsaved editor draft. Parsing never writes to the database.
func (b *Bindings) ParseTransformFile(contents string) (TransformFileView, error) {
	def, err := app.DecodeTransformFile([]byte(contents))
	if err != nil {
		return TransformFileView{}, err
	}
	return TransformFileView{
		Name: def.Name, Trigger: def.Trigger, Body: def.Program,
		Priority: def.Priority, Enabled: def.Enabled,
	}, nil
}

// FormatTransformFile validates editor state and returns portable JSON. File
// creation remains in the frontend so this binding needs no filesystem access.
func (b *Bindings) FormatTransformFile(in ScriptInput) (string, error) {
	out, err := app.EncodeTransformFile(app.TransformDefinition{
		Name: in.Name, Trigger: in.Trigger, Program: in.Body,
		Priority: in.Priority, Enabled: in.Enabled,
	})
	if err != nil {
		return "", err
	}
	return string(out), nil
}

// SaveScript creates (ID == 0) or updates a script and returns its id. The
// frontend calls this from the editor's Save button.
func (b *Bindings) SaveScript(in ScriptInput) (int64, error) {
	row := store.ScriptRow{
		ID:       in.ID,
		Name:     in.Name,
		Trigger:  in.Trigger,
		Body:     in.Body,
		Priority: in.Priority,
		Enabled:  in.Enabled,
	}
	if in.ID == 0 {
		id, err := b.app.CreateScript(context.Background(), row)
		if err != nil {
			return 0, fmt.Errorf("create script: %w", err)
		}
		return id, nil
	}
	if err := b.app.UpdateScript(context.Background(), row); err != nil {
		return 0, fmt.Errorf("update script %d: %w", in.ID, err)
	}
	return in.ID, nil
}

// SetScriptEnabled toggles the enabled flag on one script (sidebar checkbox).
func (b *Bindings) SetScriptEnabled(id int64, enabled bool) error {
	if err := b.app.SetScriptEnabled(context.Background(), id, enabled); err != nil {
		return fmt.Errorf("set script %d enabled=%v: %w", id, enabled, err)
	}
	return nil
}

// DeleteScript removes a script by id.
func (b *Bindings) DeleteScript(id int64) error {
	if err := b.app.DeleteScript(context.Background(), id); err != nil {
		return fmt.Errorf("delete script %d: %w", id, err)
	}
	return nil
}

// TestScript runs a script body once against a sample exchange and returns the
// mutated result + logs. It never persists or touches live traffic. A script
// exception is returned in the view's Error field (not as a Go error) so the
// editor can render logs alongside the failure.
func (b *Bindings) TestScript(req ScriptTestRequest) (ScriptTestView, error) {
	out, err := b.app.TestScript(context.Background(), req.Body, app.ScriptTestInput{
		Method:  req.Method,
		URL:     req.URL,
		Headers: expandHeaders(req.Headers),
		Body:    req.ReqBody,
		Status:  req.Status,
	})
	if errors.Is(err, app.ErrScriptEngineUnavailable) {
		return ScriptTestView{}, err
	}
	v := ScriptTestView{
		Method:       out.Method,
		URL:          out.URL,
		ReqHeaders:   out.ReqHeaders,
		ReqBody:      out.ReqBody,
		Status:       out.Status,
		RespHeaders:  out.RespHeaders,
		RespBody:     out.RespBody,
		Logs:         out.Logs,
		Rejected:     out.Rejected,
		RejectReason: out.RejectReason,
	}
	if err != nil {
		v.Error = err.Error()
	}
	return v, nil
}

// --- converters ---------------------------------------------------------

func webhookSummary(rows []store.WebhookRow) []WebhookView {
	out := make([]WebhookView, 0, len(rows))
	for _, r := range rows {
		out = append(out, WebhookView{
			Project:    r.Project,
			Seq:        r.Seq,
			ReceivedAt: r.ReceivedAt.Format(time.RFC3339),
			SourceIP:   r.SourceIP,
			Method:     r.Method,
			Path:       r.Path,
			BodyLen:    len(r.Body),
		})
	}
	return out
}

func webhookDetail(w *store.WebhookRow) WebhookView {
	body := w.Body
	truncated := false
	if len(body) > webhookPreviewBytes {
		body = body[:webhookPreviewBytes]
		truncated = true
	}
	return WebhookView{
		Project:       w.Project,
		Seq:           w.Seq,
		ReceivedAt:    w.ReceivedAt.Format(time.RFC3339),
		SourceIP:      w.SourceIP,
		Method:        w.Method,
		Path:          w.Path,
		Headers:       parseHeaders(w.HeadersJSON),
		BodyBase64:    base64.StdEncoding.EncodeToString(body),
		BodyLen:       len(w.Body),
		BodyTruncated: truncated,
	}
}

// scriptView converts a stored script row into the JSON-friendly DTO the
// frontend renders. Timestamps use RFC3339 UTC for consistency with the other
// views; the body is passed through verbatim (the editor displays/saves it as
// text, not a structured object).
func scriptView(r store.ScriptRow) ScriptView {
	return ScriptView{
		ID:        r.ID,
		Name:      r.Name,
		Trigger:   r.Trigger,
		Body:      r.Body,
		Priority:  r.Priority,
		Enabled:   r.Enabled,
		CreatedAt: r.CreatedAt.Format(time.RFC3339),
		UpdatedAt: r.UpdatedAt.Format(time.RFC3339),
	}
}

func captureSummary(rows []store.TrafficCaptureSummaryRow) []CaptureView {
	out := make([]CaptureView, 0, len(rows))
	for _, r := range rows {
		out = append(out, CaptureView{
			ID:          r.ID,
			SessionID:   r.SessionID,
			At:          r.At.Format(time.RFC3339),
			Method:      r.Method,
			URL:         r.URL,
			Status:      r.Status,
			ReqBodyLen:  r.ReqBodyLen,
			RespBodyLen: r.RespBodyLen,
		})
	}
	return out
}

// captureDetail converts bounded body prefixes into a detail DTO. Bodies are
// encoded once so text and Base64 copies are not duplicated across the bridge.
func captureDetail(c *store.TrafficCapturePreviewRow) CaptureView {
	return CaptureView{
		ID:                c.ID,
		SessionID:         c.SessionID,
		At:                c.At.Format(time.RFC3339),
		Method:            c.Method,
		URL:               c.URL,
		Status:            c.Status,
		ReqHeaders:        parseHeaders(c.ReqHeadersJSON),
		ReqBodyBase64:     base64.StdEncoding.EncodeToString(c.ReqBody),
		ReqBodyLen:        c.ReqBodyLen,
		ReqBodyTruncated:  len(c.ReqBody) < c.ReqBodyLen,
		RespHeaders:       parseHeaders(c.RespHeadersJSON),
		RespBodyBase64:    base64.StdEncoding.EncodeToString(c.RespBody),
		RespBodyLen:       c.RespBodyLen,
		RespBodyTruncated: len(c.RespBody) < c.RespBodyLen,
	}
}

// expandHeaders converts the single-valued map the frontend sends into
// http.Header (canonicalized values). The editor emits at most one value per
// header name, so a missing slice entry is treated as a single-element header.
// Names are canonicalized via http.Header.Set so lookups by the standard form
// (e.g. "Content-Type") work regardless of how the user typed them in the UI.
func expandHeaders(in map[string]string) http.Header {
	h := http.Header{}
	for k, v := range in {
		h.Set(k, v)
	}
	return h
}

// parseHeaders decodes the JSON http.Header stored in the row. Returns an empty
// map on any parse failure (best-effort display).
func parseHeaders(jsonStr string) map[string][]string {
	h := map[string][]string{}
	if jsonStr == "" {
		return h
	}
	if err := json.Unmarshal([]byte(jsonStr), &h); err != nil {
		return map[string][]string{}
	}
	return h
}
