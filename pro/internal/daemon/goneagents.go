package daemon

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nosaka4i/sentient/pro/internal/dbtime"
	"github.com/nosaka4i/sentient/pro/internal/store"
)

// closeGoneAgents ends the agent processes that stopped while nothing was
// recording: their exit never reached the store, so the Agents page would call
// them running forever. An agent whose process no longer exists gets an end at
// the last time anything showed it alive (the start of the last command it ran),
// not at now, which would stretch it over every day it was gone. Returns how
// many it closed.
func closeGoneAgents(ctx context.Context, st *store.Store, alive func(pid int64, started time.Time) bool, log *slog.Logger) (int, error) {
	tx, err := st.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	open, err := tx.OpenAgents(ctx)
	if err != nil {
		return 0, err
	}
	closed := 0
	for _, a := range open {
		started, err := dbtime.Parse(a.StartedAt)
		if err != nil || alive(a.PID, started) {
			continue
		}
		if err := tx.EndProcess(ctx, a.ExecID, a.LastSeen); err != nil {
			return 0, err
		}
		closed++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if closed > 0 {
		log.Info("ended agent processes that stopped while nothing was recording", "count", closed)
	}
	return closed, nil
}

// pidAlive says whether the process the store knows as pid, started at the
// given time, is still running. On Linux the start time in /proc tells it from
// a later process that reused the pid. Elsewhere a live pid is taken as the
// process: wrong only by leaving a long-gone agent marked running.
func pidAlive(pid int64, started time.Time) bool {
	if pid <= 0 {
		return false
	}
	if runtime.GOOS == "linux" {
		if t, ok := linuxStartTime(pid); ok {
			d := t.Sub(started)
			return d > -2*time.Minute && d < 2*time.Minute
		}
		return false
	}
	err := unix.Kill(int(pid), 0)
	return err == nil || errors.Is(err, unix.EPERM)
}

// linuxStartTime is when pid started, from /proc/<pid>/stat (field 22, in clock
// ticks since boot) and the boot time in /proc/stat. ok is false when the
// process does not exist or the files cannot be read.
func linuxStartTime(pid int64) (time.Time, bool) {
	stat, err := os.ReadFile("/proc/" + strconv.FormatInt(pid, 10) + "/stat")
	if err != nil {
		return time.Time{}, false
	}
	return startFromProc(stat, readBootTime())
}

func readBootTime() int64 {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0
	}
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 && f[0] == "btime" {
			n, _ := strconv.ParseInt(f[1], 10, 64)
			return n
		}
	}
	return 0
}

// startFromProc turns a /proc/<pid>/stat line and the boot time (Unix seconds)
// into the process's start. The command name in field 2 is in parentheses and
// may hold spaces, so the fields are counted after the last ")".
func startFromProc(stat []byte, boot int64) (time.Time, bool) {
	i := bytes.LastIndexByte(stat, ')')
	if i < 0 || boot == 0 {
		return time.Time{}, false
	}
	f := strings.Fields(string(stat[i+1:])) // starts at field 3 (state)
	const starttime = 22 - 3                // field 22, counted from field 3
	if len(f) <= starttime {
		return time.Time{}, false
	}
	ticks, err := strconv.ParseInt(f[starttime], 10, 64)
	if err != nil {
		return time.Time{}, false
	}
	const userHZ = 100 // /proc reports start times in USER_HZ, 100 on every Linux architecture
	return time.Unix(boot, 0).Add(time.Duration(ticks) * time.Second / userHZ), true
}
