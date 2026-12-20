package gui

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/plutack/wiretap/internal/api"
	"github.com/plutack/wiretap/internal/app"
	"github.com/plutack/wiretap/internal/config"
)

// Settings bindings: the GUI edits config.yaml and performs relay registration
// without touching the CLI. Registration uses the admin token for one call;
// relay-server profiles are the separate, explicit path for remembering it.

// SettingsView is the full settings payload: current config values, resolved
// paths for display, and the relay registration state (credentials minus the
// secret token).
type SettingsView struct {
	ConfigPath     string   `json:"config_path"`
	RelayURL       string   `json:"relay_url"`
	ForwardURL     string   `json:"forward_url"`
	StorePath      string   `json:"store_path"`
	StoreDefault   string   `json:"store_default"`
	TUITheme       string   `json:"tui_theme"`
	NativeTitlebar string   `json:"native_titlebar"`
	MinimizeToTray bool     `json:"minimize_to_tray"`
	ProxyAddr      string   `json:"proxy_addr"`
	LocalAPIAddr   string   `json:"local_api_addr"`
	Shell          string   `json:"shell"`
	Registered     bool     `json:"registered"`
	ClientID       string   `json:"client_id,omitempty"`
	Projects       []string `json:"projects,omitempty"`
	CredsPath      string   `json:"creds_path"`
	TokenStorage   string   `json:"token_storage,omitempty"`
	TokenWarning   string   `json:"token_warning,omitempty"`
	TunnelRunning  bool     `json:"tunnel_running"`
}

// SettingsInput is the editable subset SaveSettings writes back. Empty
// strings are meaningful ("use the default"), so the whole form is sent
// every time rather than a patch.
type SettingsInput struct {
	RelayURL       string `json:"relay_url"`
	ForwardURL     string `json:"forward_url"`
	StorePath      string `json:"store_path"`
	TUITheme       string `json:"tui_theme"`
	NativeTitlebar string `json:"native_titlebar"`
	MinimizeToTray *bool  `json:"minimize_to_tray"`
	ProxyAddr      string `json:"proxy_addr"`
	LocalAPIAddr   string `json:"local_api_addr"`
	Shell          string `json:"shell"`
}

// RegisterInput is the relay registration form: the relay URL (HTTPS base or
// wss tunnel form — both accepted), the admin token (used once, not stored),
// the project paths to claim, and an optional display name.
type RegisterInput struct {
	RelayURL    string   `json:"relay_url"`
	AdminToken  string   `json:"admin_token"`
	Projects    []string `json:"projects"`
	DisplayName string   `json:"display_name"`
}

// RegisterView reports a successful registration: the assigned client id,
// initial project subscriptions, and the tunnel URL written to the config.
type RegisterView struct {
	ClientID  string   `json:"client_id"`
	Projects  []string `json:"projects"`
	TunnelURL string   `json:"tunnel_url"`
}

// ImportRelayClientFile installs a portable client handoff and reconnects only
// the background relay tunnel. force is required to replace another identity.
func (b *Bindings) ImportRelayClientFile(contents string, force bool) (SettingsView, error) {
	clientFile, err := config.ParseRelayClientFile([]byte(contents))
	if err != nil {
		return SettingsView{}, err
	}
	if err := b.app.ImportRelayClient(context.Background(), clientFile, force); err != nil {
		return SettingsView{}, fmt.Errorf("import relay client: %w", err)
	}
	return b.GetSettings()
}

// AddRelayProject claims a path for the currently registered desktop without
// issuing a new client id/token, then reconnects using the updated project set.
func (b *Bindings) AddRelayProject(project string) (SettingsView, error) {
	project = strings.Trim(strings.TrimSpace(project), "/")
	if project == "" {
		return SettingsView{}, errors.New("add project: project path is required")
	}
	client, creds, err := b.registeredRelayClient()
	if err != nil {
		return SettingsView{}, err
	}
	out, err := client.AddClientProject(context.Background(), project)
	if err != nil {
		return SettingsView{}, fmt.Errorf("add project: %w", err)
	}
	creds.Projects = out.Projects
	if err := b.app.SaveRelayCredentials(*creds); err != nil {
		return SettingsView{}, fmt.Errorf("project added on relay, but saving credentials failed: %w", err)
	}
	if err := b.app.RestartTunnel(context.Background()); err != nil {
		return SettingsView{}, fmt.Errorf("project added, but tunnel restart failed: %w", err)
	}
	return b.GetSettings()
}

// RemoveRelayProject unsubscribes the currently registered desktop. The
// project and relay-side history remain independent admin-managed resources.
func (b *Bindings) RemoveRelayProject(project string) (SettingsView, error) {
	project = strings.Trim(strings.TrimSpace(project), "/")
	if project == "" {
		return SettingsView{}, errors.New("remove project: project path is required")
	}
	client, creds, err := b.registeredRelayClient()
	if err != nil {
		return SettingsView{}, err
	}
	out, err := client.RemoveClientProject(context.Background(), project)
	if err != nil {
		return SettingsView{}, fmt.Errorf("remove project: %w", err)
	}
	creds.Projects = out.Projects
	if err := b.app.SaveRelayCredentials(*creds); err != nil {
		return SettingsView{}, fmt.Errorf("project removed on relay, but saving credentials failed: %w", err)
	}
	if err := b.app.RestartTunnel(context.Background()); err != nil {
		return SettingsView{}, fmt.Errorf("project removed, but tunnel restart failed: %w", err)
	}
	return b.GetSettings()
}

func (b *Bindings) registeredRelayClient() (*api.HTTPClient, *config.Credentials, error) {
	cfg, err := b.app.Config()
	if err != nil {
		return nil, nil, fmt.Errorf("load config: %w", err)
	}
	base := app.IngressBaseURL(cfg.Relay.URL)
	if base == "" {
		return nil, nil, errors.New("manage projects: register this desktop first")
	}
	creds, err := b.app.RelayCredentials()
	if err != nil || creds.ClientID == "" || creds.ClientToken == "" {
		return nil, nil, errors.New("manage projects: saved relay credentials are required; register this desktop first")
	}
	client, err := api.NewClient(base, api.WithClientAuth(creds.ClientID, creds.ClientToken))
	if err != nil {
		return nil, nil, fmt.Errorf("manage projects: %w", err)
	}
	return client, creds, nil
}

// GetSettings returns the current configuration + registration state for the
// settings screen. Missing config/credential files are not errors — the view
// simply reflects defaults / "not registered". The config is re-read from
// disk (not served from App's cache) so the form always shows what is
// actually configured, including edits made outside the GUI while it runs.
func (b *Bindings) GetSettings() (SettingsView, error) {
	cfg, err := b.app.ReloadConfig()
	if err != nil {
		return SettingsView{}, fmt.Errorf("load config: %w", err)
	}
	v := SettingsView{
		RelayURL:       cfg.Relay.URL,
		ForwardURL:     cfg.Relay.ForwardURL,
		StorePath:      cfg.Store.Path,
		TUITheme:       cfg.TUI.Theme,
		NativeTitlebar: cfg.GUI.NativeTitlebar,
		MinimizeToTray: cfg.GUI.MinimizeToTray,
		ProxyAddr:      cfg.Intercept.ProxyAddr,
		LocalAPIAddr:   cfg.Intercept.LocalAPIAddr,
		Shell:          cfg.Intercept.Shell,
		TunnelRunning:  b.app.TunnelRunning(),
	}
	if p, err := b.app.ConfigPath(); err == nil {
		v.ConfigPath = p
	}
	if p, err := b.app.CredsPath(); err == nil {
		v.CredsPath = p
	}
	if p, err := b.app.DefaultStorePath(); err == nil {
		v.StoreDefault = p
	}
	if creds, err := b.app.RelayCredentials(); err == nil && creds.ClientID != "" {
		v.Registered = true
		v.ClientID = creds.ClientID
		v.Projects = creds.Projects
		v.TokenStorage = creds.TokenStorage
		v.TokenWarning = creds.StorageWarning
	}
	return v, nil
}

// SaveSettings validates and persists the whole form to config.yaml, then
// restarts the relay tunnel when its endpoint changed. Interception settings
// apply to the next `wiretap intercept start`; a store path change takes
// effect after restart. The native titlebar callback applies immediately.
func (b *Bindings) SaveSettings(in SettingsInput) (SettingsView, error) {
	cur, err := b.app.Config()
	if err != nil {
		return SettingsView{}, fmt.Errorf("load config: %w", err)
	}

	relayURL, err := normalizeTunnelURL(in.RelayURL)
	if err != nil {
		return SettingsView{}, err
	}
	if err := validateHTTPURL("forward URL", in.ForwardURL); err != nil {
		return SettingsView{}, err
	}
	if err := validateAddr("proxy address", in.ProxyAddr); err != nil {
		return SettingsView{}, err
	}
	if err := validateAddr("local API address", in.LocalAPIAddr); err != nil {
		return SettingsView{}, err
	}
	if err := validateShell(in.Shell); err != nil {
		return SettingsView{}, err
	}
	if err := validateTitlebarMode(in.NativeTitlebar); err != nil {
		return SettingsView{}, err
	}

	cfg := *cur // copy; writers never mutate the shared snapshot
	cfg.Relay.URL = relayURL
	cfg.Relay.ForwardURL = strings.TrimSpace(in.ForwardURL)
	cfg.Store.Path = strings.TrimSpace(in.StorePath)
	cfg.TUI.Theme = strings.TrimSpace(in.TUITheme)
	cfg.GUI.NativeTitlebar = strings.TrimSpace(in.NativeTitlebar)
	if in.MinimizeToTray != nil {
		cfg.GUI.MinimizeToTray = *in.MinimizeToTray
	}
	cfg.Intercept.ProxyAddr = strings.TrimSpace(in.ProxyAddr)
	cfg.Intercept.LocalAPIAddr = strings.TrimSpace(in.LocalAPIAddr)
	cfg.Intercept.Shell = strings.TrimSpace(in.Shell)

	if err := b.app.SaveConfig(cfg); err != nil {
		return SettingsView{}, fmt.Errorf("save config: %w", err)
	}
	if cfg.GUI.NativeTitlebar != cur.GUI.NativeTitlebar && b.onTitlebarModeChange != nil {
		b.onTitlebarModeChange(cfg.GUI.NativeTitlebar)
	}
	if cfg.Relay.URL != cur.Relay.URL {
		if err := b.app.RestartTunnel(context.Background()); err != nil {
			return SettingsView{}, fmt.Errorf("config saved, but tunnel restart failed: %w", err)
		}
	}
	return b.GetSettings()
}

// RegisterRelay performs `wiretap relay register --save` from the GUI: it
// registers this PC with the relay's admin API, persists the returned
// credentials, points the config's tunnel endpoint at the relay, and
// (re)starts the tunnel.
func (b *Bindings) RegisterRelay(in RegisterInput) (RegisterView, error) {
	projects := make([]string, 0, len(in.Projects))
	for _, p := range in.Projects {
		if p = strings.TrimSpace(strings.Trim(strings.TrimSpace(p), "/")); p != "" {
			projects = append(projects, p)
		}
	}
	switch {
	case strings.TrimSpace(in.RelayURL) == "":
		return RegisterView{}, errors.New("register: relay URL is required")
	case strings.TrimSpace(in.AdminToken) == "":
		return RegisterView{}, errors.New("register: admin token is required")
	}

	tunnelURL, err := app.TunnelURLFromBase(in.RelayURL)
	if err != nil {
		return RegisterView{}, err
	}
	adminBase := app.IngressBaseURL(tunnelURL)
	if adminBase == "" {
		return RegisterView{}, fmt.Errorf("register: cannot derive admin URL from %q", in.RelayURL)
	}

	client, err := api.NewClient(adminBase, api.WithAdminToken(strings.TrimSpace(in.AdminToken)))
	if err != nil {
		return RegisterView{}, fmt.Errorf("register: %w", err)
	}
	resp, err := client.Register(context.Background(), api.RegisterRequest{
		AdminToken:  strings.TrimSpace(in.AdminToken),
		Projects:    projects,
		DisplayName: strings.TrimSpace(in.DisplayName),
	})
	if err != nil {
		return RegisterView{}, fmt.Errorf("register: %w", err)
	}

	if err := b.app.SaveRelayCredentials(config.Credentials{
		ClientID:    resp.ClientID,
		ClientToken: resp.ClientToken,
		Projects:    resp.Projects,
	}); err != nil {
		return RegisterView{}, fmt.Errorf("registered, but saving credentials failed: %w", err)
	}

	cur, err := b.app.Config()
	if err != nil {
		return RegisterView{}, fmt.Errorf("registered, but loading config failed: %w", err)
	}
	cfg := *cur
	cfg.Relay.URL = tunnelURL
	if err := b.app.SaveConfig(cfg); err != nil {
		return RegisterView{}, fmt.Errorf("registered, but saving config failed: %w", err)
	}
	if err := b.app.RestartTunnel(context.Background()); err != nil {
		return RegisterView{}, fmt.Errorf("registered, but tunnel restart failed: %w", err)
	}

	return RegisterView{ClientID: resp.ClientID, Projects: resp.Projects, TunnelURL: tunnelURL}, nil
}

// --- validation helpers ---------------------------------------------------

// normalizeTunnelURL accepts the relay endpoint in either form — empty
// (tunnel disabled), ws(s):// (stored verbatim), or http(s):// (converted to
// the wss tunnel form) — and rejects anything else.
func normalizeTunnelURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("settings: invalid relay URL %q", raw)
	}
	switch u.Scheme {
	case "ws", "wss":
		return raw, nil
	case "http", "https":
		return app.TunnelURLFromBase(raw)
	default:
		return "", fmt.Errorf("settings: relay URL must be ws(s):// or http(s)://, got %q", u.Scheme)
	}
}

// validateHTTPURL accepts an empty string or an absolute http(s) URL.
func validateHTTPURL(label, raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("settings: %s must be an http(s) URL, got %q", label, raw)
	}
	return nil
}

func validateAddr(label, addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return nil
	}
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("settings: %s must be host:port: %w", label, err)
	}
	return nil
}

// validateTitlebarMode accepts empty (unset — the runtime treats it as the
// "auto" default) or one of the three documented gui.native_titlebar modes.
func validateTitlebarMode(raw string) error {
	switch strings.TrimSpace(raw) {
	case "", "auto", "always", "never":
		return nil
	default:
		return fmt.Errorf("settings: unknown native titlebar mode %q (use auto, always, or never)", raw)
	}
}

func validateShell(shell string) error {
	switch strings.TrimSpace(shell) {
	case "", "bash", "fish", "powershell", "gitbash":
		return nil
	default:
		return fmt.Errorf("settings: unknown shell %q (use bash, fish, powershell, or gitbash)", shell)
	}
}
