package tunnel

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/omnitunnel/omnitunnel/internal/config"
)

const maxLogsPerTunnel = 300

type managedTunnel struct {
	instance *TunnelInstance
	cancel   context.CancelFunc
	cmd      *exec.Cmd
}

// Manager orchestrates tunnel lifecycles, logs, and event subscriptions.
type Manager struct {
	cfg     *config.Config
	mu      sync.RWMutex
	tunnels map[string]*managedTunnel
	order   []string

	subMu       sync.Mutex
	subscribers map[chan Event]struct{}
}

// NewManager creates a new tunnel Manager.
func NewManager(cfg *config.Config) *Manager {
	return &Manager{
		cfg:         cfg,
		tunnels:     make(map[string]*managedTunnel),
		subscribers: make(map[chan Event]struct{}),
	}
}

// Config returns the underlying configuration.
func (m *Manager) Config() *config.Config {
	return m.cfg
}

// Subscribe registers a channel to receive live tunnel events.
func (m *Manager) Subscribe() chan Event {
	ch := make(chan Event, 64)
	m.subMu.Lock()
	m.subscribers[ch] = struct{}{}
	m.subMu.Unlock()
	return ch
}

// Unsubscribe removes a subscriber channel.
func (m *Manager) Unsubscribe(ch chan Event) {
	m.subMu.Lock()
	delete(m.subscribers, ch)
	close(ch)
	m.subMu.Unlock()
}

func (m *Manager) publish(ev Event) {
	m.subMu.Lock()
	defer m.subMu.Unlock()
	for ch := range m.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
}

// List returns snapshots of all tunnels in creation order (newest first).
func (m *Manager) List() []*TunnelInstance {
	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*TunnelInstance, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		if mt, ok := m.tunnels[m.order[i]]; ok {
			out = append(out, cloneInstance(mt.instance, false))
		}
	}
	return out
}

// Get returns a single tunnel snapshot including logs.
func (m *Manager) Get(id string) (*TunnelInstance, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	mt, ok := m.tunnels[id]
	if !ok {
		return nil, false
	}
	return cloneInstance(mt.instance, true), true
}

// Start validates diagnostics, launches the tunnel process, and streams output.
func (m *Manager) Start(req StartRequest) (*TunnelInstance, error) {
	if req.Provider == "" {
		req.Provider = ProviderID(m.cfg.DefaultProvider)
		if req.Provider == "" {
			req.Provider = ProviderCloudflared
		}
	}
	if req.Port <= 0 || req.Port > 65535 {
		return nil, fmt.Errorf("invalid port %d (must be 1-65535)", req.Port)
	}
	if req.Host == "" {
		req.Host = "localhost"
	}
	if req.Protocol == "" {
		req.Protocol = "http"
	}

	spec, ok := GetSpec(req.Provider)
	if !ok {
		return nil, fmt.Errorf("unsupported provider: %s", req.Provider)
	}

	// Run diagnostics before launching
	diag := CheckProvider(req.Provider, m.cfg)
	if !diag.Installed {
		return nil, &MissingRequirementError{
			Provider:    req.Provider,
			Missing:     diag.Missing,
			Suggestions: diag.Suggestions,
		}
	}
	if spec.Info.RequiresAuth && !diag.Authenticated && req.Token == "" {
		return nil, &MissingRequirementError{
			Provider:    req.Provider,
			Missing:     diag.Missing,
			Suggestions: diag.Suggestions,
		}
	}

	binName, args, extraEnv, err := spec.BuildArgs(req, m.cfg)
	if err != nil {
		return nil, err
	}

	binPath, found := ResolveBinary(binName, m.cfg)
	if !found {
		return nil, fmt.Errorf("binary %q not found", binName)
	}

	id := newID()
	name := req.Name
	if name == "" {
		name = fmt.Sprintf("%s:%d", req.Provider, req.Port)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cmd := exec.CommandContext(ctx, binPath, args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return nil, err
	}

	inst := &TunnelInstance{
		ID:        id,
		Name:      name,
		Provider:  req.Provider,
		LocalAddr: fmt.Sprintf("%s://%s:%d", req.Protocol, req.Host, req.Port),
		Protocol:  req.Protocol,
		Status:    StatusStarting,
		StartedAt: time.Now(),
		Command:   binName + " " + strings.Join(args, " "),
	}

	mt := &managedTunnel{
		instance: inst,
		cancel:   cancel,
		cmd:      cmd,
	}

	m.mu.Lock()
	m.tunnels[id] = mt
	m.order = append(m.order, id)
	m.mu.Unlock()

	if err := cmd.Start(); err != nil {
		cancel()
		m.setError(id, fmt.Sprintf("failed to start %s: %v", binName, err), nil)
		return nil, err
	}

	m.appendLog(id, "system", fmt.Sprintf("Started: %s", inst.Command))
	m.publish(Event{Type: "tunnel_update", TunnelID: id, Tunnel: cloneInstance(inst, false)})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		m.readStream(id, spec, "stdout", stdout)
	}()
	go func() {
		defer wg.Done()
		m.readStream(id, spec, "stderr", stderr)
	}()

	go func() {
		wg.Wait()
		waitErr := cmd.Wait()
		m.mu.Lock()
		cur, exists := m.tunnels[id]
		if exists {
			now := time.Now()
			cur.instance.StoppedAt = &now
			if cur.instance.Status != StatusStopped {
				if waitErr != nil && ctx.Err() == nil {
					cur.instance.Status = StatusError
					if cur.instance.Error == "" {
						cur.instance.Error = fmt.Sprintf("process exited: %v", waitErr)
					}
				} else {
					cur.instance.Status = StatusStopped
				}
			}
		}
		snap := cloneInstance(cur.instance, false)
		m.mu.Unlock()

		m.appendLog(id, "system", "Tunnel process exited.")
		if snap != nil {
			m.publish(Event{Type: "tunnel_update", TunnelID: id, Tunnel: snap})
		}
	}()

	return cloneInstance(inst, false), nil
}

// Stop terminates a running tunnel by ID.
func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	mt, ok := m.tunnels[id]
	if !ok {
		m.mu.Unlock()
		return fmt.Errorf("tunnel %q not found", id)
	}
	mt.instance.Status = StatusStopped
	now := time.Now()
	mt.instance.StoppedAt = &now
	cancel := mt.cancel
	snap := cloneInstance(mt.instance, false)
	m.mu.Unlock()

	cancel()
	m.appendLog(id, "system", "Tunnel stopped by user.")
	m.publish(Event{Type: "tunnel_update", TunnelID: id, Tunnel: snap})
	return nil
}

// Delete removes a stopped tunnel from the list (stopping it first if active).
func (m *Manager) Delete(id string) error {
	_ = m.Stop(id)
	m.mu.Lock()
	delete(m.tunnels, id)
	for i, oid := range m.order {
		if oid == id {
			m.order = append(m.order[:i], m.order[i+1:]...)
			break
		}
	}
	m.mu.Unlock()
	m.publish(Event{Type: "tunnel_removed", TunnelID: id})
	return nil
}

// StopAll terminates all active tunnels.
func (m *Manager) StopAll() {
	m.mu.RLock()
	ids := make([]string, 0, len(m.tunnels))
	for id, mt := range m.tunnels {
		if mt.instance.Status == StatusStarting || mt.instance.Status == StatusOnline {
			ids = append(ids, id)
		}
	}
	m.mu.RUnlock()

	for _, id := range ids {
		_ = m.Stop(id)
	}
}

func (m *Manager) readStream(id string, spec *ProviderSpec, stream string, r io.Reader) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		m.appendLog(id, stream, line)

		// Extract public URL if not yet captured
		if url := spec.ExtractURL(line); url != "" {
			m.mu.Lock()
			if mt, ok := m.tunnels[id]; ok {
				if mt.instance.PublicURL == "" || mt.instance.Status == StatusStarting {
					mt.instance.PublicURL = url
					mt.instance.Status = StatusOnline
					snap := cloneInstance(mt.instance, false)
					m.mu.Unlock()
					m.publish(Event{Type: "tunnel_update", TunnelID: id, Tunnel: snap})
					continue
				}
			}
			m.mu.Unlock()
		}

		// Check for known error hints
		for needle, hint := range spec.ErrHints {
			if strings.Contains(line, needle) {
				m.setError(id, hint, nil)
				break
			}
		}
	}
}

func (m *Manager) appendLog(id, stream, msg string) {
	entry := LogEntry{
		Timestamp: time.Now(),
		Stream:    stream,
		Message:   msg,
	}
	m.mu.Lock()
	if mt, ok := m.tunnels[id]; ok {
		mt.instance.Logs = append(mt.instance.Logs, entry)
		if len(mt.instance.Logs) > maxLogsPerTunnel {
			mt.instance.Logs = mt.instance.Logs[len(mt.instance.Logs)-maxLogsPerTunnel:]
		}
	}
	m.mu.Unlock()
	m.publish(Event{Type: "tunnel_log", TunnelID: id, Log: &entry})
}

func (m *Manager) setError(id, errMsg string, missing []string) {
	m.mu.Lock()
	mt, ok := m.tunnels[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	mt.instance.Status = StatusError
	mt.instance.Error = errMsg
	if len(missing) > 0 {
		mt.instance.Missing = missing
	}
	snap := cloneInstance(mt.instance, false)
	m.mu.Unlock()
	m.publish(Event{Type: "tunnel_update", TunnelID: id, Tunnel: snap})
}

func cloneInstance(src *TunnelInstance, includeLogs bool) *TunnelInstance {
	if src == nil {
		return nil
	}
	cp := *src
	if len(src.Missing) > 0 {
		cp.Missing = append([]string(nil), src.Missing...)
	}
	if includeLogs && len(src.Logs) > 0 {
		cp.Logs = append([]LogEntry(nil), src.Logs...)
	} else {
		cp.Logs = nil
	}
	return &cp
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// MissingRequirementError is returned when a provider cannot start due to missing binary or auth.
type MissingRequirementError struct {
	Provider    ProviderID
	Missing     []string
	Suggestions []string
}

func (e *MissingRequirementError) Error() string {
	return fmt.Sprintf("%s is missing requirements: %s", e.Provider, strings.Join(e.Missing, "; "))
}
