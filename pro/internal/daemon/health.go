package daemon

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nosaka4i/sentient/pro/internal/collector"
	"github.com/nosaka4i/sentient/pro/internal/dbtime"
	"github.com/nosaka4i/sentient/pro/internal/health"
	"github.com/nosaka4i/sentient/pro/internal/ingest/claudecode"
	"github.com/nosaka4i/sentient/pro/internal/query"
	"github.com/nosaka4i/sentient/pro/internal/store"
	"github.com/nosaka4i/sentient/pro/internal/version"
)

// dbReportWait is how long a health report waits for the database before it
// answers "catching up" without the database-backed parts.
const dbReportWait = 3 * time.Second

// monitor builds sentientd's health report.
type monitor struct {
	st      *store.Store
	dataDir string
	socket  string
	homes   []string
	started time.Time
	now     func() time.Time
	log     *slog.Logger
	cfg     Config
	disk    *diskGuard              // nil in tests that do not pause
	dbWait  time.Duration           // how long the report waits for the database
	status  *collector.Status       // the kernel collector's state; nil without one
	queue   *collector.BufferedSink // its write queue
	unknown func() map[string]int   // the ingester's count of records it did not understand, by type, since the start; nil in tests without one

	cpu   *cpuSampler
	integ *integrity
	sizes *sizer
	sudo  *sudoChecker
}

func newMonitor(st *store.Store, cfg Config, log *slog.Logger) *monitor {
	now := time.Now
	m := &monitor{
		st: st, dataDir: cfg.DataDir, socket: cfg.Socket, homes: cfg.Homes,
		started: now(), now: now, log: log, cfg: cfg, dbWait: dbReportWait,
		cpu: newCPUSampler(now),
		integ: &integrity{st: st, now: now, interval: cfg.IntegrityInterval, log: log,
			pace: store.VerifyPace{Slice: cfg.IntegritySlice, Pause: cfg.IntegrityPause}, startDelay: cfg.IntegrityStartDelay},
		sizes: &sizer{st: st, now: now, log: log},
		sudo:  &sudoChecker{now: now, run: runSudoList, root: os.Geteuid() == 0, users: agentAccounts(cfg.Homes)},
	}
	m.integ.after = m.sizes.measure
	return m
}

// run samples CPU and runs the periodic full integrity check.
func (m *monitor) run(ctx context.Context) {
	m.integ.restore(ctx)
	m.sizes.restore(ctx)
	go m.integ.loop(ctx)
	t := time.NewTicker(cpuSampleEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m.cpu.sample()
		}
	}
}

// report implements api.HealthFunc.
func (m *monitor) report(ctx context.Context) (*health.Report, error) {
	now := m.now()
	r := &health.Report{CheckedAt: now}
	u := "unknown"
	if cu, err := user.Current(); err == nil {
		u = cu.Username
	}
	cpu, window := m.cpu.percent()
	r.Daemon = health.Daemon{
		Version: version.Version, Started: m.started, CPUPercent: cpu, CPUWindow: window,
		RSSBytes: rssBytes(), Socket: m.socket, User: u, Root: os.Geteuid() == 0,
	}
	r.Storage = storage(m.dataDir)
	r.Storage.HighPct, r.Storage.LowPct = m.cfg.DiskHigh, m.cfg.DiskLow
	r.Storage.KernelEventBytes, r.Storage.AgentLogBytes, r.Storage.BytesAt = m.sizes.get()
	if m.disk != nil {
		r.Storage.Paused = m.disk.Paused()
		r.Storage.PausedSince = m.disk.PausedSince()
	}

	r.Sudo = m.sudo.check(ctx)
	r.Capture = captureReport(m.cfg, os.ReadFile, fileModTime)
	r.Collector = m.collectorReport(now)

	// The database-backed parts get a short deadline: right after a start the
	// catch-up writers hold the database for a minute or more, and the page
	// should say so at once instead of hanging.
	dctx, cancel := context.WithTimeout(ctx, m.dbWait)
	defer cancel()
	if err := m.fromDB(dctx, r, now); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err() // the caller gave up: not our error
		}
		if dctx.Err() == nil {
			return nil, err
		}
		r.CatchingUp = true
		r.HistoryBegins, r.Ingest, r.Live = time.Time{}, nil, nil
		r.Collector = m.collectorReport(now) // the live state only; what the database holds is not known yet
		r.Agents = append([]health.Agent(nil), query.Adapters...)
	}
	r.Integrity = m.integ.state()
	return r, nil
}

// collectorReport is the kernel collector's live state; empty (not On) when
// sentientd runs on agent logs only. What the database holds of its work is
// added by fromDB.
func (m *monitor) collectorReport(now time.Time) health.Collector {
	if m.status == nil {
		return health.Collector{}
	}
	s := m.status.Snapshot(now)
	c := health.Collector{
		On: true, System: s.System, Platform: s.Platform, DetailLabel: s.DetailLabel, Detail: s.Detail, Version: s.Version,
		State: string(s.State), Since: s.Since, LastError: s.LastError, Reconnects: s.Reconnects,
		LastEvent: s.LastEvent, PerMinute: s.PerMinute, Silent: s.Silent, SilentSince: s.SilentSince,
	}
	if m.queue != nil {
		c.QueueWaiting, c.QueueSize = m.queue.Queue()
		c.Lost = m.queue.Lost()
	}
	return c
}

// fromDB fills the parts of the report that read the database.
func (m *monitor) fromDB(ctx context.Context, r *health.Report, now time.Time) (err error) {
	// these only read, so they use the reader and do not queue behind the
	// writer's one connection
	if r.HistoryBegins, err = query.HistoryBegins(ctx, m.st.Read); err != nil {
		return err
	}
	if r.Ingest, err = query.IngestStats(ctx, m.st.Read); err != nil {
		return err
	}
	// The ingester counts unknown records as it reads them, so this is a read of
	// memory, not a count over the table. Only the Claude Code adapter exists so far.
	if m.unknown != nil {
		n := 0
		for _, c := range m.unknown() {
			n += c
		}
		for i := range r.Ingest {
			if r.Ingest[i].Agent == claudecode.Agent {
				r.Ingest[i].Unknown = int64(n)
			}
		}
	}
	if r.Agents, err = query.Agents(ctx, m.st.Read); err != nil {
		return err
	}
	if r.Live, err = query.LiveSessions(ctx, m.st.Read, now.Add(-query.RunningWindow)); err != nil {
		return err
	}
	if r.Collector.On {
		if err := query.CollectorStats(ctx, m.st.Read, &r.Collector); err != nil {
			return err
		}
	}
	m.integ.incremental(ctx)
	return nil
}

// sizer measures what the kernel events and the agent log records take of the
// database. SQLite has to read every page to say, about 20 s for a 1 GB database,
// so it runs after each full integrity check and the report reads the last
// result from memory (up to an interval old).
type sizer struct {
	st  *store.Store
	now func() time.Time
	log *slog.Logger

	mu     sync.Mutex
	kernel int64
	logs   int64
	at     time.Time
}

// The sizes are kept in meta so the next start shows them, with their age, while
// its own first measure waits for the first full check.
const (
	metaKernelBytes = "storage.kernel_event_bytes"
	metaLogBytes    = "storage.agent_log_bytes"
	metaMeasuredAt  = "storage.measured_at"
)

// restore reads the sizes the last run kept. A value that does not read is
// ignored: the tiles then say not measured yet.
func (z *sizer) restore(ctx context.Context) {
	kv, err := z.st.MetaPrefix(ctx, "storage.")
	if err != nil {
		z.log.Warn("could not read the last measured sizes", "err", err)
		return
	}
	at, err1 := dbtime.Parse(kv[metaMeasuredAt])
	kernel, err2 := strconv.ParseInt(kv[metaKernelBytes], 10, 64)
	logs, err3 := strconv.ParseInt(kv[metaLogBytes], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return
	}
	z.mu.Lock()
	defer z.mu.Unlock()
	if z.at.IsZero() { // this run's own measure is newer
		z.kernel, z.logs, z.at = kernel, logs, at
	}
}

func (z *sizer) measure(ctx context.Context) {
	kernel, err := query.TableBytes(ctx, z.st.Read, "kernel_events")
	if err == nil {
		var logs int64
		if logs, err = query.TableBytes(ctx, z.st.Read, "raw_log_records"); err == nil {
			at := z.now()
			z.mu.Lock()
			z.kernel, z.logs, z.at = kernel, logs, at
			z.mu.Unlock()
			err = z.st.SetMeta(ctx, map[string]string{
				metaKernelBytes: strconv.FormatInt(kernel, 10), metaLogBytes: strconv.FormatInt(logs, 10),
				metaMeasuredAt: dbtime.Format(at),
			}, at)
			if err != nil && ctx.Err() == nil {
				z.log.Warn("could not save the measured sizes", "err", err) // the numbers stand; only a restart forgets them
			}
			return
		}
	}
	if ctx.Err() == nil {
		z.log.Warn("could not measure what the stored records take of the database", "err", err)
	}
}

func (z *sizer) get() (kernel, logs int64, at time.Time) {
	z.mu.Lock()
	defer z.mu.Unlock()
	return z.kernel, z.logs, z.at
}

// storage reports the database's size and the free space beside it.
func storage(dataDir string) health.Storage {
	s := health.Storage{DataDir: dataDir, DBPath: filepath.Join(dataDir, store.DBFileName)}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if fi, err := os.Stat(s.DBPath + suffix); err == nil {
			s.DBBytes += fi.Size()
		}
	}
	if free, size, used, err := diskUsage(dataDir); err == nil {
		s.FreeBytes, s.SizeBytes, s.UsedPct = free, size, used
	}
	return s
}

// rssBytes is the process's resident memory (Linux /proc; else peak RSS).
func rssBytes() int64 {
	if b, err := os.ReadFile("/proc/self/status"); err == nil {
		if n, ok := parseVmRSS(b); ok {
			return n
		}
	}
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
		return maxRSSBytes(runtime.GOOS, int64(ru.Maxrss))
	}
	return 0
}

// maxRSSBytes converts getrusage's peak RSS to bytes: Linux reports
// kilobytes, macOS bytes.
func maxRSSBytes(goos string, v int64) int64 {
	if goos == "darwin" {
		return v
	}
	return v * 1024
}

func parseVmRSS(status []byte) (int64, bool) {
	sc := bufio.NewScanner(bytes.NewReader(status))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "VmRSS:" {
			kb, err := strconv.ParseInt(f[1], 10, 64)
			return kb * 1024, err == nil
		}
	}
	return 0, false
}

// cpuSampleEvery and cpuSamples give a 5-minute CPU average.
const (
	cpuSampleEvery = 30 * time.Second
	cpuSamples     = 10
)

// cpuSampler keeps recent (wall, CPU time) samples of this process.
type cpuSampler struct {
	mu      sync.Mutex
	now     func() time.Time
	cpuTime func() time.Duration
	samples []cpuSample
}

type cpuSample struct {
	wall time.Time
	cpu  time.Duration
}

func newCPUSampler(now func() time.Time) *cpuSampler {
	c := &cpuSampler{now: now, cpuTime: processCPUTime}
	c.sample()
	return c
}

func (c *cpuSampler) sample() {
	s := cpuSample{wall: c.now(), cpu: c.cpuTime()}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.samples = append(c.samples, s)
	if len(c.samples) > cpuSamples+1 {
		c.samples = c.samples[len(c.samples)-cpuSamples-1:]
	}
}

// percent is CPU use since the oldest kept sample, as a percentage of one
// core, and the window it covers.
func (c *cpuSampler) percent() (float64, time.Duration) {
	cur := cpuSample{wall: c.now(), cpu: c.cpuTime()}
	c.mu.Lock()
	oldest := c.samples[0]
	c.mu.Unlock()
	wall := cur.wall.Sub(oldest.wall)
	if wall <= 0 {
		return 0, 0
	}
	return 100 * float64(cur.cpu-oldest.cpu) / float64(wall), wall
}

func processCPUTime() time.Duration {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// incrementalEvery throttles the on-demand (incremental) chain check.
const incrementalEvery = 10 * time.Second

// integrity runs the hash-chain check: a full pass on start and every
// interval, and a cheap incremental pass (only records appended since the
// last check) when the health page asks.
type integrity struct {
	st       *store.Store
	now      func() time.Time
	interval time.Duration
	log      *slog.Logger

	checking sync.Mutex // one check at a time

	// How hard the full check works (docs/integrity-check.md): it reads slices of
	// records and pauses between them, and the first one waits after the start.
	pace       store.VerifyPace
	startDelay time.Duration

	// after runs once after each full check, so the other heavy read of the
	// database (the sizes) never runs beside it.
	after func(ctx context.Context)

	// The kernel chain's counterparts of point, records and bad; guarded by mu.
	kpoint   store.ChainPoint
	krecords int64
	kbad     int64

	mu        sync.Mutex
	point     store.ChainPoint
	checkedAt time.Time
	fullAt    time.Time
	records   int64
	bad       int64

	// What the last run's final full check found, read at the start. It is shown
	// (and says so) until this run's first full check finishes. Its position in the
	// chain is not kept: the cheap check only resumes after a check of this run.
	restored *health.Integrity
}

// restore reads the result the last run saved.
func (i *integrity) restore(ctx context.Context) {
	st, ok, err := i.st.IntegrityState(ctx)
	if err != nil {
		i.log.Warn("could not read the last integrity check result", "err", err)
		return
	}
	if !ok {
		return
	}
	checked, err1 := dbtime.Parse(st.CheckedAt)
	full, err2 := dbtime.Parse(st.FullAt)
	if err1 != nil || err2 != nil {
		i.log.Warn("the saved integrity check result is unreadable; ignoring it", "checked_at", st.CheckedAt, "full_at", st.FullAt)
		return
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	i.restored = &health.Integrity{
		CheckedAt: checked, FullAt: full, Records: st.Records, BadRecordID: st.BadRecordID,
		KernelRecords: st.KernelRecords, BadKernelEventID: st.BadKernelEventID,
		OK: st.BadRecordID == 0 && st.BadKernelEventID == 0,
	}
}

// save keeps a finished check's result for the next start. A failure to write
// is logged and nothing more: the check itself stands.
func (i *integrity) save(ctx context.Context, checked, full time.Time, records, bad, krecords, kbad int64) {
	err := i.st.SetIntegrityState(ctx, store.IntegrityState{
		CheckedAt: dbtime.Format(checked), FullAt: dbtime.Format(full),
		Records: records, BadRecordID: bad, KernelRecords: krecords, BadKernelEventID: kbad,
	})
	if err != nil && ctx.Err() == nil {
		i.log.Warn("could not save the integrity check result", "err", err)
	}
}

func (i *integrity) loop(ctx context.Context) {
	if i.startDelay > 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(i.startDelay):
		}
	}
	for {
		i.full(ctx)
		if i.after != nil && ctx.Err() == nil {
			i.after(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(i.interval):
		}
	}
}

func (i *integrity) full(ctx context.Context) {
	i.checking.Lock()
	defer i.checking.Unlock()
	i.log.Info("checking that the stored agent log records are unchanged (hash chain)")
	began := time.Now()
	res, err := i.st.VerifyChainPaced(ctx, store.ChainPoint{}, i.pace)
	if err != nil {
		if ctx.Err() == nil {
			i.log.Error("integrity check failed to run", "err", err)
		}
		return
	}
	if res.BadID == 0 {
		i.log.Info("agent log records verified: none changed or removed", "records", res.Checked, "took", time.Since(began).Round(time.Millisecond))
	}
	// The kernel events, when there are any (agent logs only mode has none).
	var kres store.ChainResult
	last, err := i.st.LastKernelEventID(ctx)
	if err != nil {
		if ctx.Err() == nil {
			i.log.Error("integrity check failed to run", "err", err)
		}
		return
	}
	if last > 0 {
		i.log.Info("checking that the stored kernel events are unchanged (hash chain)")
		kbegan := time.Now()
		if kres, err = i.st.VerifyKernelChainPaced(ctx, store.ChainPoint{}, i.pace); err != nil {
			if ctx.Err() == nil {
				i.log.Error("integrity check failed to run", "err", err)
			}
			return
		}
		if kres.BadID == 0 {
			i.log.Info("kernel events verified: none changed or removed", "events", kres.Checked, "took", time.Since(kbegan).Round(time.Millisecond))
		}
	}
	now := i.now()
	i.save(ctx, now, now, res.Checked, res.BadID, kres.Checked, kres.BadID)
	i.mu.Lock()
	defer i.mu.Unlock()
	i.point, i.records, i.bad = res.Last, res.Checked, res.BadID
	i.kpoint, i.krecords, i.kbad = kres.Last, kres.Checked, kres.BadID
	i.checkedAt, i.fullAt = now, now
	if res.BadID != 0 {
		i.log.Error("HASH CHAIN BROKEN: a raw log record was changed or removed", "record_id", res.BadID)
	}
	if kres.BadID != 0 {
		i.log.Error("HASH CHAIN BROKEN: a kernel event was changed or removed", "event_id", kres.BadID)
	}
}

// incremental checks records appended since the last check. It's skipped
// while another check runs, before the first full check, after a
// failure (that stands until the next full check), and when one ran
// within incrementalEvery.
func (i *integrity) incremental(ctx context.Context) {
	if !i.checking.TryLock() {
		return
	}
	defer i.checking.Unlock()
	i.mu.Lock()
	skip := i.fullAt.IsZero() || i.bad != 0 || i.kbad != 0 || i.now().Sub(i.checkedAt) < incrementalEvery
	from, kfrom := i.point, i.kpoint
	i.mu.Unlock()
	if skip {
		return
	}
	res, err := i.st.VerifyChainFrom(ctx, from)
	if err != nil {
		return
	}
	kres, err := i.st.VerifyKernelChainFrom(ctx, kfrom)
	if err != nil {
		return
	}
	i.mu.Lock()
	i.point, i.bad = res.Last, res.BadID
	i.kpoint, i.kbad = kres.Last, kres.BadID
	i.records += res.Checked
	i.krecords += kres.Checked
	i.checkedAt = i.now()
	checked, full, records, bad, krecords, kbad := i.checkedAt, i.fullAt, i.records, i.bad, i.krecords, i.kbad
	i.mu.Unlock()
	// A break found now is kept at once, so a restart does not forget it; a
	// clean result is only kept by the next full check.
	if bad != 0 || kbad != 0 {
		i.save(ctx, checked, full, records, bad, krecords, kbad)
	}
}

func (i *integrity) state() health.Integrity {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.fullAt.IsZero() && i.restored != nil {
		// this run has not finished a full check: show the last run's, which the
		// page labels as from before the start
		r := *i.restored
		r.Interval = i.interval
		return r
	}
	return health.Integrity{
		CheckedAt: i.checkedAt, FullAt: i.fullAt, Records: i.records,
		OK: i.bad == 0 && i.kbad == 0, BadRecordID: i.bad, KernelRecords: i.krecords, BadKernelEventID: i.kbad, Interval: i.interval,
	}
}

// sudoCacheFor is how long a sudo check result is reused.
const sudoCacheFor = 10 * time.Minute

// sudoChecker checks whether the agents' accounts have passwordless sudo.
// Only root can ask sudo about another user without a password prompt.
type sudoChecker struct {
	now   func() time.Time
	run   func(ctx context.Context, user string) (string, error)
	root  bool
	users []string

	mu     sync.Mutex
	at     time.Time
	result health.Sudo
}

func (s *sudoChecker) check(ctx context.Context) health.Sudo {
	if !s.root {
		return health.Sudo{Reason: "unknown (sentientd not running as root)"}
	}
	if len(s.users) == 0 {
		return health.Sudo{Reason: "no agent accounts found"}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.at.IsZero() && s.now().Sub(s.at) < sudoCacheFor {
		return s.result
	}
	res := health.Sudo{Checked: true}
	var failed []string
	for _, u := range s.users {
		out, err := s.run(ctx, u)
		if err != nil && out == "" {
			failed = append(failed, u)
			continue
		}
		if strings.Contains(out, "NOPASSWD") {
			res.Passwordless = append(res.Passwordless, u)
		}
	}
	if len(failed) == len(s.users) {
		res = health.Sudo{Reason: "unknown (sudo -l failed)"}
	}
	s.at, s.result = s.now(), res
	return res
}

// runSudoList asks sudo what user may run, without prompting.
func runSudoList(ctx context.Context, u string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sudo", "-n", "-l", "-U", u).CombinedOutput()
	return string(out), err
}

// agentAccounts returns the owners of the homes that have Claude Code
// logs: the accounts agents run as.
func agentAccounts(homes []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, h := range homes {
		fi, err := os.Stat(filepath.Join(h, ".claude", "projects"))
		if err != nil {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok {
			continue
		}
		name := fmt.Sprint(st.Uid)
		if u, err := user.LookupId(name); err == nil {
			name = u.Username
		}
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
