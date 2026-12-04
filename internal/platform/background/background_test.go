package background

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// recorder keeps the order of the passes, each mark with the fake time since
// the recorder was made, so the tests compare the schedule exactly.
type recorder struct {
	mutex  sync.Mutex
	start  time.Time
	passes []string
}

func newRecorder() *recorder {
	return &recorder{start: time.Now()}
}

// add appends format with the job's name and the time since the start: "%s> %v" or "<%s %v".
func (record *recorder) add(format, name string) {
	record.mutex.Lock()

	defer record.mutex.Unlock()

	record.passes = append(record.passes, fmt.Sprintf(format, name, time.Since(record.start)))
}

func (record *recorder) job(name string, atStart bool, first, every time.Duration, took time.Duration) Job {
	return Job{Name: name, AtStart: atStart, First: first, Every: every, Run: func(context.Context) error {
		record.add("%s> %v", name)
		time.Sleep(took)
		record.add("<%s %v", name)

		return nil
	}}
}

func (record *recorder) list() []string {
	record.mutex.Lock()

	defer record.mutex.Unlock()

	return slices.Clone(record.passes)
}

// The jobs of a lane run at start in order, then on their schedule, never two at once.
func TestLaneRunsOneAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		record := newRecorder()
		wake := make(chan struct{}, 1)
		check := record.job("check", true, 80*time.Millisecond, 80*time.Millisecond, 30*time.Millisecond)
		check.Wake = wake
		lane := Lane{Name: "database", Jobs: []Job{
			record.job("compact", true, 40*time.Millisecond, 80*time.Millisecond, 30*time.Millisecond),
			check,
		}}
		stop := Start(context.Background(), slog.New(slog.DiscardHandler), lane)

		wake <- struct{}{}

		time.Sleep(295 * time.Millisecond) // between two passes
		stop()

		want := []string{
			"compact> 0s", "<compact 30ms", "check> 30ms", "<check 60ms", // at start
			"check> 60ms", "<check 90ms", // the wake, which came during the passes at start
			"compact> 100ms", "<compact 130ms", "check> 140ms", "<check 170ms", // First counts from the end of the passes at start
			"compact> 180ms", "<compact 210ms", "check> 220ms", "<check 250ms",
			"compact> 260ms", "<compact 290ms",
		}

		if passes := record.list(); !slices.Equal(passes, want) {
			t.Errorf("passes %v, want %v", passes, want)
		}
	})
}

// Wakes that come while the lane is busy add one pass of the woken job, not one per wake.
func TestWakesWhileBusyAddOnePass(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		busyWake, checkWake, release := make(chan struct{}), make(chan struct{}), make(chan struct{})

		var checks atomic.Int32

		lane := Lane{Name: "database", Jobs: []Job{
			{Name: "busy", First: time.Hour, Every: time.Hour, Wake: busyWake,
				Run: func(context.Context) error { <-release; return nil }},
			{Name: "check", First: time.Hour, Every: time.Hour, Wake: checkWake,
				Run: func(context.Context) error { checks.Add(1); return nil }},
		}}
		stop := Start(context.Background(), slog.New(slog.DiscardHandler), lane)

		defer stop()

		busyWake <- struct{}{}

		synctest.Wait() // the busy pass runs

		// Wake has no buffer: each send returns once the lane's reader took it.
		for range 10 {
			checkWake <- struct{}{}
		}

		synctest.Wait()
		close(release)
		synctest.Wait()

		if count := checks.Load(); count != 1 {
			t.Fatalf("%d passes for 10 wakes during one busy pass, want 1", count)
		}

		checkWake <- struct{}{}

		synctest.Wait()

		if count := checks.Load(); count != 2 {
			t.Fatalf("%d passes for a wake after them, want 1", count-1)
		}
	})
}

func TestDescribe(t *testing.T) {
	job := Job{Name: "size check", AtStart: true, First: 10 * time.Minute, Every: 10 * time.Minute, Note: "after 50 MB written"}

	if got := job.Describe(); got != "at start, at 10m0s then every 10m0s, after 50 MB written" {
		t.Errorf("%q", got)
	}
}

// A pass that ignores its time limit is left running: the lane goes on with
// the other jobs and skips the stuck one until it returns, so stuck passes never pile up.
func TestStuckJobDoesNotStopTheLane(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var stuckPasses atomic.Int32

		release := make(chan struct{})
		record := newRecorder()
		stuck := Job{Name: "stuck", AtStart: true, First: 20 * time.Millisecond, Every: 20 * time.Millisecond, Timeout: 20 * time.Millisecond,
			Run: func(context.Context) error { stuckPasses.Add(1); <-release; return nil }}
		lane := Lane{Name: "database", Jobs: []Job{stuck, record.job("check", false, 30*time.Millisecond, 30*time.Millisecond, 0)}}
		stop := Start(context.Background(), slog.New(slog.DiscardHandler), lane)

		// The pass at start is left at its limit plus the grace; the schedule counts from then.
		leftAt := stuck.Timeout + timeoutGrace

		time.Sleep(leftAt + 130*time.Millisecond)

		// Counted while the pass is stuck: once released, the job may rightly run again before stop.
		whileStuck := stuckPasses.Load()

		close(release)
		stop()

		var want []string

		for pass := range 4 {
			at := leftAt + time.Duration(pass+1)*30*time.Millisecond
			want = append(want, fmt.Sprintf("check> %v", at), fmt.Sprintf("<check %v", at))
		}

		if passes := record.list(); !slices.Equal(passes, want) {
			t.Errorf("the lane waited for the stuck job: passes %v, want %v", passes, want)
		}

		if whileStuck != 1 {
			t.Errorf("%d passes of the stuck job at once, want 1", whileStuck)
		}
	})
}

// A pass that ends in time waits for its schedule: only one stopped at its
// limit goes on soon (a pass's context is always ended once it returns).
func TestPassInTimeKeepsItsSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		record := newRecorder()
		// A pass takes a second, so one that went on at once would run thousands of times.
		quick := record.job("compact", true, time.Hour, time.Hour, time.Second)
		quick.Timeout = time.Minute
		stop := Start(context.Background(), slog.New(slog.DiscardHandler), Lane{Name: "database", Jobs: []Job{quick}})

		time.Sleep(90 * time.Minute)
		stop()

		if passes, want := record.list(), []string{"compact> 0s", "<compact 1s", "compact> 1h0m1s", "<compact 1h0m2s"}; !slices.Equal(passes, want) {
			t.Errorf("passes %v, want %v", passes, want)
		}
	})
}

// A pass that stops at its time limit (a resumable cleanup) goes on soon, not at its next schedule.
func TestJobAtItsLimitGoesOnSoon(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		record := newRecorder()
		slow := Job{Name: "cleanup", AtStart: true, First: time.Hour, Every: time.Hour, Timeout: 10 * time.Millisecond,
			Run: func(ctx context.Context) error {
				record.add("%s> %v", "cleanup")
				<-ctx.Done()

				return ctx.Err()
			}}
		stop := Start(context.Background(), slog.New(slog.DiscardHandler), Lane{Name: "database", Jobs: []Job{slow}})

		time.Sleep(25 * time.Millisecond)
		stop()

		if passes, want := record.list(), []string{"cleanup> 0s", "cleanup> 10ms", "cleanup> 20ms"}; !slices.Equal(passes, want) {
			t.Errorf("passes %v, want %v", passes, want)
		}
	})
}

// Stopping waits at most timeoutGrace for a pass that ignores ctx, not for its time limit.
func TestStopDoesNotWaitForTheTimeLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		deaf := Job{Name: "compact", AtStart: true, First: time.Hour, Every: time.Hour, Timeout: time.Hour,
			Run: func(context.Context) error { <-release; return nil }}
		stop := Start(context.Background(), slog.New(slog.DiscardHandler), Lane{Name: "database", Jobs: []Job{deaf}})

		defer close(release)

		synctest.Wait() // the pass runs

		began := time.Now()

		stop()

		if waited := time.Since(began); waited != timeoutGrace {
			t.Errorf("stopping took %v, want timeoutGrace, %v", waited, timeoutGrace)
		}
	})
}

// A pass left running past its limit is waited for when the lane stops, and its error is logged.
func TestStopCollectsAPassLeftRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var (
			finished atomic.Bool
			output   bytes.Buffer
		)

		release := make(chan struct{})
		stuck := Job{Name: "compact", AtStart: true, First: time.Hour, Every: time.Hour, Timeout: 10 * time.Millisecond,
			Run: func(context.Context) error {
				<-release
				finished.Store(true)

				return errors.New("disk full")
			}}
		stop := Start(context.Background(), slog.New(slog.NewTextHandler(&output, nil)), Lane{Name: "database", Jobs: []Job{stuck}})

		time.Sleep(stuck.Timeout + timeoutGrace + time.Millisecond)
		synctest.Wait()

		if !strings.Contains(output.String(), "still runs past its time limit") {
			t.Errorf("the pass was not left running at its limit:\n%s", output.String())
		}

		go func() { time.Sleep(timeoutGrace / 2); close(release) }()

		began := time.Now()

		stop()

		if waited := time.Since(began); !finished.Load() || waited != timeoutGrace/2 {
			t.Errorf("stopping did not wait for the pass left running: %v, finished %v", waited, finished.Load())
		}

		if !strings.Contains(output.String(), `"background job failed"`) || !strings.Contains(output.String(), "disk full") {
			t.Errorf("the error of the pass left running was not logged:\n%s", output.String())
		}
	})
}

// A pass that panics (on a damaged record, say) is logged with its stack as a
// failed pass; the process and the lane go on, so a job that panics at every
// start cannot keep the server down.
func TestPanickingPassIsLogged(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var (
			output   bytes.Buffer
			compacts atomic.Int32
		)

		lane := Lane{Name: "database", Jobs: []Job{
			{Name: "size check", AtStart: true, First: time.Hour, Every: time.Hour,
				Run: func(context.Context) error { panic("index out of range") }},
			{Name: "compact", AtStart: true, First: time.Hour, Every: time.Hour,
				Run: func(context.Context) error { compacts.Add(1); return nil }},
		}}
		stop := Start(context.Background(), slog.New(slog.NewTextHandler(&output, nil)), lane)

		synctest.Wait()
		stop()

		if count := compacts.Load(); count != 1 {
			t.Errorf("%d passes of the job after the panic, want 1", count)
		}

		logged := output.String()

		if !strings.Contains(logged, `"background job failed"`) || !strings.Contains(logged, `job="size check"`) ||
			!strings.Contains(logged, "index out of range") || !strings.Contains(logged, "background_test.go") {
			t.Errorf("the panic was not logged with its stack:\n%s", logged)
		}
	})
}

// A long pass that returns ErrYielded once another job is Waiting lets that job
// run, then goes on right after it.
func TestPassYieldsToAWokenJob(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		record := newRecorder()
		wake := make(chan struct{}, 1)
		steps := 0 // the passes of long run one after another

		long := Job{Name: "long", First: 10 * time.Millisecond, Every: time.Hour, Run: func(ctx context.Context) error {
			record.add("%s> %v", "long")

			defer record.add("<%s %v", "long")

			for done := 0; steps < 20; done++ {
				if done > 0 && Waiting(ctx) {
					return ErrYielded
				}

				time.Sleep(10 * time.Millisecond)

				steps++
			}

			return nil
		}}
		check := record.job("check", false, time.Hour, time.Hour, 0)
		check.Wake = wake
		stop := Start(context.Background(), slog.New(slog.DiscardHandler), Lane{Name: "database", Jobs: []Job{long, check}})

		time.Sleep(65 * time.Millisecond) // within the long pass's sixth step

		wake <- struct{}{}

		time.Sleep(time.Second)
		stop()

		want := []string{"long> 10ms", "<long 70ms", "check> 70ms", "<check 70ms", "long> 70ms", "<long 210ms"}

		if passes := record.list(); !slices.Equal(passes, want) {
			t.Errorf("passes %v, want %v", passes, want)
		}

		if Waiting(context.Background()) {
			t.Error("waiting outside a lane")
		}
	})
}
