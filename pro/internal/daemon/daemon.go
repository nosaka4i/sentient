// Package daemon wires sentientd together: store, Claude Code ingester and
// the local API.
package daemon

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/api"
	"github.com/nosaka4i/sentient/pro/internal/attribute"
	"github.com/nosaka4i/sentient/pro/internal/collector"
	"github.com/nosaka4i/sentient/pro/internal/collector/es"
	"github.com/nosaka4i/sentient/pro/internal/collector/tetragon"
	"github.com/nosaka4i/sentient/pro/internal/collector/tetragon/policy"
	"github.com/nosaka4i/sentient/pro/internal/ingest/claudecode"
	"github.com/nosaka4i/sentient/pro/internal/merge"
	"github.com/nosaka4i/sentient/pro/internal/rules"
	"github.com/nosaka4i/sentient/pro/internal/store"
	"github.com/nosaka4i/sentient/pro/internal/version"
)

// kernelQueue is how many kernel records wait for the store before the
// collector's sink starts dropping them (and recording a gap).
const kernelQueue = 50000

// attributeInterval is how often kernel processes are tied to log sessions and
// the log's commands are merged with kernel execs.
const attributeInterval = 5 * time.Second

// Defaults for where sentientd keeps things (docs/design.md "Store", "Local
// API"). On Linux it is a system service: /opt/sentient/data and a socket
// group. On macOS it runs as the user for now, so everything is in the
// user's Library and there is no group.
var (
	DefaultDataDir     = defaultDataDir(runtime.GOOS, userHome())
	DefaultSocketGroup = defaultSocketGroup(runtime.GOOS)
)

func defaultDataDir(goos, home string) string {
	if goos == "darwin" && home != "" {
		return filepath.Join(home, "Library", "Application Support", "sentient", "data")
	}
	return "/opt/sentient/data"
}

func defaultSocketGroup(goos string) string {
	if goos == "darwin" {
		return ""
	}
	return "sentient"
}

func userHome() string {
	h, _ := os.UserHomeDir()
	return h
}

// Config configures the daemon.
type Config struct {
	DataDir      string
	Socket       string
	SocketGroup  string        // group allowed to use the socket; "" = owner only
	Homes        []string      // home dirs whose ~/.claude/projects is ingested
	PollInterval time.Duration // ingest poll interval
	// Tetragon is the gRPC address of a running Tetragon. Empty leaves the
	// kernel collector off, which is the log-only mode.
	Tetragon string
	// EndpointSecurity is the Unix socket sentientd listens on for the Mac's
	// SentientES extension (es.DefaultSocket). Empty leaves it off. It is the
	// Mac's kernel collector, so it excludes Tetragon.
	EndpointSecurity string
	// Verbosity is the capture level (docs/capture-verbosity.md); empty is
	// essential. PolicyFile is the installed Tetragon policy it is compared
	// with (default policy.DefaultPolicyFile).
	Verbosity  policy.Verbosity
	PolicyFile string
	// CanaryEvery is how often the Tetragon capture check runs (default a
	// minute, docs/canary.md).
	CanaryEvery time.Duration
	// DiskHigh is the share of the data directory's filesystem that may be used
	// before recording pauses (default DefaultDiskHigh); it resumes at DiskLow
	// (default 5 points below DiskHigh). Like kubelet's image GC thresholds.
	DiskHigh, DiskLow int
	// IntegrityInterval is how often the full hash-chain check runs
	// (default hourly).
	IntegrityInterval time.Duration
	// How hard the full check works, so it stays a background task
	// (docs/integrity-check.md): it reads IntegritySlice records at a time (default
	// 2,000), lets go of the database and waits IntegrityPause, and the first full
	// check waits IntegrityStartDelay after the start. The zero values (no pause,
	// no delay) are for tests; sentientd's flags default to gentler ones.
	IntegritySlice      int
	IntegrityPause      time.Duration
	IntegrityStartDelay time.Duration
	Logger              *slog.Logger
	// Ready, if set, is closed once the socket is listening.
	Ready chan<- struct{}
}

// kernelOn is whether a kernel collector is configured, which is what the
// heartbeat, the capture level and the Health card key on.
func (c Config) kernelOn() bool { return c.Tetragon != "" || c.EndpointSecurity != "" }

// kernelName is the name the collector is stored under.
func (c Config) kernelName() string {
	if c.EndpointSecurity != "" {
		return es.Name
	}
	return tetragon.Name
}

// DefaultHomes returns the home directories whose ~/.claude/projects is
// ingested. Linux (a root service): /root and every directory under /home.
// macOS: the current user's home, plus every user under /Users when running
// as root.
func DefaultHomes() []string {
	return defaultHomes(runtime.GOOS, userHome(), os.Getuid() == 0, "/")
}

// defaultHomes is DefaultHomes with its inputs spelled out; root is the
// filesystem root (a temp dir in tests).
func defaultHomes(goos, home string, isRoot bool, root string) []string {
	dirs := func(pattern string, skip ...string) []string {
		var out []string
		m, _ := filepath.Glob(filepath.Join(root, pattern))
	next:
		for _, h := range m {
			for _, s := range skip {
				if filepath.Base(h) == s {
					continue next
				}
			}
			if fi, err := os.Stat(h); err == nil && fi.IsDir() {
				out = append(out, h)
			}
		}
		return out
	}
	if goos == "darwin" {
		if !isRoot {
			if home == "" {
				return nil
			}
			return []string{home}
		}
		return dirs("Users/*", "Shared", "Guest")
	}
	return append([]string{filepath.Join(root, "root")}, dirs("home/*")...)
}

// Run runs sentientd until ctx is cancelled.
func Run(ctx context.Context, cfg Config) error {
	log := cfg.Logger
	if log == nil {
		log = slog.Default()
	}
	if cfg.DataDir == "" {
		cfg.DataDir = DefaultDataDir
	}
	if cfg.Socket == "" {
		cfg.Socket = api.DefaultSocket
	}
	if len(cfg.Homes) == 0 {
		cfg.Homes = DefaultHomes()
	}
	if cfg.IntegrityInterval <= 0 {
		cfg.IntegrityInterval = time.Hour
	}
	if cfg.IntegritySlice < 0 || cfg.IntegrityPause < 0 || cfg.IntegrityStartDelay < 0 {
		return errors.New("--integrity-slice, --integrity-pause and --integrity-start-delay must not be negative")
	}

	if cfg.Tetragon != "" && cfg.EndpointSecurity != "" {
		return errors.New("--tetragon and --endpoint-security cannot both be on: each platform has one kernel collector")
	}
	level, err := policy.ParseVerbosity(string(cfg.Verbosity))
	if err != nil {
		return err
	}
	cfg.Verbosity = level
	if cfg.DiskHigh, cfg.DiskLow, err = thresholds(cfg.DiskHigh, cfg.DiskLow); err != nil {
		return err
	}

	st, err := store.Open(ctx, cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()

	lis, err := api.Listen(cfg.Socket, cfg.SocketGroup, log)
	if err != nil {
		return err
	}
	defer os.Remove(cfg.Socket)
	if st.MigratedFrom < store.SchemaVersion() {
		log.Info("database schema updated", "from", st.MigratedFrom, "to", store.SchemaVersion())
	}
	log.Info("sentientd started", "version", version.Version, "data_dir", cfg.DataDir,
		"socket", cfg.Socket, "homes", cfg.Homes)
	if cfg.Ready != nil {
		close(cfg.Ready)
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Gaps the last run left open end now: nothing watched while it was down.
	// A stop that arrives while this runs (Ready is already closed) is a stop, not a
	// failure: the work is redone at the next start.
	staleClosed, err := closeStaleGaps(ctx, st, time.Now(), log)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}
	// Agents that stopped while nothing was recording have no exit; end them so
	// the Agents page does not show them running for good.
	if _, err := closeGoneAgents(ctx, st, pidAlive, log); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return err
	}

	// Recording pauses when the disk is too full; the first look is made before
	// anything is recorded, so a start above the threshold starts paused.
	guard := newDiskGuard(st, cfg.DataDir, cfg.DiskHigh, cfg.DiskLow, log)
	guard.check(ctx)
	ing := claudecode.New(st, claudecode.Config{Homes: cfg.Homes, PollInterval: cfg.PollInterval, Logger: log, Paused: guard.Paused})

	var capt *capture
	if cfg.kernelOn() {
		if capt, err = startCapture(ctx, st, cfg, policy.SystemEnv(), time.Now(), log); err != nil {
			return err
		}
	}

	// The time sentientd itself was down becomes a gap, and from here on it
	// records that it is watching (docs/heartbeat.md). Only with a collector: in
	// agent logs only mode a gap in kernel coverage means nothing.
	var hb *heartbeat
	if cfg.kernelOn() {
		hb = newHeartbeat(st, cfg.kernelName(), log)
		if err := hb.start(ctx, staleClosed); err != nil {
			return err
		}
	}

	// What the Health page shows of the collector: its state, and the queue that
	// writes its events. Both are made here so the monitor can see them.
	var kstatus *collector.Status
	var buffered *collector.BufferedSink
	if cfg.kernelOn() {
		if cfg.EndpointSecurity != "" {
			kstatus = es.NewStatus(cfg.EndpointSecurity, time.Now())
		} else {
			kstatus = tetragon.NewStatus(cfg.Tetragon, time.Now())
		}
		// Events are queued and written in batches, so a busy store (the
		// first import of a big transcript) slows the queue, not the collector.
		buffered = collector.NewBufferedSink(st, cfg.kernelName(), kernelQueue)
	}

	mon := newMonitor(st, cfg, log)
	mon.disk = guard
	mon.status, mon.queue = kstatus, buffered
	mon.unknown = ing.UnknownCounts
	srv := api.NewServer(st.DB)
	srv.SetReader(st.Read) // pages never wait for the writer's one connection
	srv.SetHealth(mon.report)
	srv.SetLogger(log)

	var wg sync.WaitGroup
	errc := make(chan error, 8)
	wg.Add(4)
	go func() { defer wg.Done(); guard.run(ctx) }()
	go func() { defer wg.Done(); errc <- ing.Run(ctx) }()
	go func() { defer wg.Done(); errc <- api.Serve(ctx, lis, srv) }()
	go func() { defer wg.Done(); mon.run(ctx) }()
	if cfg.kernelOn() {
		agents := policy.AgentPrefixes(cfg.Homes)
		var coll collector.Collector
		var inner collector.Sink = buffered
		var sensitive []string
		if cfg.EndpointSecurity != "" {
			agents = es.AgentPrefixes(cfg.Homes)
			sensitive = es.SensitivePaths(cfg.Homes)
			coll = &es.Collector{Socket: cfg.EndpointSecurity, Config: es.Config{
				Agents: agents, Noise: kernelMutes(capt, sensitive), Sensitive: sensitive,
			}, Status: kstatus, Log: log}
			// repeated writes by one process to one path are stored once, with a count
			inner = &collector.CoalesceSink{Sink: buffered, Level: capt.level}
			log.Info("kernel collector on", "collector", coll.Name(), "socket", cfg.EndpointSecurity)
		} else {
			coll = &tetragon.Collector{Addr: cfg.Tetragon, Agents: agents, Status: kstatus,
				Canary: &tetragon.Canary{Every: cfg.CanaryEvery}}
			log.Info("kernel collector on", "collector", coll.Name(), "addr", cfg.Tetragon)
		}
		// The gate is outermost: while paused nothing reaches the filter or the queue.
		sink := &collector.GateSink{Paused: guard.Paused,
			Sink: &collector.FilterSink{Sink: inner, Level: capt.level, Noise: capt.noise, Sensitive: sensitive}}
		att := &attribute.Attributor{St: st, Log: log, Paused: guard.Paused, IsAgent: func(b string) bool { return policy.IsAgent(agents, b) }}
		mrg := &merge.Merger{St: st, Log: log, Paused: guard.Paused}
		ruleFile, err := rules.Load()
		if err != nil {
			cancel()
			wg.Wait()
			return err
		}
		eng := &rules.Engine{St: st, Rules: ruleFile, Homes: cfg.Homes, Log: log, Paused: guard.Paused,
			IsAgent: func(b string) bool { return policy.IsAgent(agents, b) }}
		wg.Add(6)
		go func() { defer wg.Done(); errc <- eng.Run(ctx, attributeInterval) }()
		go func() { defer wg.Done(); hb.run(ctx) }()
		go func() { defer wg.Done(); errc <- buffered.Run(ctx) }()
		go func() { defer wg.Done(); errc <- coll.Run(ctx, sink) }()
		go func() { defer wg.Done(); errc <- att.Run(ctx, attributeInterval) }()
		go func() { defer wg.Done(); errc <- mrg.Run(ctx, attributeInterval) }()
	}

	var first error
	select {
	case <-ctx.Done():
	case first = <-errc:
	}
	cancel()
	wg.Wait()
	if hb != nil {
		hb.stop() // after the last beat, so nothing marks the stop as not clean
	}
	if first != nil && !errors.Is(first, context.Canceled) {
		return first
	}
	log.Info("sentientd stopped")
	return nil
}
