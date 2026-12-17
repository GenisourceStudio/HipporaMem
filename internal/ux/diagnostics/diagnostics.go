// Package diagnostics validates Core runtime prerequisites without changing
// configuration, databases, files or network state (UX-004). Network probes are
// strictly opt-in: by default no outbound request is made.
package diagnostics

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"hippora/internal/adapters/sqlitecore"
	"hippora/internal/config"
	"hippora/internal/cutover"
	"hippora/internal/extensions"
	"hippora/internal/extensions/evidence"
	"hippora/internal/extensions/notes"
	"hippora/internal/extensions/versioning"
	"hippora/internal/httpapi"
)

const (
	StatusOK      = "ok"
	StatusWarn    = "warn"
	StatusFail    = "fail"
	StatusSkipped = "skipped"
)

// Options controls optional, non-default behaviour of the diagnostic pass.
type Options struct {
	// Network enables read-only HTTP GET probes of configured endpoints.
	Network bool
	// Timeout bounds each probe; zero means two seconds.
	Timeout time.Duration
}

// Check is one named prerequisite result. Detail never contains secrets.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// Report is the deterministic result of one diagnostic pass.
type Report struct {
	ConfigPath string  `json:"config_path"`
	Checks     []Check `json:"checks"`
	Warnings   int     `json:"warnings"`
	Failures   int     `json:"failures"`
	OK         bool    `json:"ok"`
}

// Run loads configuration and inspects it. A configuration load error is
// reported as a failed check rather than a process error so operators get a
// complete report even for a missing or malformed config file.
func Run(ctx context.Context, configPath string, opt Options) (Report, error) {
	cfg, loaded, err := config.Load(configPath)
	if err != nil {
		rep := Report{ConfigPath: configPath, Checks: []Check{{Name: "config_load", Status: StatusFail, Detail: err.Error()}}}
		rep.Failures = 1
		return rep, nil
	}
	return Inspect(ctx, cfg, loaded, opt), nil
}

// Inspect validates an already loaded configuration.
func Inspect(ctx context.Context, cfg config.Config, configPath string, opt Options) Report {
	r := Report{ConfigPath: configPath, Checks: []Check{}}
	add := func(name, status, detail string) {
		r.Checks = append(r.Checks, Check{Name: name, Status: status, Detail: detail})
	}

	if configPath == "" {
		add("config_source", StatusWarn, "no config file found; built-in defaults are in use")
	} else {
		add("config_source", StatusOK, "loaded "+configPath)
	}

	checkCoreDB(ctx, cfg, add)
	checkStorageIsolation(cfg, add)
	checkCredentialRegistry(cfg, add)
	checkGateway(ctx, cfg, opt, add)
	checkEmbedding(ctx, cfg, opt, add)
	checkCoreServer(cfg, add)
	checkExtensions(add)
	checkCutover(add)
	if opt.Network {
		add("network_probes", StatusOK, "endpoint probes enabled")
	} else {
		add("network_probes", StatusSkipped, "endpoint probes disabled; pass -network to probe gateway and Ollama")
	}

	for _, c := range r.Checks {
		switch c.Status {
		case StatusWarn:
			r.Warnings++
		case StatusFail:
			r.Failures++
		}
	}
	r.OK = r.Failures == 0
	return r
}

type addCheck func(name, status, detail string)

func checkCoreDB(ctx context.Context, cfg config.Config, add addCheck) {
	path := strings.TrimSpace(cfg.CoreServer.DBPath)
	if path == "" {
		add("core_database", StatusFail, "core_server.db_path is empty")
		return
	}
	if _, err := os.Stat(path); err != nil {
		add("core_database", StatusFail, fmt.Sprintf("Core database %q is not accessible: %v", path, err))
		return
	}
	info, err := sqlitecore.VerifyBackup(ctx, path)
	if err != nil {
		add("core_database", StatusFail, fmt.Sprintf("Core database is not a valid initialized Core store: %v", err))
		return
	}
	if info.Integrity != "ok" {
		add("core_database", StatusFail, fmt.Sprintf("Core database integrity check: %s", info.Integrity))
		return
	}
	add("core_database", StatusOK, fmt.Sprintf("schema_version=%d memories=%d integrity=ok", info.SchemaVersion, info.Memories))
}

func checkStorageIsolation(cfg config.Config, add addCheck) {
	core := strings.TrimSpace(cfg.CoreServer.DBPath)
	legacy := strings.TrimSpace(cfg.Storage.DBPath)
	if core == "" || legacy == "" {
		add("storage_isolation", StatusWarn, "one or both database paths are empty; isolation cannot be verified")
		return
	}
	if core == legacy {
		add("storage_isolation", StatusFail, "Core and legacy databases must not share a path")
		return
	}
	add("storage_isolation", StatusOK, "Core and legacy database paths are distinct")
}

func checkCredentialRegistry(cfg config.Config, add addCheck) {
	path := strings.TrimSpace(cfg.CoreServer.CredentialRegistryPath)
	if path == "" {
		if cfg.CoreServer.Enabled {
			add("credential_registry", StatusFail, "core_server.enabled requires credential_registry")
		} else {
			add("credential_registry", StatusSkipped, "no credential registry configured (Core server disabled)")
		}
		return
	}
	if _, err := httpapi.LoadFileAuthorizer(path); err != nil {
		add("credential_registry", StatusFail, fmt.Sprintf("registry validation failed: %v", err))
		return
	}
	add("credential_registry", StatusOK, "credential registry is private and well-formed")
}

func checkGateway(ctx context.Context, cfg config.Config, opt Options, add addCheck) {
	base := strings.TrimSpace(cfg.Gateway.BaseURL)
	if base == "" {
		add("gateway", StatusFail, "gateway.base_url is empty")
		return
	}
	if err := validateHTTPURL(base); err != nil {
		add("gateway", StatusFail, fmt.Sprintf("gateway.base_url: %v", err))
		return
	}
	if strings.TrimSpace(cfg.Gateway.Token) == "" {
		add("gateway_token", StatusWarn, "gateway token is empty (set HIPPORA_GATEWAY_TOKEN or config token)")
	} else {
		add("gateway_token", StatusOK, "gateway token is configured")
	}
	if strings.TrimSpace(cfg.Gateway.Model) == "" {
		add("gateway_model", StatusWarn, "gateway.model is empty")
	} else {
		add("gateway_model", StatusOK, "gateway.model is configured")
	}
	if !opt.Network {
		add("gateway_endpoint", StatusSkipped, "network probe disabled")
		return
	}
	status, err := probe(ctx, base, opt.Timeout)
	if err != nil {
		add("gateway_endpoint", StatusFail, fmt.Sprintf("gateway unreachable: %v", err))
		return
	}
	add("gateway_endpoint", StatusOK, fmt.Sprintf("gateway HTTP status %d", status))
}

func checkEmbedding(ctx context.Context, cfg config.Config, opt Options, add addCheck) {
	provider := strings.TrimSpace(cfg.Embedding.Provider)
	switch provider {
	case "lexvec":
		add("embedding", StatusOK, "lexvec local lexical provider requires no endpoint")
	case "ollama":
		if strings.TrimSpace(cfg.Embedding.BaseURL) == "" || strings.TrimSpace(cfg.Embedding.Model) == "" {
			add("embedding", StatusFail, "ollama provider requires base_url and model")
			return
		}
		if err := validateHTTPURL(cfg.Embedding.BaseURL); err != nil {
			add("embedding", StatusFail, fmt.Sprintf("embedding.base_url: %v", err))
			return
		}
		add("embedding", StatusOK, "ollama base_url and model are configured")
		if opt.Network {
			status, err := probe(ctx, cfg.Embedding.BaseURL, opt.Timeout)
			if err != nil {
				add("ollama_endpoint", StatusFail, fmt.Sprintf("Ollama unreachable: %v", err))
			} else {
				add("ollama_endpoint", StatusOK, fmt.Sprintf("Ollama HTTP status %d", status))
			}
		} else {
			add("ollama_endpoint", StatusSkipped, "network probe disabled")
		}
	default:
		add("embedding", StatusFail, fmt.Sprintf("unsupported embedding provider %q", provider))
	}
}

func checkCoreServer(cfg config.Config, add addCheck) {
	if !cfg.CoreServer.Enabled {
		add("core_server", StatusSkipped, "standalone Core HTTP/MCP server is disabled")
		return
	}
	if _, _, err := net.SplitHostPort(cfg.CoreServer.Addr); err != nil {
		add("core_server", StatusFail, fmt.Sprintf("core_server.addr: %v", err))
		return
	}
	add("core_server", StatusOK, "Core server address is valid")
}

type noopLifecycle struct{}

func (noopLifecycle) Initialize(context.Context) error { return nil }
func (noopLifecycle) Start(context.Context) error      { return nil }
func (noopLifecycle) Stop(context.Context) error       { return nil }

func checkExtensions(add addCheck) {
	// Registration validates contracts and dependency order. Lifecycle methods
	// are never invoked: diagnostics must not start or stop anything.
	registry, err := extensions.Register(
		evidence.Contract(noopLifecycle{}),
		notes.Contract(noopLifecycle{}),
		versioning.Contract(noopLifecycle{}),
	)
	if err != nil {
		add("extensions", StatusFail, fmt.Sprintf("extension registry invalid: %v", err))
		return
	}
	add("extensions", StatusOK, "enabled in dependency order: "+strings.Join(registry.Enabled(), ","))
}

func checkCutover(add addCheck) {
	gaps := cutover.Gaps()
	if len(gaps) == 0 {
		add("cutover", StatusOK, fmt.Sprintf("HTTP routes=%d MCP tools=%d; no gaps", len(cutover.HTTPRoutes), len(cutover.MCPTools)))
		return
	}
	add("cutover", StatusWarn, fmt.Sprintf("HTTP routes=%d MCP tools=%d; %d legacy gap(s)", len(cutover.HTTPRoutes), len(cutover.MCPTools), len(gaps)))
}

func validateHTTPURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("expected http(s) URL, got scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return fmt.Errorf("missing host")
	}
	return nil
}

func probe(ctx context.Context, endpoint string, timeout time.Duration) (int, error) {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}
