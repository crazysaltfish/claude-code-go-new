package agentapps

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	fastlearning "claude-code-go/apps/fast-learning"
	"claude-code-go/apps/relay"
	"claude-code-go/apps/studio"
	"claude-code-go/pkg/appagent"
)

type Manager struct {
	ctx      context.Context
	project  string
	registry string
	host     string
	webPort  string
	agent    appagent.Agent
	mu       sync.Mutex
	running  map[string]*instance
	closed   bool
}

type instance struct {
	server *http.Server
	port   string
	stop   context.CancelFunc
	done   <-chan struct{}
}

var errAppNotInstalled = fmt.Errorf("App is not installed: %w", fs.ErrNotExist)

var fastLearningManifest = func() Manifest {
	manifest, err := readManifest(strings.NewReader(fastlearning.ManifestJSON))
	if err != nil {
		panic(err)
	}
	return manifest
}()

type bundledApp struct {
	Manifest
	start func(string, appagent.Agent) http.Handler
}

var bundled = func() []bundledApp {
	apps := []bundledApp{{fastLearningManifest, fastlearning.New}}
	apps = append(apps, bundledApp{Manifest{SchemaVersion: 1, ID: "relay", Name: "Relay · Kafka 积压推演", Description: "定位消费瓶颈，模拟扩容与提速，AI 复核追平方案", Version: "1.0.0", Capabilities: []string{"agent"}}, relay.New})
	for _, editor := range studio.Editors {
		apps = append(apps, bundledApp{Manifest{SchemaVersion: 1, ID: editor.ID, Name: editor.Name, Description: editor.Description, Version: "1.0.0", Capabilities: []string{"agent"}}, editor.New})
	}
	return apps
}()

func lookupBundled(id string) (bundledApp, bool) {
	for _, app := range bundled {
		if app.ID == id {
			return app, true
		}
	}
	return bundledApp{}, false
}

func New(ctx context.Context, project, dataHome, webAddress string, agent appagent.Agent) *Manager {
	host, port, _ := net.SplitHostPort(webAddress)
	return &Manager{
		ctx: ctx, project: project, registry: registryPath(project, dataHome),
		host: host, webPort: port, agent: agent, running: make(map[string]*instance),
	}
}

func (m *Manager) List() ([]App, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	apps := []App{m.app(builtinManifest, true)}
	entries, err := os.ReadDir(m.registry)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	installed := make(map[string]bool)
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".zip") {
			continue
		}
		manifest, err := installedManifest(filepath.Join(m.registry, entry.Name()))
		if err != nil {
			return nil, fmt.Errorf("read installed App %s: %w", entry.Name(), err)
		}
		apps = append(apps, m.app(manifest, false))
		installed[manifest.ID] = true
	}
	for _, app := range bundled {
		if !installed[app.ID] {
			apps = append(apps, m.app(app.Manifest, true))
		}
	}
	return apps, nil
}

func installedManifest(path string) (Manifest, error) {
	pack, err := zip.OpenReader(path)
	if err != nil {
		return Manifest{}, err
	}
	defer pack.Close()
	manifest, err := readInstalledManifest(pack)
	if err == nil && (manifest.ID == devkitID || filepath.Base(path) != manifest.ID+".zip") {
		err = errors.New("installed package does not match its App ID")
	}
	return manifest, err
}

func (m *Manager) Details(id string) (App, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.details(id)
}

func (m *Manager) Stop(id string) (App, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	app, err := m.details(id)
	if err != nil {
		return App{}, err
	}
	m.stop(id)
	return m.app(app.Manifest, app.Builtin), nil
}

// details expects m.mu to be held.
func (m *Manager) details(id string) (App, error) {
	if !appID.MatchString(id) {
		return App{}, errAppNotInstalled
	}
	if id == devkitID {
		return m.app(builtinManifest, true), nil
	}
	manifest, err := installedManifest(filepath.Join(m.registry, id+".zip"))
	if errors.Is(err, fs.ErrNotExist) {
		if app, ok := lookupBundled(id); ok {
			return m.app(app.Manifest, true), nil
		}
		return App{}, errAppNotInstalled
	}
	if err != nil {
		return App{}, err
	}
	return m.app(manifest, false), nil
}

func (m *Manager) app(manifest Manifest, builtin bool) App {
	status := "stopped"
	if app := m.running[manifest.ID]; app != nil && app.alive() {
		status = "running"
	}
	return App{Manifest: manifest, Builtin: builtin, Status: status}
}

func (app *instance) alive() bool {
	select {
	case <-app.done:
		return false
	default:
		return true
	}
}

func (m *Manager) Launch(id, browserHost string) (string, error) {
	if !appID.MatchString(id) {
		return "", errAppNotInstalled
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.ctx.Err() != nil {
		return "", errors.New("App runtime is shutting down")
	}
	if app := m.running[id]; app != nil && app.alive() {
		return app.url(browserHost), nil
	}
	m.stop(id)

	listener, err := net.Listen("tcp", net.JoinHostPort(m.host, "0"))
	if err != nil {
		return "", err
	}
	_, port, _ := net.SplitHostPort(listener.Addr().String())
	app := &instance{port: port}
	var handler http.Handler
	switch id {
	case devkitID:
		handler = m.devkit()
	default:
		handler, app.stop, app.done, err = m.startProcess(id)
		if built, ok := lookupBundled(id); ok && errors.Is(err, errAppNotInstalled) {
			handler = built.start(m.appData(id), m.scopedAgent(built.Manifest))
			err = nil
		}
		if err != nil {
			listener.Close()
			return "", err
		}
	}

	app.server = &http.Server{
		Handler:           m.appGateway(port, handler),
		ReadHeaderTimeout: 5 * time.Second,
	}
	m.running[id] = app
	go func() { _ = app.server.Serve(listener) }()
	if app.done != nil {
		go func() {
			<-app.done
			_ = app.server.Close()
		}()
	}
	return app.url(browserHost), nil
}

// DataDir returns the same project-scoped directory used by bundled Apps.
func DataDir(project, home, id string) string {
	return dataDir(registryPath(project, home), id)
}
func dataDir(registry, id string) string {
	return filepath.Join(filepath.Dir(registry), "data", id)
}

func (m *Manager) appData(id string) string {
	return dataDir(m.registry, id)
}

func (app *instance) url(host string) string {
	return "http://" + net.JoinHostPort(host, app.port) + "/"
}

// stop expects m.mu to be held.
func (m *Manager) stop(id string) {
	app := m.running[id]
	if app == nil {
		return
	}
	delete(m.running, id)
	_ = app.server.Close()
	if app.stop != nil {
		app.stop()
		<-app.done
	}
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	for id := range m.running {
		m.stop(id)
	}
}

func (m *Manager) startProcess(id string) (http.Handler, context.CancelFunc, <-chan struct{}, error) {
	pack, err := zip.OpenReader(filepath.Join(m.registry, id+".zip"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil, errAppNotInstalled
	}
	if err != nil {
		return nil, nil, nil, err
	}
	defer pack.Close()
	manifest, err := readInstalledManifest(pack)
	if err != nil {
		return nil, nil, nil, err
	}
	if manifest.ID != id {
		return nil, nil, nil, errors.New("installed package does not match its App ID")
	}
	dir, err := os.MkdirTemp("", "ca-")
	if err != nil {
		return nil, nil, nil, err
	}
	socket := filepath.Join(dir, "s")
	binary := filepath.Join(dir, filepath.Base(serverFile()))
	dataDir := m.appData(id)
	if err = unpackServer(pack, binary); err == nil {
		err = os.MkdirAll(dataDir, 0700)
	}
	if err != nil {
		os.RemoveAll(dir)
		return nil, nil, nil, err
	}

	ctx, cancel := context.WithCancel(m.ctx)
	cmd := exec.CommandContext(ctx, binary)
	cmd.Dir = m.project
	cmd.Env = []string{
		"CLAUDE_APP_SOCKET=" + socket,
		"CLAUDE_APP_PROJECT=" + m.project,
		"CLAUDE_APP_DATA_DIR=" + dataDir,
	}
	var bridge *http.Server
	var activities *appagent.Bridge
	if manifest.hasAgent() && m.agent != nil {
		agentSocket := filepath.Join(dir, "a")
		activities = appagent.NewBridge(m.scopedAgent(manifest))
		bridge, err = m.listenAgent(ctx, agentSocket, activities.Handler())
		if err != nil {
			cancel()
			os.RemoveAll(dir)
			return nil, nil, nil, err
		}
		cmd.Env = append(cmd.Env, "CLAUDE_APP_AGENT_SOCKET="+agentSocket)
	}
	log, err := os.OpenFile(filepath.Join(dataDir, "server.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err == nil {
		cmd.Stdout, cmd.Stderr = log, log
		err = cmd.Start()
		log.Close()
	}
	if err != nil {
		cancel()
		if bridge != nil {
			_ = bridge.Close()
		}
		os.RemoveAll(dir)
		return nil, nil, nil, fmt.Errorf("start Go server: %w", err)
	}
	done := make(chan struct{})
	transport := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
		ResponseHeaderTimeout: 15 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	go func() {
		_ = cmd.Wait()
		if bridge != nil {
			_ = bridge.Close()
		}
		transport.CloseIdleConnections()
		os.RemoveAll(dir)
		close(done)
	}()
	if err := waitReady(ctx, done, transport); err != nil {
		cancel()
		<-done
		return nil, nil, nil, fmt.Errorf("%w (%v, log: %s)", err, cmd.ProcessState, filepath.Join(dataDir, "server.log"))
	}
	proxy := &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(&url.URL{Scheme: "http", Host: "app"})
			request.Out.Host = request.In.Host
		},
	}
	if activities != nil {
		return activities.Wrap(proxy), cancel, done, nil
	}
	return proxy, cancel, done, nil
}

// Bind the App identity at launch, never from a browser-supplied name.
func (m *Manager) scopedAgent(manifest Manifest) appagent.Agent {
	if factory, ok := m.agent.(interface {
		ForApp(string, string) appagent.Agent
	}); ok {
		return factory.ForApp(manifest.ID, manifest.Name)
	}
	return m.agent
}

func (m *Manager) listenAgent(ctx context.Context, path string, handler http.Handler) (*http.Server, error) {
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("listen for App Agent requests: %w", err)
	}
	server := &http.Server{
		Handler: handler, ReadHeaderTimeout: 5 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	go func() { _ = server.Serve(listener) }()
	return server, nil
}

func waitReady(ctx context.Context, done <-chan struct{}, transport http.RoundTripper) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	ticker := time.NewTicker(60 * time.Millisecond)
	defer ticker.Stop()
	for {
		probe, cancelProbe := context.WithTimeout(ctx, 500*time.Millisecond)
		request, _ := http.NewRequestWithContext(probe, http.MethodGet, "http://app/health", nil)
		response, err := transport.RoundTrip(request)
		if err == nil {
			response.Body.Close()
		}
		cancelProbe()
		if err == nil && response.StatusCode == http.StatusOK {
			return nil
		}
		select {
		case <-done:
			return errors.New("Go server exited before becoming ready")
		case <-ctx.Done():
			return fmt.Errorf("Go server did not pass GET /health: %w", ctx.Err())
		case <-ticker.C:
		}
	}
}

func (m *Manager) appGateway(port string, handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, requestPort, _ := net.SplitHostPort(r.Host)
		if requestPort != port || (host != "localhost" && host != "127.0.0.1" && host != "::1") {
			http.Error(w, "unexpected host", http.StatusForbidden)
			return
		}
		origin := "http://" + r.Host
		if source := r.Header.Get("Origin"); source != "" && source != origin {
			http.Error(w, "unexpected origin", http.StatusForbidden)
			return
		}
		switch r.Header.Get("Sec-Fetch-Site") {
		case "cross-site":
			http.Error(w, "cross-site request rejected", http.StatusForbidden)
			return
		case "same-site":
			// The parent can load the entry page. Other browser requests
			// must originate from this App's own origin.
			if r.Method != http.MethodGet || r.URL.Path != "/" || r.Header.Get("Sec-Fetch-Dest") != "iframe" {
				http.Error(w, "cross-origin request rejected", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Add("Content-Security-Policy", "frame-ancestors http://"+net.JoinHostPort(host, m.webPort))
		handler.ServeHTTP(w, r)
	})
}
