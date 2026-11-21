package bullmq

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// goSchedule mirrors RedisDistributedTransactionStorage.schedule of
// workflow-engine-redis (testdata/interop.js "schedule").
func goSchedule(ctx context.Context, q *Queue, jobID string, schedulerOptions *Obj, startDate int64) (*Job, error) {
	repeat := NewObj("limit", mustGet(schedulerOptions, "numberOfExecutions"))
	if cron, ok := schedulerOptions.Get("cron"); ok {
		repeat.Set("pattern", cron)
	} else {
		repeat.Set("every", mustGet(schedulerOptions, "interval")).Set("startDate", startDate)
	}
	return q.UpsertJobScheduler(ctx, "schedule_"+jobID, repeat, JobTemplate{
		Name: "schedule",
		Data: NewObj("jobId", jobID, "schedulerOptions", schedulerOptions),
		Opts: NewObj("removeOnComplete", NewObj("age", 86400, "count", 1000), "removeOnFail", NewObj("age", 604800, "count", 5000)),
	})
}

// TestJobSchedulerMatchesNode: the job schedulers (interval and cron) and
// their first job written by Go and Node.js are identical.
func TestJobSchedulerMatchesNode(t *testing.T) {
	c, url := testRedis(t)
	ctx := context.Background()
	cleanPrefix(t, c, "sch-node")
	cleanPrefix(t, c, "sch-go")
	start := (time.Now().UnixMilli()/3600000 + 1) * 3600000
	interval := map[string]any{"interval": 3600000, "concurrency": "forbid"}
	cron := map[string]any{"cron": "*/5 * * * *", "numberOfExecutions": 3}
	res := nodeRun(t, url, "schedule", map[string]any{"queue": "jobs", "prefix": "sch-node", "jobId": "wf-interval", "schedulerOptions": interval, "startDate": start})
	nodeRun(t, url, "schedule", map[string]any{"queue": "jobs", "prefix": "sch-node", "jobId": "wf-cron", "schedulerOptions": cron})
	q := NewQueue(ctx, "jobs", c, QueueOptions{Prefix: "sch-go"})
	job, err := goSchedule(ctx, q, "wf-interval", ObjFromMap(interval), start)
	if err != nil {
		t.Fatal(err)
	}
	if job.ID != res["id"] {
		t.Fatalf("job id %s != %v", job.ID, res["id"])
	}
	if _, err := goSchedule(ctx, q, "wf-cron", ObjFromMap(cron), 0); err != nil {
		t.Fatal(err)
	}
	compareSnapshots(t, "sch-node", "sch-go", c)

	// Node reads the schedulers written by Go like its own
	nodeView := nodeRun(t, url, "scheduler", map[string]any{"queue": "jobs", "prefix": "sch-node", "id": "schedule_wf-cron"})
	goView := nodeRun(t, url, "scheduler", map[string]any{"queue": "jobs", "prefix": "sch-go", "id": "schedule_wf-cron"})
	if nb, gb := mustJSON(nodeView), mustJSON(goView); nb != gb {
		t.Fatalf("schedulers differ\n%s\n%s", nb, gb)
	}
	s, err := q.GetJobScheduler(ctx, "schedule_wf-interval")
	if err != nil || s == nil || s.Every != 3600000 || s.StartDate != start || s.IterationCount != 1 || s.Name != "schedule" {
		t.Fatalf("scheduler %+v %v", s, err)
	}
	if ok, err := q.RemoveJobScheduler(ctx, "schedule_wf-interval"); err != nil || !ok {
		t.Fatalf("remove %v %v", ok, err)
	}
	nodeRun(t, url, "unschedule", map[string]any{"queue": "jobs", "prefix": "sch-node", "id": "schedule_wf-interval"})
	compareSnapshots(t, "sch-node", "sch-go", c)
}

// TestJobSchedulerIterationsInterop: a scheduler written by Go is iterated
// by a Node.js worker and then by a Go worker (each fetched job adds the
// next one), and the reverse.
func TestJobSchedulerIterationsInterop(t *testing.T) {
	c, url := testRedis(t)
	ctx := context.Background()
	for _, tc := range []struct{ prefix, writer string }{{"sch-it-go", "go"}, {"sch-it-node", "node"}} {
		t.Run(tc.writer, func(t *testing.T) {
			cleanPrefix(t, c, tc.prefix)
			opts := map[string]any{"interval": 400}
			start := time.Now().UnixMilli() + 200
			q := NewQueue(ctx, "jobs", c, QueueOptions{Prefix: tc.prefix})
			if tc.writer == "go" {
				if _, err := goSchedule(ctx, q, "wf", ObjFromMap(opts), start); err != nil {
					t.Fatal(err)
				}
			} else {
				nodeRun(t, url, "schedule", map[string]any{"queue": "jobs", "prefix": tc.prefix, "jobId": "wf", "schedulerOptions": opts, "startDate": start})
			}
			res := nodeRun(t, url, "consume", map[string]any{"queue": "jobs", "prefix": tc.prefix, "count": 2})
			processed := res["processed"].([]any)
			var ids []string
			for _, p := range processed {
				m := p.(map[string]any)
				ids = append(ids, m["id"].(string))
				if m["repeatJobKey"] != "schedule_wf" {
					t.Fatalf("node processed %v", m)
				}
			}
			var mu sync.Mutex
			done := make(chan struct{})
			w := NewWorker("jobs", c, func(ctx context.Context, j *Job) (any, error) {
				mu.Lock()
				defer mu.Unlock()
				ids = append(ids, j.ID)
				if len(ids) == 4 {
					close(done)
				}
				return nil, nil
			}, WorkerOptions{Prefix: tc.prefix, DrainDelay: 0.2})
			w.Run(ctx)
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatalf("timeout, ids %v", ids)
			}
			w.Close()
			var prev int64
			for i, id := range ids {
				parts := strings.Split(id, ":")
				if len(parts) != 3 || parts[0] != "repeat" || parts[1] != "schedule_wf" {
					t.Fatalf("job id %s", id)
				}
				ms, _ := strconv.ParseInt(parts[2], 10, 64)
				if i > 0 && ms-prev != 400 {
					t.Fatalf("iterations %v", ids)
				}
				prev = ms
			}
			s, err := q.GetJobScheduler(ctx, "schedule_wf")
			if err != nil || s == nil || s.IterationCount < 5 {
				t.Fatalf("scheduler %+v %v", s, err)
			}
			_, _ = q.RemoveJobScheduler(ctx, "schedule_wf")
		})
	}
}

// addLegacyRepeatable writes a repeatable job like bullmq 5.13 did for
// queue.add(name, data, { repeat: { every, key }, ...opts }) (commands of
// testdata/bullmq-5.13.0): the repeat entry, its hash and the delayed job
// of the next iteration.
func addLegacyRepeatable(t *testing.T, ctx context.Context, c redis.UniversalClient, q *Queue, key, name string, every int64, data *Obj) string {
	t.Helper()
	read := func(f string) *redis.Script {
		b, err := os.ReadFile("testdata/bullmq-5.13.0/" + f)
		if err != nil {
			t.Fatal(err)
		}
		return redis.NewScript(string(b))
	}
	now := time.Now().UnixMilli()
	next := (now/every + 1) * every
	concat := name + "::::" + strconv.FormatInt(every, 10)
	if err := read("addRepeatableJob-2.lua").Run(ctx, c, []string{q.keys["repeat"], q.keys["delayed"]},
		next, pack(NewObj("name", name, "endDate", nil, "tz", nil, "pattern", nil, "every", every)), concat, key, q.ToKey("")).Err(); err != nil {
		t.Fatal(err)
	}
	jobID := "repeat:" + key + ":" + strconv.FormatInt(next, 10)
	opts := NewObj("attempts", 0, "delay", next-now, "repeat", NewObj("offset", nil, "every", every, "key", key, "pattern", nil, "count", 1),
		"jobId", jobID, "timestamp", now, "prevMillis", next, "removeOnComplete", NewObj("age", 86400, "count", 1000))
	data2, _ := jsonStringify(data)
	if err := read("addDelayedJob-6.lua").Run(ctx, c, []string{q.keys["marker"], q.keys["meta"], q.keys["id"], q.keys["delayed"], q.keys["completed"], q.keys["events"]},
		pack([]any{q.ToKey(""), jobID, name, now, nil, nil, nil, nil, key, nil}), string(data2), pack(opts)).Err(); err != nil {
		t.Fatal(err)
	}
	return jobID
}

// TestLegacyRepeatableTakeover: upsertJobScheduler with the key of a
// bullmq 5 repeatable job (workflow schedules: schedule_<id>) replaces it
// and its pending run, in Go like in Node.js.
func TestLegacyRepeatableTakeover(t *testing.T) {
	c, url := testRedis(t)
	ctx := context.Background()
	cleanPrefix(t, c, "leg-node")
	cleanPrefix(t, c, "leg-go")
	data := NewObj("jobId", "wf", "schedulerOptions", NewObj("interval", 3600000))
	gq := NewQueue(ctx, "jobs", c, QueueOptions{Prefix: "leg-go"})
	nq := NewQueue(ctx, "jobs", c, QueueOptions{Prefix: "leg-node"})
	legacyID := addLegacyRepeatable(t, ctx, c, gq, "schedule_wf", "schedule", 3600000, data)
	addLegacyRepeatable(t, ctx, c, nq, "schedule_wf", "schedule", 3600000, data)
	start := (time.Now().UnixMilli()/3600000 + 1) * 3600000
	nodeRun(t, url, "schedule", map[string]any{"queue": "jobs", "prefix": "leg-node", "jobId": "wf", "schedulerOptions": map[string]any{"interval": 3600000}, "startDate": start})
	job, err := goSchedule(ctx, gq, "wf", NewObj("interval", 3600000), start)
	if err != nil {
		t.Fatal(err)
	}
	if job.ID != legacyID {
		// the pending run is replaced by the scheduler's own, same millis
		t.Fatalf("job id %s, legacy %s", job.ID, legacyID)
	}
	compareSnapshots(t, "leg-node", "leg-go", c)
	if ok, _ := gq.IsJobScheduler(ctx, "schedule_wf"); !ok {
		t.Fatal("not a job scheduler")
	}
}

func TestHasLegacyRepeatableKeyShape(t *testing.T) {
	for key, want := range map[string]bool{
		"schedule_wf":                          false,
		"cleaner:clear-expired-executions":     false,
		"schedule:::1800000":                   false,
		"schedule::::1800000":                  true,
		"schedule:id:1700000000000::* * * * *": true,
		"schedule:id:x::1000":                  false,
		"a:b:c:d:":                             false,
	} {
		if got := HasLegacyRepeatableKeyShape(key); got != want {
			t.Errorf("%q: %v", key, got)
		}
	}
}

func mustJSON(v any) string {
	b, _ := jsonStringify(v)
	return string(b)
}
