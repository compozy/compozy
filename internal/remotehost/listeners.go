package remotehost

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/compozy/compozy/internal/config"
)

const (
	headerTimeout = 5 * time.Second
	// A closed laptop or a new network can remove an address for a short time. Its listener stays open for this
	// period, because it works again when the address returns.
	absentAddressRetention = 10 * time.Minute
)

type listenAddress struct {
	kind    Listener
	address string
}

type listenerSet struct {
	mu      sync.Mutex
	entries map[listenAddress]*listenerRun
	closed  bool
}

type listenerRun struct {
	listener net.Listener
	server   *http.Server
	cancel   context.CancelFunc
	done     chan struct{}
	// absentSince is set while the computer does not have this address.
	absentSince time.Time
}

func (s *listenerSet) apply(
	ctx context.Context, logger *slog.Logger, desired []listenAddress, handler func(Listener) http.Handler,
	publish func([]string, string) error,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrNotLinked
	}
	next, created, err := stageListeners(ctx, desired, s.entries)
	if err != nil {
		return err
	}
	hosted, _ := firstBoundAddress(next, ListenerHosted)
	if err := publish(boundAddresses(next, ListenerDirect), hosted); err != nil {
		return errors.Join(err, closeStagedListeners(created))
	}
	for addr, run := range created {
		run.serve(ctx, logger, handler(addr.kind))
	}
	for addr, run := range s.entries {
		if _, keep := next[addr]; !keep {
			run.close()
		}
	}
	s.entries = next
	return nil
}

// refresh opens the missing addresses and closes the addresses that this computer no longer has. An address that
// cannot listen does not stop the others. It returns the error of each one, and the next refresh tries it again.
func (s *listenerSet) refresh(
	ctx context.Context, logger *slog.Logger, desired []listenAddress, now time.Time,
	handler func(Listener) http.Handler,
) map[listenAddress]error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	failed := make(map[listenAddress]error)
	var listen net.ListenConfig
	for _, address := range desired {
		if run := s.entries[address]; run != nil {
			run.absentSince = time.Time{}
			continue
		}
		socket, err := listen.Listen(ctx, "tcp", address.address)
		if err != nil {
			failed[address] = err
			continue
		}
		run := &listenerRun{listener: socket}
		run.serve(ctx, logger, handler(address.kind))
		s.entries[address] = run
	}
	for address, run := range s.entries {
		switch {
		case slices.Contains(desired, address):
		case run.absentSince.IsZero():
			run.absentSince = now
		case now.Sub(run.absentSince) >= absentAddressRetention:
			run.close()
			delete(s.entries, address)
		}
	}
	return failed
}

func (s *listenerSet) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for _, run := range s.entries {
		run.close()
	}
	clear(s.entries)
}

func (s *listenerSet) addresses(kind Listener) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return boundAddresses(s.entries, kind)
}

func firstBoundAddress(entries map[listenAddress]*listenerRun, kind Listener) (string, bool) {
	for addr, run := range entries {
		if addr.kind == kind {
			return run.listener.Addr().String(), true
		}
	}
	return "", false
}

func boundAddresses(entries map[listenAddress]*listenerRun, kind Listener) []string {
	addresses := make([]string, 0, len(entries))
	for addr, run := range entries {
		if addr.kind == kind && run.absentSince.IsZero() {
			addresses = append(addresses, run.listener.Addr().String())
		}
	}
	slices.Sort(addresses)
	return addresses
}

func (h *Host) listenerAddresses(cfg config.RemoteConfig) ([]listenAddress, error) {
	addresses := []listenAddress{{ListenerTunnel, cfg.Listener}}
	if cfg.CloudRoute.Enabled {
		addresses = append(addresses, listenAddress{ListenerHosted, cfg.HostedListener})
	}
	if !cfg.Direct.Enabled {
		return addresses, nil
	}
	direct := cfg.Direct.Addresses
	if len(direct) == 0 {
		interfaces, err := h.opts.InterfaceAddrs()
		if err != nil {
			return nil, err
		}
		for _, addr := range interfaces {
			if network, ok := addr.(*net.IPNet); ok {
				direct = append(direct, network.IP.String())
			}
		}
	}
	for _, input := range direct {
		if addr, ok := cfg.DirectAddress(input); ok {
			item := listenAddress{ListenerDirect, addr}
			if !slices.Contains(addresses, item) {
				addresses = append(addresses, item)
			}
		}
	}
	return addresses, nil
}

func stageListeners(
	ctx context.Context, desired []listenAddress, existing map[listenAddress]*listenerRun,
) (map[listenAddress]*listenerRun, map[listenAddress]*listenerRun, error) {
	next := make(map[listenAddress]*listenerRun, len(desired))
	created := make(map[listenAddress]*listenerRun)
	var config net.ListenConfig
	for _, address := range desired {
		if run := existing[address]; run != nil {
			run.absentSince = time.Time{}
			next[address] = run
			continue
		}
		socket, err := config.Listen(ctx, "tcp", address.address)
		if err != nil {
			return nil, nil, errors.Join(err, closeStagedListeners(created))
		}
		created[address] = &listenerRun{listener: socket}
	}
	maps.Copy(next, created)
	return next, created, nil
}

func closeStagedListeners(entries map[listenAddress]*listenerRun) error {
	var err error
	for _, run := range entries {
		err = errors.Join(err, run.listener.Close())
	}
	return err
}

func (r *listenerRun) serve(parent context.Context, logger *slog.Logger, handler http.Handler) {
	// #nosec G118 -- the listener owns cancel until close.
	ctx, cancel := context.WithCancel(parent)
	r.cancel = cancel
	r.done = make(chan struct{})
	r.server = &http.Server{
		Handler: handler, ReadHeaderTimeout: headerTimeout, IdleTimeout: 30 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx },
		ErrorLog:    slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	go func() {
		defer close(r.done)
		if err := r.server.Serve(r.listener); !errors.Is(err, http.ErrServerClosed) {
			logger.WarnContext(ctx, "Remote listener stopped", "error", err)
		}
	}()
}

func (r *listenerRun) close() {
	r.cancel()
	_ = r.server.Close()
	<-r.done
}

func directInterfaceAddrs() ([]net.Addr, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var addresses []net.Addr
	for _, network := range interfaces {
		if !directInterface(network) {
			continue
		}
		addrs, err := network.Addrs()
		if err != nil {
			return nil, err
		}
		addresses = append(addresses, addrs...)
	}
	return addresses, nil
}

// Explicit addresses bypass discovery. Do not exclude point-to-point VPN interfaces.
func directInterface(network net.Interface) bool {
	if network.Flags&net.FlagUp == 0 || network.Flags&net.FlagLoopback != 0 {
		return false
	}
	name := strings.ToLower(network.Name)
	// A Hyper-V external switch can carry the host LAN. Its name also starts with the Linux veth prefix.
	if strings.HasPrefix(name, "vethernet (") {
		switch name {
		case "vethernet (default switch)", "vethernet (wsl)", "vethernet (wsl (hyper-v firewall))",
			"vethernet (nat)", "vethernet (dockernat)":
			return false
		default:
			return true
		}
	}
	for _, prefix := range []string{
		"docker", "veth", "virbr", "vmnet", "vboxnet", "vbox host-only", "vmware network adapter",
		"bridge100", "bridge101", "lxcbr", "podman", "cni", "flannel", "br-",
	} {
		if strings.HasPrefix(name, prefix) {
			return false
		}
	}
	return true
}
