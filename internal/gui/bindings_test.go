package gui

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/plutack/wiretap/internal/app"
	"github.com/plutack/wiretap/internal/config"
	"github.com/plutack/wiretap/internal/scripting"
	"github.com/plutack/wiretap/internal/store"
)

// newBindings builds an App over a temp-dir config manager, opens its store,
// and returns the GUI binding layer + the underlying App (for direct seeding).
func newBindings(t *testing.T, opts ...app.Option) (*Bindings, *app.App) {
	t.Helper()
	base := t.TempDir()
	mgr := config.NewManager(config.WithBaseDir(base))
	opts = append(opts, app.WithTunnelFactory(func(app.TunnelConfig, *store.PCStore) app.TunnelRunner {
		t.Fatalf("tunnel factory should not be called (no creds in tests)")
		return nil
	}))
	a := app.New(mgr, opts...)
	if err := a.Open(context.Background()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return New(a, WithVersion("test")), a
}

func TestBindings_Status_StoreOpenNoTunnel(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	s := b.Status()
	if !s.StoreOpen {
		t.Error("StoreOpen = false, want true")
	}
	if s.TunnelRunning {
		t.Error("TunnelRunning = true, want false")
	}
	if s.Version != "test" {
		t.Errorf("Version = %q, want test", s.Version)
	}
	// Default config has an empty relay URL → omitted from JSON, and "" here.
	if s.RelayURL != "" {
		t.Errorf("RelayURL = %q, want empty", s.RelayURL)
	}
	// No tunnel is attached in tests (factory overridden to noop); connected
	// projects should be nil/empty so the GUI shows an idle/disconnected state
	// instead of stale data.
	if s.ConnectedProjects != nil {
		t.Errorf("ConnectedProjects = %v, want nil when no tunnel is attached", s.ConnectedProjects)
	}
}

func TestBindings_SendComposedRequest(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.Header.Get("X-Test") != "yes" {
			t.Errorf("request = %s headers=%v", r.Method, r.Header)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	t.Cleanup(upstream.Close)
	view, err := b.SendComposedRequest(ComposeRequestInput{
		Method: "PUT", URL: upstream.URL, Headers: map[string][]string{"X-Test": {"yes"}}, Body: `{}`,
	})
	if err != nil {
		t.Fatalf("SendComposedRequest: %v", err)
	}
	body, _ := base64.StdEncoding.DecodeString(view.BodyBase64)
	if view.Status != http.StatusAccepted || string(body) != `{"accepted":true}` || view.BodyLen != len(body) {
		t.Fatalf("view = %+v body=%q", view, body)
	}
}

// TestBindings_Status_ReflectsConnectedProjects exercises the test seam
// App.SetConnectedProjects: production wires it via the tunnel's OnConnect
// callback (see app.defaultTunnelFactory); tests inject the snapshot directly
// because the noop tunnel never fires OnConnect.
func TestBindings_Status_ReflectsConnectedProjects(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	a.SetConnectedProjects([]string{"nadbooks", "calculator"})
	s := b.Status()
	if len(s.ConnectedProjects) != 2 ||
		s.ConnectedProjects[0] != "nadbooks" || s.ConnectedProjects[1] != "calculator" {
		t.Errorf("ConnectedProjects = %v, want [nadbooks calculator]", s.ConnectedProjects)
	}
	// Clearing the snapshot mirrors OnDisconnect; Status should reflect nil.
	a.SetConnectedProjects(nil)
	if s2 := b.Status(); s2.ConnectedProjects != nil {
		t.Errorf("after clear, ConnectedProjects = %v, want nil", s2.ConnectedProjects)
	}
}

func TestBindings_Status_ReflectsConfig(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	mgr := config.NewManager(config.WithBaseDir(base))
	def := config.Default()
	def.Relay.URL = "wss://relay.example.com/tunnel"
	a := app.New(mgr, app.WithConfig(&def))
	if err := a.Open(context.Background()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	b := New(a, WithVersion("v1"))
	s := b.Status()
	if s.RelayURL != "wss://relay.example.com/tunnel" {
		t.Errorf("RelayURL = %q", s.RelayURL)
	}
	if s.TunnelRunning {
		// Tunnel disabled because credentials are missing → not running.
		if err := a.StartTunnel(context.Background()); err != nil {
			t.Fatalf("StartTunnel: %v", err)
		}
		// Credentials missing ⇒ factory not called ⇒ still not running.
		if b.Status().TunnelRunning {
			t.Error("TunnelRunning = true despite missing credentials")
		}
	}
}

func TestBindings_ListWebhooks_All(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	seedWebhook(t, a, "project-a", 1, "POST", "/hook", `{"a":"b"}`)
	seedWebhook(t, a, "project-b", 7, "GET", "/info", `{"k":"v"}`)
	seedWebhook(t, a, "project-a", 3, "PUT", "/hook/3", `{}`)

	got, err := b.ListWebhooks(WebhookQueryInput{})
	if err != nil {
		t.Fatalf("ListWebhooks: %v", err)
	}
	if len(got.Webhooks) != 3 || got.Total != 3 || got.HasMore {
		t.Fatalf("page = %d rows, total %d, hasMore %v; want 3/3/false",
			len(got.Webhooks), got.Total, got.HasMore)
	}
	// Summary shape: no body content, but BodyLen set; no headers map.
	var sawA, sawB bool
	for _, w := range got.Webhooks {
		if w.BodyBase64 != "" {
			t.Errorf("body leaked into summary for %s/%d", w.Project, w.Seq)
		}
		if w.BodyTruncated {
			t.Errorf("BodyTruncated set in summary for %s/%d", w.Project, w.Seq)
		}
		if w.Headers != nil {
			t.Errorf("headers leaked into summary for %s/%d", w.Project, w.Seq)
		}
		if w.Project == "project-a" && w.Seq == 3 && w.BodyLen == 2 && w.Method == "PUT" {
			sawA = true
		}
		if w.Project == "project-b" && w.Seq == 7 && w.BodyLen == 9 {
			sawB = true
		}
		if w.ReceivedAt == "" {
			t.Errorf("ReceivedAt empty for %s/%d", w.Project, w.Seq)
		}
	}
	if !sawA {
		t.Error("missing project-a/ seq 3 row")
	}
	if !sawB {
		t.Error("missing project-b/ seq 7 row")
	}
}

func TestBindings_ListWebhooks_FilteredByProject(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	seedWebhook(t, a, "project-a", 1, "POST", "/hook", `x`)
	seedWebhook(t, a, "project-b", 2, "POST", "/hook", `y`)
	got, err := b.ListWebhooks(WebhookQueryInput{Project: "project-a"})
	if err != nil {
		t.Fatalf("ListWebhooks: %v", err)
	}
	if len(got.Webhooks) != 1 || got.Webhooks[0].Project != "project-a" {
		t.Errorf("got = %+v", got.Webhooks)
	}
}

func TestBindings_GetWebhook_DetailIncludesBodyAndHeaders(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	seedWebhook(t, a, "project-a", 1, "POST", "/hook", `{"hello":"world"}`)

	// Set headers directly on the stored row for the detail assertion.
	got, err := b.GetWebhook("project-a", 1)
	if err != nil {
		t.Fatalf("GetWebhook: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(got.BodyBase64)
	if err != nil {
		t.Fatalf("BodyBase64 is not valid base64: %v", err)
	}
	if string(decoded) != `{"hello":"world"}` {
		t.Errorf("body = %q, want %q", decoded, `{"hello":"world"}`)
	}
	if got.BodyTruncated {
		t.Error("BodyTruncated = true for a small body")
	}
	if got.BodyLen != len(`{"hello":"world"}`) {
		t.Errorf("BodyLen = %d", got.BodyLen)
	}
	if got.Method != "POST" || got.Path != "/hook" {
		t.Errorf("method/path = %s %s", got.Method, got.Path)
	}
	if got.Project != "project-a" || got.Seq != 1 {
		t.Errorf("project/seq = %s %d", got.Project, got.Seq)
	}
}

// TestBindings_GetWebhook_BoundsLargeBody confirms a large payload is sent as a
// bounded base64 prefix — never the whole body — and that GetWebhookBody can
// still return the complete body on demand. Regression guard for the detail
// pane freeze: an unbounded body renders one enormous text node.
func TestBindings_GetWebhook_BoundsLargeBody(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	large := bytes.Repeat([]byte("A"), webhookPreviewBytes+4096)
	seedWebhook(t, a, "project-a", 2, "POST", "/big", string(large))

	got, err := b.GetWebhook("project-a", 2)
	if err != nil {
		t.Fatalf("GetWebhook: %v", err)
	}
	if !got.BodyTruncated {
		t.Error("BodyTruncated = false, want true for a body over the preview cap")
	}
	if got.BodyLen != len(large) {
		t.Errorf("BodyLen = %d, want %d", got.BodyLen, len(large))
	}
	prefix, err := base64.StdEncoding.DecodeString(got.BodyBase64)
	if err != nil {
		t.Fatalf("BodyBase64 is not valid base64: %v", err)
	}
	if len(prefix) != webhookPreviewBytes {
		t.Errorf("preview length = %d, want %d", len(prefix), webhookPreviewBytes)
	}

	// The full body is still reachable through the explicit, unbounded fetch.
	full, err := b.GetWebhookBody("project-a", 2, 0)
	if err != nil {
		t.Fatalf("GetWebhookBody: %v", err)
	}
	if full.Truncated {
		t.Error("unbounded fetch reported Truncated = true")
	}
	whole, err := base64.StdEncoding.DecodeString(full.BodyBase64)
	if err != nil {
		t.Fatalf("full BodyBase64 is not valid base64: %v", err)
	}
	if len(whole) != len(large) {
		t.Errorf("full body length = %d, want %d", len(whole), len(large))
	}

	// A bounded fetch reports truncation relative to the stored length.
	bounded, err := b.GetWebhookBody("project-a", 2, 1024)
	if err != nil {
		t.Fatalf("GetWebhookBody(bounded): %v", err)
	}
	if !bounded.Truncated || bounded.BodyLen != len(large) {
		t.Errorf("bounded fetch = truncated:%v len:%d", bounded.Truncated, bounded.BodyLen)
	}
	if n := len(bounded.BodyBase64); n != base64.StdEncoding.EncodedLen(1024) {
		t.Errorf("bounded prefix base64 length = %d, want %d", n, base64.StdEncoding.EncodedLen(1024))
	}
}

func TestBindings_GetWebhook_MissingRow(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	_, err := b.GetWebhook("nope", 99)
	if err == nil {
		t.Fatal("expected error for missing webhook, got nil")
	}
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want wrap of ErrNotFound", err)
	}
}

func TestBindings_ListCaptures(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	ctx := context.Background()
	if _, err := a.InsertTrafficCapture(ctx, store.TrafficCaptureRow{
		Method: "GET", URL: "https://api.example.com/users",
		ReqBody: []byte(`q=1`), Status: 200, RespBody: []byte(`["u"]`),
	}); err != nil {
		t.Fatalf("InsertTrafficCapture: %v", err)
	}
	if _, err := a.InsertTrafficCapture(ctx, store.TrafficCaptureRow{
		Method: "POST", URL: "https://api.example.com/users",
		ReqBody: []byte(`{}`), Status: 201,
	}); err != nil {
		t.Fatalf("InsertTrafficCapture: %v", err)
	}
	got, err := b.ListCaptures(CaptureQueryInput{})
	if err != nil {
		t.Fatalf("ListCaptures: %v", err)
	}
	if len(got.Captures) != 2 || got.Total != 2 || got.HasMore {
		t.Fatalf("page = %d rows, total %d, hasMore %v; want 2/2/false",
			len(got.Captures), got.Total, got.HasMore)
	}
	// Summary: no bodies, but lengths set; newest-first (id DESC).
	first := got.Captures[0]
	if first.ReqBodyBase64 != "" || first.RespBodyBase64 != "" {
		t.Errorf("body leaked into summary: %+v", first)
	}
	// Newest (id DESC) is the POST with body `{}` (len 2) and no response body.
	if first.ReqBodyLen != 2 || first.RespBodyLen != 0 {
		t.Errorf("body lengths = %d/%d, want 2/0", first.ReqBodyLen, first.RespBodyLen)
	}
	if first.Method != "POST" || first.Status != 201 {
		t.Errorf("first capture = %+v, want POST 201 (newest)", first)
	}
	if first.At == "" {
		t.Error("At empty")
	}
	// The older capture (GET) is second and carries the response body.
	second := got.Captures[1]
	if second.Method != "GET" || second.Status != 200 ||
		second.ReqBodyLen != 3 || second.RespBodyLen != 5 {
		t.Errorf("second capture = %+v, want GET 200 with 3/5 body lengths", second)
	}
}

func TestBindings_GetCapturePreservesBinaryBodies(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	binary := []byte{0x89, 0x50, 0x4e, 0x47, 0x00, 0xff}
	if _, err := a.InsertTrafficCapture(context.Background(), store.TrafficCaptureRow{
		Method: "GET", URL: "https://cdn.example/image.png", Status: 200,
		RespHeadersJSON: `{"Content-Type":["image/png"]}`, RespBody: binary,
	}); err != nil {
		t.Fatalf("InsertTrafficCapture: %v", err)
	}
	got, err := b.GetCapture(1)
	if err != nil {
		t.Fatalf("GetCapture: %v", err)
	}
	if got.RespBodyBase64 != base64.StdEncoding.EncodeToString(binary) {
		t.Errorf("RespBodyBase64 = %q, want exact binary encoding", got.RespBodyBase64)
	}
	if got.RespBodyLen != len(binary) {
		t.Errorf("RespBodyLen = %d, want %d", got.RespBodyLen, len(binary))
	}
}

func TestBindings_GetCaptureBoundsPreviewAndLoadsFullBodyOnDemand(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	body := bytes.Repeat([]byte("0123456789abcdef"), bodyPreviewLimit/16+128)
	if _, err := a.InsertTrafficCapture(context.Background(), store.TrafficCaptureRow{
		Method: "GET", URL: "https://api.example/large.json", Status: 200,
		RespHeadersJSON: `{"Content-Type":["application/json"]}`, RespBody: body,
	}); err != nil {
		t.Fatalf("InsertTrafficCapture: %v", err)
	}

	preview, err := b.GetCapture(1)
	if err != nil {
		t.Fatalf("GetCapture: %v", err)
	}
	decoded, err := base64.StdEncoding.DecodeString(preview.RespBodyBase64)
	if err != nil {
		t.Fatalf("decode preview: %v", err)
	}
	if len(decoded) != bodyPreviewLimit {
		t.Fatalf("preview len = %d, want %d", len(decoded), bodyPreviewLimit)
	}
	if !preview.RespBodyTruncated || preview.RespBodyLen != len(body) {
		t.Fatalf("preview metadata = truncated:%v len:%d, want true/%d", preview.RespBodyTruncated, preview.RespBodyLen, len(body))
	}
	more, err := b.GetCaptureBody(1, "response", bodyPreviewLimit+512)
	if err != nil {
		t.Fatalf("GetCaptureBody bounded: %v", err)
	}
	moreBytes, _ := base64.StdEncoding.DecodeString(more.BodyBase64)
	if len(moreBytes) != bodyPreviewLimit+512 || !more.Truncated {
		t.Fatalf("bounded body = %d bytes, truncated:%v", len(moreBytes), more.Truncated)
	}

	full, err := b.GetCaptureBody(1, "response", 0)
	if err != nil {
		t.Fatalf("GetCaptureBody full: %v", err)
	}
	fullBytes, _ := base64.StdEncoding.DecodeString(full.BodyBase64)
	if !bytes.Equal(fullBytes, body) || full.Truncated || full.BodyLen != len(body) {
		t.Fatalf("full body mismatch: len=%d truncated=%v total=%d", len(fullBytes), full.Truncated, full.BodyLen)
	}
}

func TestBindings_ReplayCapturedFormFromComposer(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	const contentType = "application/x-www-form-urlencoded; charset=UTF-8"
	body := "tag=one+two&empty=&tag=%2b%26%3D&utf8=%E2%9C%93&padding=" + strings.Repeat("a", bodyPreviewLimit)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != contentType {
			t.Errorf("upstream method = %s, Content-Type = %q", r.Method, r.Header.Get("Content-Type"))
		}
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != body {
			t.Errorf("upstream form differs: got %d bytes, want %d, err %v", len(got), len(body), err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(upstream.Close)
	id, err := a.InsertTrafficCapture(context.Background(), store.TrafficCaptureRow{
		Method: http.MethodPost, URL: upstream.URL, Status: 204,
		ReqHeadersJSON: `{"Content-Type":["` + contentType + `"]}`, ReqBody: []byte(body),
	})
	if err != nil {
		t.Fatal(err)
	}
	capture, err := b.GetCapture(id)
	if err != nil || !capture.ReqBodyTruncated {
		t.Fatalf("expected a bounded request preview: truncated=%v, err=%v", capture.ReqBodyTruncated, err)
	}
	full, err := b.GetCaptureBody(id, "request", 0)
	if err != nil || full.Truncated {
		t.Fatalf("expected the full request: truncated=%v, err=%v", full.Truncated, err)
	}
	decoded, err := base64.StdEncoding.DecodeString(full.BodyBase64)
	if err != nil {
		t.Fatal(err)
	}
	response, err := b.SendComposedRequest(ComposeRequestInput{
		Method: capture.Method, URL: capture.URL, Headers: capture.ReqHeaders, Body: string(decoded),
	})
	if err != nil || response.Status != http.StatusNoContent {
		t.Fatalf("replay: status=%d, err=%v", response.Status, err)
	}
}

func TestBindings_SaveBodyFilePreservesBytes(t *testing.T) {
	t.Parallel()
	body := []byte{0, 0xff, 0x80, '\r', '\n'}
	calls := 0
	b, _ := newBindings(t)
	WithBodyFileSaver(func(name string, got []byte) error {
		calls++
		if name != "wiretap-body.bin" || !bytes.Equal(got, body) {
			t.Errorf("save received filename=%q bytes=%v", name, got)
		}
		return nil
	})(b)
	if err := b.SaveBodyFile("invalid!"); err == nil || calls != 0 {
		t.Fatalf("invalid encoding: err=%v, save calls=%d", err, calls)
	}
	if err := b.SaveBodyFile(base64.StdEncoding.EncodeToString(body)); err != nil || calls != 1 {
		t.Fatalf("save: err=%v, save calls=%d", err, calls)
	}
}

func TestBindings_ReplayCapturedMultipartBytes(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t, app.WithScriptEngine(scripting.New(), nil))
	const contentType = "multipart/form-data; boundary=wiretap-test"
	body := "--wiretap-test\r\nContent-Disposition: form-data; name=\"tag\"\r\n\r\nfirst\r\n" +
		"--wiretap-test\r\nContent-Disposition: form-data; name=\"upload\"; filename=\"test.bin\"\r\n\r\n\x00\xff\x80\r\n" +
		"--wiretap-test\r\nContent-Disposition: form-data; name=\"tag\"\r\n\r\nsecond\r\n--wiretap-test--\r\n"
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || string(got) != body || r.Header.Get("Content-Type") != contentType {
			t.Errorf("multipart changed: body=%q, Content-Type=%q, err=%v", got, r.Header.Get("Content-Type"), err)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(upstream.Close)
	id, err := a.InsertTrafficCapture(context.Background(), store.TrafficCaptureRow{
		Method: http.MethodPost, URL: upstream.URL, Status: 204,
		ReqHeadersJSON: `{"Content-Type":["` + contentType + `"]}`, ReqBody: []byte(body),
	})
	if err != nil {
		t.Fatal(err)
	}
	capture, err := b.GetCapture(id)
	if err != nil {
		t.Fatal(err)
	}
	full, err := b.GetCaptureBody(id, "request", 0)
	if err != nil || full.Truncated {
		t.Fatalf("load full body: %+v, %v", full, err)
	}
	in := ComposeRequestInput{
		Method: capture.Method, URL: capture.URL, Headers: capture.ReqHeaders,
		Body: "lossy text preview", BodyBase64: full.BodyBase64,
	}
	response, err := b.SendComposedRequest(in)
	if err != nil || response.Status != http.StatusNoContent {
		t.Fatalf("replay: status=%d, err=%v", response.Status, err)
	}
	if _, err := b.SaveScript(ScriptInput{
		Name: "replay fixture", Trigger: string(scripting.OnReplay), Enabled: true,
		Body: `request.body += "changed";`,
	}); err != nil {
		t.Fatal(err)
	}
	in.ApplyTransforms = true
	if _, err := b.SendComposedRequest(in); err == nil || !strings.Contains(err.Error(), "require a UTF-8 text body") {
		t.Fatalf("expected a clear error for a binary body with enabled transforms, got %v", err)
	}
}

func TestBindings_GetCaptureBodyRejectsInvalidPart(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	if _, err := b.GetCaptureBody(1, "headers", 100); err == nil {
		t.Fatal("GetCaptureBody accepted invalid part")
	}
}

func TestBindings_ReplayWebhook_RepostsToTarget(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	seedWebhook(t, a, "project-a", 1, "POST", "/hook", `{"hello":"world"}`)

	var gotMethod, gotCT, gotBody string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotCT = r.Header.Get("Content-Type")
		buf := make([]byte, 64)
		n, _ := r.Body.Read(buf)
		gotBody = string(buf[:n])
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(upstream.Close)

	a.Store() // ensure open (Open done in helper)
	res, err := b.ReplayWebhook("project-a", 1, upstream.URL+"/echo")
	if err != nil {
		t.Fatalf("ReplayWebhook: %v", err)
	}
	if res.Status != http.StatusAccepted {
		t.Errorf("status = %d, want 202", res.Status)
	}
	if gotMethod != "POST" {
		t.Errorf("upstream method = %q", gotMethod)
	}
	if gotBody != `{"hello":"world"}` {
		t.Errorf("upstream body = %q", gotBody)
	}
	if gotCT != "" {
		// no headers were stored in seedWebhook → none forwarded.
		t.Errorf("forwarded Content-Type = %q, want empty (none stored)", gotCT)
	}
}

func TestBindings_ReplayWebhook_EmptyTargetRejected(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	seedWebhook(t, a, "p", 1, "POST", "/", "x")
	if _, err := b.ReplayWebhook("p", 1, ""); err == nil {
		t.Fatal("expected error for empty target URL")
	}
}

func TestBindings_ReplayWebhook_MissingRow(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	_, err := b.ReplayWebhook("nope", 9, "http://127.0.0.1:1")
	if err == nil {
		t.Fatal("expected error for missing webhook on replay")
	}
	if !errors.Is(err, store.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

// newBindingsWithEngine mirrors newBindings but installs a real scripting
// engine, so TestScript can evaluate JS. Used by the script test-run tests.
func newBindingsWithEngine(t *testing.T) (*Bindings, *app.App) {
	t.Helper()
	base := t.TempDir()
	mgr := config.NewManager(config.WithBaseDir(base))
	a := app.New(mgr,
		app.WithTunnelFactory(func(app.TunnelConfig, *store.PCStore) app.TunnelRunner {
			t.Fatalf("tunnel factory should not be called (no creds in tests)")
			return nil
		}),
		app.WithScriptEngine(scripting.New(), nil),
	)
	if err := a.Open(context.Background()); err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = a.Close() })
	return New(a, WithVersion("test")), a
}

func TestBindings_Scripts_SaveListGetDelete(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)

	// Create via SaveScript (ID == 0).
	id, err := b.SaveScript(ScriptInput{
		Name: "sig", Trigger: string(scripting.OnRequest),
		Body: `request.headers["X-Sig"] = "abc";`, Priority: 5, Enabled: true,
	})
	if err != nil {
		t.Fatalf("SaveScript (create): %v", err)
	}
	if id == 0 {
		t.Fatal("SaveScript returned id 0 for a new script")
	}

	// List reflects the single row.
	list, err := b.ListScripts()
	if err != nil {
		t.Fatalf("ListScripts: %v", err)
	}
	if len(list) != 1 || list[0].Name != "sig" || !list[0].Enabled || list[0].Priority != 5 {
		t.Errorf("ListScripts = %+v", list)
	}
	if list[0].Body != "" {
		t.Errorf("ListScripts body = %q, want omitted metadata-only body", list[0].Body)
	}

	// Get by id returns the full body.
	got, err := b.GetScript(id)
	if err != nil {
		t.Fatalf("GetScript: %v", err)
	}
	if got.Body != `request.headers["X-Sig"] = "abc";` {
		t.Errorf("GetScript body = %q", got.Body)
	}

	// Update via SaveScript (non-zero ID), then disable via SetScriptEnabled.
	if _, err := b.SaveScript(ScriptInput{
		ID: id, Name: "sig2", Trigger: string(scripting.OnResponse),
		Body: "response.status = 418;", Priority: 1, Enabled: true,
	}); err != nil {
		t.Fatalf("SaveScript (update): %v", err)
	}
	if err := b.SetScriptEnabled(id, false); err != nil {
		t.Fatalf("SetScriptEnabled: %v", err)
	}
	got, err = b.GetScript(id)
	if err != nil {
		t.Fatalf("GetScript after update: %v", err)
	}
	if got.Name != "sig2" || got.Trigger != string(scripting.OnResponse) ||
		got.Priority != 1 || got.Enabled {
		t.Errorf("GetScript after update = %+v", got)
	}

	// Delete removes the row; subsequent Get wraps ErrNotFound.
	if err := b.DeleteScript(id); err != nil {
		t.Fatalf("DeleteScript: %v", err)
	}
	if _, err := b.GetScript(id); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("GetScript after delete err = %v, want ErrNotFound", err)
	}
}

func TestBindings_TransformFileRoundTripCreatesUnsavedDraft(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	encoded, err := b.FormatTransformFile(ScriptInput{
		ID: 91, Name: "portable signer", Trigger: string(scripting.OnCompose),
		Body: `request.url += "/hook";`, Priority: 3, Enabled: true,
	})
	if err != nil {
		t.Fatalf("FormatTransformFile: %v", err)
	}
	if strings.Contains(encoded, `"id"`) || !strings.Contains(encoded, `"format": "wiretap-transform"`) {
		t.Fatalf("encoded = %s", encoded)
	}
	draft, err := b.ParseTransformFile(encoded)
	if err != nil {
		t.Fatalf("ParseTransformFile: %v", err)
	}
	if draft.Name != "portable signer" || draft.Trigger != string(scripting.OnCompose) ||
		draft.Body != `request.url += "/hook";` || draft.Priority != 3 || !draft.Enabled {
		t.Fatalf("draft = %+v", draft)
	}
	list, err := b.ListScripts()
	if err != nil {
		t.Fatalf("ListScripts: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("import persisted %d scripts before review", len(list))
	}
}

func TestBindings_ParseTransformFileRejectsInvalidDocument(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	if _, err := b.ParseTransformFile(`{"format":"wiretap-transform","version":1,"name":"bad","trigger":"unknown","program":""}`); err == nil {
		t.Fatal("ParseTransformFile with invalid trigger: want error")
	}
}

func TestBindings_ComposeRecipes_ListAndApply(t *testing.T) {
	t.Parallel()
	b, _ := newBindingsWithEngine(t)
	id, err := b.SaveScript(ScriptInput{
		Name: "log adapter", Trigger: string(scripting.OnCompose), Enabled: true,
		Body: `
			const source = json.parse(request.body);
			request.method = "PATCH";
			request.url = request.url + "/hook";
			request.headers["X-Event"] = source.id;
			request.body = json.stringify(source.payload);
		`,
	})
	if err != nil {
		t.Fatalf("SaveScript: %v", err)
	}
	recipes, err := b.ListComposeRecipes()
	if err != nil {
		t.Fatalf("ListComposeRecipes: %v", err)
	}
	if len(recipes) != 1 || recipes[0].Name != "log adapter" {
		t.Fatalf("recipes = %+v", recipes)
	}
	draft, err := b.ApplyComposeRecipe(ComposeRecipeInput{
		RecipeID: fmt.Sprintf("script:%d", id), BaseURL: "http://localhost:1700",
		Source: `{"id":"evt-9","payload":{"ok":true}}`,
	})
	if err != nil {
		t.Fatalf("ApplyComposeRecipe: %v", err)
	}
	if draft.Method != "PATCH" || draft.URL != "http://localhost:1700/hook" || draft.ApplyTransforms {
		t.Errorf("draft = %+v", draft)
	}
	if http.Header(draft.Headers).Get("X-Event") != "evt-9" || draft.Body != `{"ok":true}` {
		t.Errorf("draft headers/body = %v %q", draft.Headers, draft.Body)
	}
}

func TestBindings_ListSessions_PaginatesWithTotal(t *testing.T) {
	t.Parallel()
	b, a := newBindings(t)
	ctx := context.Background()
	for i := range 5 {
		if _, err := a.Store().CreateInterceptSession(ctx, time.Unix(int64(i+1), 0), "bash", ":0"); err != nil {
			t.Fatalf("CreateInterceptSession %d: %v", i, err)
		}
	}

	first, err := b.ListSessions(0, 2)
	if err != nil {
		t.Fatalf("first page: %v", err)
	}
	if first.Total != 5 || !first.HasMore || len(first.Sessions) != 2 {
		t.Fatalf("first page = %+v", first)
	}
	second, err := b.ListSessions(first.Sessions[1].ID, 2)
	if err != nil {
		t.Fatalf("second page: %v", err)
	}
	if second.Total != 5 || !second.HasMore || len(second.Sessions) != 2 {
		t.Fatalf("second page = %+v", second)
	}
	last, err := b.ListSessions(second.Sessions[1].ID, 2)
	if err != nil {
		t.Fatalf("last page: %v", err)
	}
	if last.Total != 5 || last.HasMore || len(last.Sessions) != 1 {
		t.Fatalf("last page = %+v", last)
	}
}

func TestBindings_SaveScript_RejectsInvalidTrigger(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t)
	if _, err := b.SaveScript(ScriptInput{
		Name: "x", Trigger: "on_bogus", Body: "",
	}); err == nil {
		t.Error("SaveScript with bad trigger: want error, got nil")
	}
}

func TestBindings_TestScript_MutatesAndReturnsLogs(t *testing.T) {
	t.Parallel()
	b, _ := newBindingsWithEngine(t)
	out, err := b.TestScript(ScriptTestRequest{
		Body: `
			console.log("was " + request.method);
			request.method = "PUT";
			request.headers["X-New"] = "yes";
			request.body = request.body + "!";
		`,
		Method:  "POST",
		URL:     "https://api.test/hook",
		Headers: map[string]string{"X-Old": "1"},
		ReqBody: `{"n":1}`,
	})
	if err != nil {
		t.Fatalf("TestScript: %v", err)
	}
	if out.Error != "" {
		t.Errorf("Error = %q, want empty", out.Error)
	}
	if out.Method != "PUT" {
		t.Errorf("Method = %q, want PUT", out.Method)
	}
	if out.ReqBody != `{"n":1}!` {
		t.Errorf("ReqBody = %q", out.ReqBody)
	}
	// The mutated header is added by the script directly; treat the map as an
	// http.Header so the lookup is case-insensitive (canonical form).
	reqHeaders := http.Header(out.ReqHeaders)
	if reqHeaders.Get("X-New") != "yes" {
		t.Errorf("X-New = %q, want yes", reqHeaders.Get("X-New"))
	}
	if len(out.Logs) != 1 || out.Logs[0] != "was POST" {
		t.Errorf("Logs = %v", out.Logs)
	}
}

func TestBindings_TestScript_RejectReportsReason(t *testing.T) {
	t.Parallel()
	b, _ := newBindingsWithEngine(t)
	out, err := b.TestScript(ScriptTestRequest{
		Body: `reject("bad payload");`,
	})
	if err != nil {
		t.Fatalf("TestScript: %v", err)
	}
	if !out.Rejected || out.RejectReason != "bad payload" {
		t.Errorf("Rejected=%v reason=%q, want true/\"bad payload\"", out.Rejected, out.RejectReason)
	}
}

func TestBindings_TestScript_SyntaxErrorInErrorField(t *testing.T) {
	t.Parallel()
	b, _ := newBindingsWithEngine(t)
	out, err := b.TestScript(ScriptTestRequest{Body: `this is not js`})
	if err != nil {
		t.Fatalf("TestScript: %v (a syntax error is surfaced in the view, not as a Go error)", err)
	}
	if out.Error == "" {
		t.Errorf("Error field empty for syntax error: %+v", out)
	}
}

func TestBindings_TestScript_NoEngine(t *testing.T) {
	t.Parallel()
	b, _ := newBindings(t) // no engine
	_, err := b.TestScript(ScriptTestRequest{Body: "1"})
	if !errors.Is(err, app.ErrScriptEngineUnavailable) {
		t.Errorf("err = %v, want ErrScriptEngineUnavailable", err)
	}
}

func seedWebhook(t *testing.T, a *app.App, project string, seq int64, method, path, body string) {
	t.Helper()
	ctx := context.Background()
	_, err := a.Store().StoreWebhook(ctx, store.WebhookRow{
		Project:     project,
		Seq:         seq,
		Method:      method,
		Path:        path,
		HeadersJSON: "",
		Body:        []byte(body),
		ReceivedAt:  time.Unix(int64(seq)*100, 0).UTC(),
	}, time.Unix(int64(seq)*100+1, 0).UTC())
	if err != nil {
		t.Fatalf("seedWebhook %s/%d: %v", project, seq, err)
	}
}
