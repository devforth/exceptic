package database

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/devforth/exceptic/internal/platform/background"
	"github.com/devforth/exceptic/internal/platform/config"
	"github.com/devforth/exceptic/internal/storage/store"
)

// Whether the compactions waiting for quiet ingest start under a trickle of an envelope a second, the lane as the server's
// at 30 times its pace: TRICKLE_MEASURE=1 (about 18 minutes; TRICKLE_MINUTES per scenario, default 8).
func TestCompactionUnderATrickle(t *testing.T) {
	if os.Getenv("TRICKLE_MEASURE") == "" {
		t.Skip("set TRICKLE_MEASURE=1")
	}

	minutes := 8

	if value, err := strconv.Atoi(os.Getenv("TRICKLE_MINUTES")); err == nil && value > 0 {
		minutes = value
	}

	defer func(wasFor time.Duration, wasBytes int64) { quietFor, quietBytes = wasFor, wasBytes }(quietFor, quietBytes)

	quietFor, quietBytes = defaultQuietFor, defaultQuietBytes

	steady := func(*rand.Rand) time.Duration { return time.Second }
	poisson := func(random *rand.Rand) time.Duration {
		return time.Duration(random.ExpFloat64() * float64(time.Second))
	}

	for _, scenario := range []struct {
		name       string
		gap        func(*rand.Rand) time.Duration
		quietAfter bool // the trickle stops once the first run is done
	}{
		{"steady 1/s", steady, false},
		{"poisson mean 1/s", poisson, false},
		{"quiet after the first run", steady, true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			measureTrickle(t, time.Duration(minutes)*time.Minute, scenario.gap, scenario.quietAfter)
		})
	}
}

// trickleCompactions counts the compactRange calls by what started them.
type trickleCompactions struct {
	mutex  sync.Mutex
	counts map[string]int
	first  map[string]time.Duration
}

func (counts *trickleCompactions) note(started time.Time) {
	callers := make([]uintptr, 32)
	frames := runtime.CallersFrames(callers[:runtime.Callers(2, callers)])
	caller := "other"

	for frame, more := frames.Next(); more; frame, more = frames.Next() {
		name := frame.Function[strings.LastIndex(frame.Function, ".")+1:]

		if kind, ok := map[string]string{"compactParted": "run", "compactStale": "stale", "CompactInbox": "inbox",
			"compactBefore": "forced", "PurgeProjects": "purge"}[name]; ok {
			caller = kind

			break
		}
	}

	counts.mutex.Lock()
	defer counts.mutex.Unlock()

	if counts.counts[caller] == 0 {
		counts.first[caller] = time.Since(started)
	}

	counts.counts[caller]++
}

func (counts *trickleCompactions) String() string {
	counts.mutex.Lock()
	defer counts.mutex.Unlock()

	var parts []string

	for _, kind := range []string{"run", "stale", "inbox", "forced", "purge", "other"} {
		if counts.counts[kind] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d (first at %s)", kind, counts.counts[kind], counts.first[kind].Round(time.Second)))
		}
	}

	if len(parts) == 0 {
		return "none"
	}

	return strings.Join(parts, ", ")
}

// trickleEnvelope is one envelope of an application: an event of about 3 KB in one of 50 issues and 60 logs of about 300 bytes.
func trickleEnvelope(random *rand.Rand, index int) ([]byte, []store.NewEvent, []store.NewLog) {
	now := time.Now()
	payload := fmt.Sprintf(`{"exception":{"values":[{"type":"Error","value":%q}]},"extra":{"note":%q}}`, scenarioText(random, 200), scenarioText(random, 2800))
	events := []store.NewEvent{{ProjectID: 1, EventID: fmt.Sprintf("trickle-%d", index), Fingerprint: fmt.Sprintf("trickle-%d", random.IntN(50)),
		Title: "trickle", Level: "error", Timestamp: now, ReceivedAt: now, Payload: []byte(payload)}}

	var body strings.Builder

	body.WriteString(payload)

	logs := make([]store.NewLog, 0, 60)

	for range 60 {
		text := scenarioText(random, 300)
		logs = append(logs, store.NewLog{ProjectID: 1, Timestamp: now, Level: "info", Body: text})
		body.WriteString(text)
	}

	return []byte(body.String()), events, logs
}

func measureTrickle(t *testing.T, duration time.Duration, gap func(*rand.Rand) time.Duration, quietAfter bool) {
	database := openOnDisk(t, t.TempDir())
	database.CompactionHoldsIngest = true
	seedShares(t, database, 100)

	random := rand.New(rand.NewPCG(5, 5))
	scenarioEvents(t, database, random, 1, "seed", 50, 40, "error", time.Now().Add(-48*time.Hour))

	for range 4 {
		scenarioLogs(t, database, random, 1, 5000, "info")
	}

	intoTables(t, database)

	live, disk := measuredUsage(t, database)
	maxBytes := live * 100 / 86
	t.Logf("seeded: held %s, files %s, limit %s", config.FormatSize(live), config.FormatSize(disk.files), config.FormatSize(maxBytes))

	started := time.Now()
	compactions := &trickleCompactions{counts: map[string]int{}, first: map[string]time.Duration{}}
	database.whileCompacting = func() { compactions.note(started) }

	var passes, quietPasses sync.Map // job name → *atomic.Int64

	count := func(counters *sync.Map, name string) {
		counter, _ := counters.LoadOrStore(name, new(atomic.Int64))
		counter.(*atomic.Int64).Add(1)
	}
	load := func(counters *sync.Map, name string) int64 {
		if counter, ok := counters.Load(name); ok {
			return counter.(*atomic.Int64).Load()
		}

		return 0
	}

	logger := slog.New(slog.NewTextHandler(trickleLog{t}, &slog.HandlerOptions{Level: slog.LevelInfo}))
	lane := database.Lane(maxBytes, logger)

	for index := range lane.Jobs {
		job := &lane.Jobs[index]
		job.First, job.Every = job.First/30, job.Every/30
		run, name := job.Run, job.Name
		job.Run = func(ctx context.Context) error {
			count(&passes, name)

			if database.quiet() {
				count(&quietPasses, name)
			}

			return run(ctx)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	stopJobs := background.Start(ctx, logger, lane)

	var (
		sent      atomic.Int64
		trickling sync.WaitGroup
	)

	trickleCtx, stopTrickle := context.WithCancel(ctx)

	trickling.Go(func() {
		random := rand.New(rand.NewPCG(11, 11))

		for index := 0; trickleCtx.Err() == nil; index++ {
			body, events, logs := trickleEnvelope(random, index)
			entry, err := database.Append(1, time.Now(), body)

			if err != nil {
				t.Error(err)

				return
			}

			time.Sleep(5 * time.Millisecond) // the writer's BatchWait

			if _, err := database.Write([]Envelope{{Sequence: entry.Sequence, InboxSize: entry.Size, InboxProject: 1, Events: events, Logs: logs}}); err != nil {
				t.Error(err)

				return
			}

			sent.Add(1)

			select {
			case <-trickleCtx.Done():
			case <-time.After(gap(random)):
			}
		}
	})

	defer func() {
		stopTrickle()
		trickling.Wait()
		stopJobs()
		cancel()
	}()

	var peakFiles int64

	t.Logf("%6s %9s %6s %6s %8s %5s %25s %s", "time", "files", "files%", "held%", "stale", "runs", "compactions (pending/done/skipped)", "sent")

	sample := func() (done int) {
		live, disk, err := database.liveSize()

		if err != nil {
			t.Fatal(err)
		}

		runs, err := database.cleanupRuns()

		if err != nil {
			t.Fatal(err)
		}

		statuses := map[string]int{}

		for _, run := range runs {
			done++

			if run.Compaction != nil {
				statuses[run.Compaction.Status]++
			}
		}

		peakFiles = max(peakFiles, disk.files)
		t.Logf("%6s %9s %5.0f%% %5.0f%% %8s %5d %25s %d", time.Since(started).Round(time.Second), config.FormatSize(disk.files),
			100*float64(disk.files)/float64(maxBytes), 100*float64(live)/float64(maxBytes), config.FormatSize(database.staleBytes()), len(runs),
			fmt.Sprintf("%d/%d/%d", statuses[store.CompactionPending], statuses[store.CompactionDone], statuses[store.CompactionSkipped]), sent.Load())

		return done
	}

	stoppedAt := time.Duration(0)

	for time.Since(started) < duration {
		time.Sleep(10 * time.Second)

		runs := sample()

		// The control: no envelope once the first run started, then two minutes more.
		if quietAfter && stoppedAt == 0 && runs > 0 {
			stopTrickle()

			stoppedAt = time.Since(started)
			t.Logf("trickle stopped at %s", stoppedAt.Round(time.Second))
		}

		if stoppedAt > 0 && time.Since(started) > stoppedAt+2*time.Minute {
			break
		}
	}

	runs, _ := database.cleanupRuns()

	for _, run := range runs {
		line := fmt.Sprintf("run %s: held %s → %s, files %d, compacted before from %s", run.StartedAt.Format(time.TimeOnly),
			config.FormatSize(run.SizeBefore), config.FormatSize(run.SizeAfter), run.Files, config.FormatSize(run.CompactedFrom))

		if run.Compaction != nil {
			line += fmt.Sprintf(", compaction %s (attempts %d, files %s → %s)", run.Compaction.Status, run.Compaction.Attempts,
				config.FormatSize(run.Compaction.FilesBefore), config.FormatSize(run.Compaction.FilesAfter))
		}

		t.Log(line)
	}

	for _, name := range []string{"size check", "cleanup compaction", "inbox compaction"} {
		t.Logf("%s: %d passes, %d with ingest quiet", name, load(&passes, name), load(&quietPasses, name))
	}

	t.Logf("compactRange calls: %s; files peak %s (%.0f%% of the limit); %d envelopes sent", compactions,
		config.FormatSize(peakFiles), 100*float64(peakFiles)/float64(maxBytes), sent.Load())
}

// trickleLog writes the lane's log lines to the test's.
type trickleLog struct{ t *testing.T }

func (log trickleLog) Write(line []byte) (int, error) {
	log.t.Log(strings.TrimSpace(string(line)))

	return len(line), nil
}
