package utils

import (
	"context"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/hitkey-io/medusago/packages/core/utils/src/ioredis"
	"github.com/hitkey-io/medusago/packages/core/workflows-sdk/src/utils/composer"
)

// The storage tests need a Redis server (MEDUSA_TEST_REDIS_URL); the queues
// use the prefix "wfmig" and are removed afterwards.

func testStorage(t *testing.T) (*RedisDistributedTransactionStorage, *redis.Client) {
	t.Helper()
	url := os.Getenv("MEDUSA_TEST_REDIS_URL")
	if url == "" {
		t.Skip("MEDUSA_TEST_REDIS_URL not set")
	}
	opt, _ := redis.ParseURL(url)
	rc := redis.NewClient(opt)
	clean := func() {
		if keys := rc.Keys(context.Background(), "wfmig:*").Val(); len(keys) > 0 {
			rc.Del(context.Background(), keys...)
		}
	}
	clean()
	t.Cleanup(func() { clean(); _ = rc.Close() })
	client := ioredis.New(url, nil)
	worker := ioredis.New(url, map[string]any{"maxRetriesPerRequest": nil})
	t.Cleanup(func() { _ = client.Close(); _ = worker.Close() })
	prefix := map[string]any{"prefix": "wfmig"}
	s := NewRedisDistributedTransactionStorage(context.Background(), StorageOptions{
		Client: client, WorkerClient: worker, QueueName: "medusa-workflows", JobQueueName: "medusa-workflows-jobs",
		MainQueueOptions: prefix, JobQueueOptions: prefix, CleanerQueueOptions: prefix, IsWorkerMode: true,
	})
	return s, rc
}

// addLegacyRepeatable writes what bullmq 5 left for a repeatable job: the
// repeat entry and hash, and the delayed job of its next run.
func addLegacyRepeatable(t *testing.T, rc *redis.Client, queue, key string, every int64) string {
	t.Helper()
	ctx := context.Background()
	q := "wfmig:" + queue + ":"
	next := (time.Now().UnixMilli()/every + 1) * every
	jobID := "repeat:" + key + ":" + strconv.FormatInt(next, 10)
	rc.ZAdd(ctx, q+"repeat", redis.Z{Score: float64(next), Member: key})
	rc.HSet(ctx, q+"repeat:"+key, "name", "schedule", "every", every)
	addLegacyJob(t, rc, queue, jobID, next, "rjk", key)
	return jobID
}

func addLegacyJob(t *testing.T, rc *redis.Client, queue, jobID string, at int64, extra ...any) {
	t.Helper()
	ctx := context.Background()
	q := "wfmig:" + queue + ":"
	now := time.Now().UnixMilli()
	fields := append([]any{"name", "schedule", "data", "{}", "opts", `{"attempts":0,"delay":1}`, "timestamp", now, "delay", at - now, "priority", 0}, extra...)
	rc.HSet(ctx, q+jobID, fields...)
	rc.ZAdd(ctx, q+"delayed", redis.Z{Score: float64(at * 0x1000), Member: jobID})
}

func members(rc *redis.Client, key string) []string {
	m := rc.ZRange(context.Background(), key, 0, -1).Val()
	sort.Strings(m)
	return m
}

// TestStartupMigratesLegacySchedules: on start the repeatable jobs of the
// main queue and the cleaner's legacy repeatable job (and their pending
// runs) are removed and the cleaner becomes a job scheduler; scheduling a
// workflow takes its legacy repeatable job over.
func TestStartupMigratesLegacySchedules(t *testing.T) {
	s, rc := testStorage(t)
	ctx := context.Background()
	addLegacyRepeatable(t, rc, "medusa-workflows", "schedule_old", 3600000)
	legacyTimeout := "step_timeout:wf:tx:step"
	addLegacyJob(t, rc, "medusa-workflows", legacyTimeout, time.Now().UnixMilli()+3600000)
	addLegacyRepeatable(t, rc, "workflows-cleaner", "0b6f2c2ad9b9b0f6c6e3a7d0e5e1f0a1", ThirtyMinutesInMs)
	legacySchedule := addLegacyRepeatable(t, rc, "medusa-workflows-jobs", "schedule_wf", 3600000)

	if err := s.OnApplicationStart(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.OnApplicationShutdown)
	if err := s.Schedule("wf", composer.SchedulerOptions{Interval: 3600000}); err != nil {
		t.Fatal(err)
	}

	if m := members(rc, "wfmig:medusa-workflows:repeat"); len(m) != 0 {
		t.Fatalf("main repeat %v", m)
	}
	if m := members(rc, "wfmig:medusa-workflows:delayed"); strings.Join(m, ",") != legacyTimeout {
		t.Fatalf("main delayed %v", m)
	}
	if m := members(rc, "wfmig:workflows-cleaner:repeat"); strings.Join(m, ",") != RepeatableClearerJobID {
		t.Fatalf("cleaner repeat %v", m)
	}
	boundary := strconv.FormatInt(getNextIntervalStart(ThirtyMinutesInMs), 10)
	if m := members(rc, "wfmig:workflows-cleaner:delayed"); strings.Join(m, ",") != "repeat:clear-expired-executions:"+boundary {
		t.Fatalf("cleaner delayed %v", m)
	}
	if ic := rc.HGet(ctx, "wfmig:workflows-cleaner:repeat:"+RepeatableClearerJobID, "ic").Val(); ic != "1" {
		t.Fatalf("cleaner scheduler ic %q", ic)
	}
	if m := members(rc, "wfmig:medusa-workflows-jobs:repeat"); strings.Join(m, ",") != "schedule_wf" {
		t.Fatalf("jobs repeat %v", m)
	}
	// the pending run of the legacy repeatable job is replaced by the
	// scheduler's (same millis)
	if m := members(rc, "wfmig:medusa-workflows-jobs:delayed"); strings.Join(m, ",") != legacySchedule {
		t.Fatalf("jobs delayed %v, legacy %s", m, legacySchedule)
	}
	opts := rc.HGet(ctx, "wfmig:medusa-workflows-jobs:"+legacySchedule, "opts").Val()
	if !strings.Contains(opts, `"repeatJobKey":"schedule_wf"`) {
		t.Fatalf("scheduled job opts %s", opts)
	}
	if ic := rc.HGet(ctx, "wfmig:medusa-workflows-jobs:repeat:schedule_wf", "ic").Val(); ic != "1" {
		t.Fatalf("schedule ic %q", ic)
	}

	// step timeout jobs use "|" ids; the legacy ":" one is still cleared
	job := composer.StepTimeoutJob{WorkflowID: "wf", TransactionID: "tx", StepID: "step", Seconds: 60}
	if err := s.ScheduleStepTimeout(ctx, job); err != nil {
		t.Fatal(err)
	}
	if rc.Exists(ctx, "wfmig:medusa-workflows:step_timeout|wf|tx|step").Val() != 1 {
		t.Fatal("step timeout job not added with a | id")
	}
	if err := s.ClearStepTimeout(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearStepTimeout(ctx, job); err != nil {
		t.Fatal(err)
	}
	if m := members(rc, "wfmig:medusa-workflows:delayed"); len(m) != 0 {
		t.Fatalf("main delayed after clear %v", m)
	}

	if err := s.Remove("wf"); err != nil {
		t.Fatal(err)
	}
	if m := members(rc, "wfmig:medusa-workflows-jobs:repeat"); len(m) != 0 {
		t.Fatalf("jobs repeat after remove %v", m)
	}
	if m := members(rc, "wfmig:medusa-workflows-jobs:delayed"); len(m) != 0 {
		t.Fatalf("jobs delayed after remove %v", m)
	}
}
