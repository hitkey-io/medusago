package bullmq

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	cronparser "github.com/hitkey-io/medusago/packages/core/utils/src/cron-parser"
)

// LegacyRepeatableJobsMigrationURL mirrors LEGACY_REPEATABLE_JOBS_MIGRATION_URL.
const LegacyRepeatableJobsMigrationURL = "https://docs.bullmq.io/guide/migrations/migrate-from-v5-to-v6"

// isNumericSegment mirrors isNumericSegment: key[from:to] is only ASCII
// digits.
func isNumericSegment(key string, from, to int) bool {
	if from >= to {
		return false
	}
	for i := from; i < to; i++ {
		if key[i] < '0' || key[i] > '9' {
			return false
		}
	}
	return true
}

// HasLegacyRepeatableKeyShape mirrors hasLegacyRepeatableKeyShape: the key
// of a bullmq 5 repeatable job (name:id:endDate:tz:<cron|every>).
func HasLegacyRepeatableKeyShape(key string) bool {
	colons := make([]int, 0, 4)
	for i := 0; i < len(key) && len(colons) < 4; i++ {
		if key[i] == ':' {
			colons = append(colons, i)
		}
	}
	if len(colons) < 4 {
		return false
	}
	second, third, fourth := colons[1], colons[2], colons[3]
	// endDate can be empty or numeric in legacy keys.
	if second+1 < third && !isNumericSegment(key, second+1, third) {
		return false
	}
	suffixStart := fourth + 1
	if suffixStart >= len(key) {
		return false
	}
	if strings.Contains(key[suffixStart:], " ") {
		return true
	}
	return isNumericSegment(key, suffixStart, len(key))
}

// legacyRepeatableJobError mirrors getLegacyRepeatableJobError.
func legacyRepeatableJobError(key string) error {
	return fmt.Errorf("Legacy repeatable job metadata is not supported in BullMQ v6 (key: %q). Migrate legacy repeatable jobs to Job Schedulers before upgrading. See %s",
		key, LegacyRepeatableJobsMigrationURL)
}

// JobTemplate mirrors the jobTemplate of upsertJobScheduler: { name, data,
// opts }.
type JobTemplate struct {
	// Name defaults to the job scheduler id.
	Name string
	// Data defaults to {}.
	Data any
	Opts *Obj
}

// UpsertJobScheduler mirrors queue.upsertJobScheduler(jobSchedulerId,
// repeatOpts, jobTemplate): it creates or updates the job scheduler (the
// sorted set <prefix>:<queue>:repeat and the hash repeat:<id>) and adds
// its next job (repeat:<id>:<millis>). repeatOpts is a RepeatOptions
// object ({ pattern | every, limit, startDate, endDate, tz, offset,
// immediately }) whose key order is kept like the JavaScript object: the
// packed options decide the key order of the stored job options. A legacy
// repeatable job stored under the same key (bullmq 5, "key" repeat option)
// is taken over by the command: its pending run is replaced.
func (q *Queue) UpsertJobScheduler(ctx context.Context, jobSchedulerID string, repeatOpts *Obj, template JobTemplate) (*Job, error) {
	if ed, ok := repeatOpts.Get("endDate"); ok && truthy(ed) {
		if ms, ok := dateMillis(ed); ok && ms < time.Now().UnixMilli() {
			return nil, errors.New("End date must be greater than current timestamp")
		}
	}
	name := template.Name
	if name == "" {
		name = jobSchedulerID
	}
	data := template.Data
	if data == nil {
		data = NewObj()
	}
	opts := q.defaultJobOptions().Assign(template.Opts)
	return q.upsertJobScheduler(ctx, jobSchedulerID, repeatOpts.Clone().Set("count", nil), name, data, opts, true, "")
}

// RemoveJobScheduler mirrors queue.removeJobScheduler(jobSchedulerId):
// true when the scheduler (or legacy repeatable job) existed. Its pending
// delayed job is removed too.
func (q *Queue) RemoveJobScheduler(ctx context.Context, jobSchedulerID string) (bool, error) {
	v, err := runCommand(ctx, q.client, "removeJobScheduler", q.keys["repeat"], q.keys["delayed"], q.keys["events"], jobSchedulerID, q.ToKey("")).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return false, err
	}
	n, _ := replyInt(v)
	return n == 0, nil
}

// IsJobScheduler mirrors isJobScheduler: the scheduler hash has an "ic"
// field (legacy repeatable jobs never write it).
func (q *Queue) IsJobScheduler(ctx context.Context, id string) (bool, error) {
	return q.client.HExists(ctx, q.keys["repeat"]+":"+id, "ic").Result()
}

// JobSchedulerJSON mirrors the JobSchedulerJson of getJobScheduler.
type JobSchedulerJSON struct {
	Key            string
	Name           string
	Next           *int64
	IterationCount int64
	Limit          int64
	StartDate      int64
	EndDate        int64
	TZ             string
	Pattern        string
	Every          int64
	Offset         int64
	// TemplateData and TemplateOpts are the stored template (data parsed,
	// opts decoded with the long option names).
	TemplateData any
	TemplateOpts *Obj
}

// GetJobScheduler mirrors queue.getJobScheduler(id): nil when there is no
// scheduler; an error for a legacy repeatable job key.
func (q *Queue) GetJobScheduler(ctx context.Context, id string) (*JobSchedulerJSON, error) {
	v, err := runCommand(ctx, q.client, "getJobScheduler", q.keys["repeat"], id).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	arr, _ := v.([]any)
	raw := map[string]string{}
	var next *int64
	if len(arr) > 0 {
		fields, _ := arr[0].([]any)
		for i := 0; i+1 < len(fields); i += 2 {
			raw[argString(fields[i])] = argString(fields[i+1])
		}
	}
	if len(arr) > 1 && arr[1] != nil {
		if n, err := strconv.ParseInt(leadingInt(argString(arr[1])), 10, 64); err == nil {
			next = &n
		}
	}
	return transformSchedulerData(id, raw, next)
}

// transformSchedulerData mirrors transformSchedulerData.
func transformSchedulerData(key string, raw map[string]string, next *int64) (*JobSchedulerJSON, error) {
	if len(raw) > 0 {
		atoi := func(s string) int64 { n, _ := strconv.ParseInt(leadingInt(s), 10, 64); return n }
		s := &JobSchedulerJSON{Key: key, Name: raw["name"], Next: next, TZ: raw["tz"], Pattern: raw["pattern"]}
		s.IterationCount = atoi(raw["ic"])
		s.Limit = atoi(raw["limit"])
		s.StartDate = atoi(raw["startDate"])
		s.EndDate = atoi(raw["endDate"])
		s.Every = atoi(raw["every"])
		s.Offset = atoi(raw["offset"])
		if raw["data"] != "" {
			s.TemplateData, _ = parseJSON([]byte(raw["data"]))
		}
		if raw["opts"] != "" {
			s.TemplateOpts = optsFromJSON(raw["opts"])
		}
		return s, nil
	}
	if HasLegacyRepeatableKeyShape(key) {
		return nil, legacyRepeatableJobError(key)
	}
	return nil, nil
}

// upsertJobScheduler mirrors JobScheduler.upsertJobScheduler(jobSchedulerId,
// repeatOpts, jobName, jobData, opts, { override, producerId }).
func (q *Queue) upsertJobScheduler(ctx context.Context, jobSchedulerID string, repeatOpts *Obj, jobName string, jobData any, opts *Obj, override bool, producerID string) (*Job, error) {
	every, _ := repeatOpts.Get("every")
	limit, _ := repeatOpts.Get("limit")
	pattern, _ := repeatOpts.Get("pattern")
	offset, _ := repeatOpts.Get("offset")
	if truthy(pattern) && truthy(every) {
		return nil, errors.New("Both .pattern and .every options are defined for this repeatable job")
	}
	if !truthy(pattern) && !truthy(every) {
		return nil, errors.New("Either .pattern or .every options must be defined for this repeatable job")
	}
	if truthy(mustGet(repeatOpts, "immediately")) && truthy(mustGet(repeatOpts, "startDate")) {
		return nil, errors.New("Both .immediately and .startDate options are defined for this repeatable job")
	}
	if _, ok := opts.Get("debounce"); ok {
		return nil, errors.New("Debounce option has been removed. Use deduplication option instead")
	}
	// the iteration limit of the scheduler
	iterationCount := 1.0
	if c := mustGet(repeatOpts, "count"); truthy(c) {
		iterationCount = toNumber(c) + 1
	}
	if limit != nil && iterationCount > toNumber(limit) {
		return nil, nil
	}
	// the end date of the scheduler
	now := time.Now().UnixMilli()
	endDate, _ := repeatOpts.Get("endDate")
	if truthy(endDate) {
		if ms, ok := dateMillis(endDate); ok && now > ms {
			return nil, nil
		}
	}
	prevMillis := int64(0)
	if pm := mustGet(opts, "prevMillis"); truthy(pm) {
		prevMillis = int64(toNumber(pm))
	}
	if prevMillis > now {
		now = prevMillis
	}
	filtered := repeatOpts.Clone()
	filtered.Delete("immediately")
	var newOffset any
	if truthy(every) && truthy(offset) {
		newOffset = offset
	}
	// nextMillis stays undefined (nil) for "every": the command computes it.
	var nextMillis any
	if truthy(pattern) {
		next, ok, err := defaultRepeatStrategy(now, repeatOpts)
		if err != nil {
			return nil, err
		}
		if ok {
			if next < now {
				next = now
			}
			nextMillis = next
		}
	}
	if !truthy(nextMillis) && !truthy(every) {
		return nil, nil
	}
	mergedOpts := getNextJobOpts(nextMillis, jobSchedulerID, opts.Clone().Set("repeat", filtered).Set("telemetry", nil), iterationCount, newOffset)
	dataJSON, err := jsonStringify(jobData)
	if err != nil {
		return nil, err
	}
	producerKey := ""
	if producerID != "" {
		producerKey = q.ToKey(producerID)
	}
	if override {
		if n, ok := nextMillis.(int64); ok && n < now {
			nextMillis = now
		}
		var startDate, endMillis any
		if sd := mustGet(repeatOpts, "startDate"); truthy(sd) {
			if ms, ok := dateMillis(sd); ok {
				startDate = ms
			}
		}
		if truthy(endDate) {
			if ms, ok := dateMillis(endDate); ok {
				endMillis = ms
			}
		}
		tz, _ := repeatOpts.Get("tz")
		schedulerOpts := NewObj("name", jobName, "startDate", startDate, "endDate", endMillis, "tz", tz, "pattern", pattern, "every", every,
			"limit", limit, "offset", newOffset)
		v, err := runCommand(ctx, q.client, "addJobScheduler", q.keys["repeat"], q.keys["delayed"], q.keys["wait"], q.keys["paused"], q.keys["meta"],
			q.keys["prioritized"], q.keys["marker"], q.keys["id"], q.keys["events"], q.keys["pc"], q.keys["active"],
			nextMillis, pack(schedulerOpts), jobSchedulerID, string(dataJSON), pack(optsAsJSON(opts)), pack(optsAsJSON(mergedOpts)),
			time.Now().UnixMilli(), q.ToKey(""), producerKey).Result()
		if err != nil && !errors.Is(err, redis.Nil) {
			return nil, err
		}
		if n, ok := v.(int64); ok && n < 0 {
			return nil, finishedError(n, "", "", "addJobScheduler", "")
		}
		arr, _ := v.([]any)
		if len(arr) < 2 {
			return nil, nil
		}
		jobID := argString(arr[0])
		delay, _ := replyInt(arr[1])
		job := newJob(q, jobName, jobData, mergedOpts.Clone().Set("delay", delay), jobID)
		job.ID = jobID
		return job, nil
	}
	v, err := runCommand(ctx, q.client, "updateJobScheduler", q.keys["repeat"], q.keys["delayed"], q.keys["wait"], q.keys["paused"], q.keys["meta"],
		q.keys["prioritized"], q.keys["marker"], q.keys["id"], q.keys["events"], q.keys["pc"], producerKey, q.keys["active"],
		nextMillis, jobSchedulerID, string(dataJSON), pack(optsAsJSON(mergedOpts)), time.Now().UnixMilli(), q.ToKey(""), producerID).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	jobID := argString(v)
	if jobID == "" {
		return nil, nil
	}
	job := newJob(q, jobName, jobData, mergedOpts, jobID)
	job.ID = jobID
	return job, nil
}

// getNextJobOpts mirrors getNextJobOpts. nextMillis is nil (undefined) for
// an "every" scheduler: the job id is then "repeat:<id>:undefined" and the
// delay NaN, which the command replaces.
func getNextJobOpts(nextMillis any, jobSchedulerID string, opts *Obj, currentCount float64, offset any) *Obj {
	now := time.Now().UnixMilli()
	jobID := "repeat:" + jobSchedulerID + ":" + jsString(nextMillis)
	var delay any = math.NaN()
	if n, ok := nextMillis.(int64); ok {
		d := n + int64(toNumber(orZero(offset))) - now
		if d < 0 {
			d = 0
		}
		delay = d
	}
	merged := opts.Clone().Set("jobId", jobID).Set("delay", delay).Set("timestamp", now).Set("prevMillis", nextMillis).Set("repeatJobKey", jobSchedulerID)
	repeat := ObjFromMap(mustGet(opts, "repeat")).Clone()
	var startDate, endDate any
	if sd := mustGet(repeat, "startDate"); truthy(sd) {
		if ms, ok := dateMillis(sd); ok {
			startDate = ms
		}
	}
	if ed := mustGet(repeat, "endDate"); truthy(ed) {
		if ms, ok := dateMillis(ed); ok {
			endDate = ms
		}
	}
	merged.Set("repeat", repeat.Set("offset", offset).Set("count", currentCount).Set("startDate", startDate).Set("endDate", endDate))
	return merged
}

func orZero(v any) any {
	if v == nil {
		return 0
	}
	return v
}

// defaultRepeatStrategy mirrors defaultRepeatStrategy (cron patterns); ok
// false when there is no next iteration.
func defaultRepeatStrategy(millis int64, opts *Obj) (int64, bool, error) {
	pattern, _ := opts.Get("pattern")
	current := time.UnixMilli(millis)
	if sd, ok := opts.Get("startDate"); ok && truthy(sd) {
		if ms, ok := dateMillis(sd); ok && ms > millis {
			current = time.UnixMilli(ms)
		}
	}
	po := cronparser.Options{CurrentDate: current}
	if tz, ok := opts.Get("tz"); ok && truthy(tz) {
		po.TZ = jsString(tz)
	}
	if ed, ok := opts.Get("endDate"); ok && truthy(ed) {
		if ms, ok := dateMillis(ed); ok {
			po.EndDate = time.UnixMilli(ms)
		}
	}
	expr, err := cronparser.Parse(jsString(pattern), po)
	if err != nil {
		return 0, false, err
	}
	if truthy(mustGet(opts, "immediately")) {
		return time.Now().UnixMilli(), true, nil
	}
	next, err := expr.Next()
	if err != nil {
		return 0, false, nil
	}
	return next.UnixMilli(), true, nil
}

// GetNextMillis mirrors getNextMillis(millis, opts); ok false when there is
// no next iteration.
func GetNextMillis(millis int64, opts *Obj) (int64, bool, error) {
	pattern, _ := opts.Get("pattern")
	every := numOr(opts, "every", 0)
	if truthy(pattern) && every != 0 {
		return 0, false, errors.New("Both .pattern and .every options are defined for this repeatable job")
	}
	if every != 0 {
		next := math.Floor(float64(millis)/every) * every
		if !truthy(mustGet(opts, "immediately")) {
			next += every
		}
		return int64(next), true, nil
	}
	return defaultRepeatStrategy(millis, opts)
}

// scheduleNextIteration mirrors the scheduling part of
// worker.nextJobFromJobData: a job of a job scheduler adds the next
// iteration (updateJobScheduler, override false, the job as producer); a
// job of a legacy repeatable job is not scheduled any more (error).
func (q *Queue) scheduleNextIteration(ctx context.Context, job *Job) error {
	if job.RepeatJobKey == "" {
		return nil
	}
	legacyShape := HasLegacyRepeatableKeyShape(job.RepeatJobKey)
	isScheduler := !legacyShape
	if legacyShape {
		ok, err := q.IsJobScheduler(ctx, job.RepeatJobKey)
		if err != nil {
			return err
		}
		isScheduler = ok
	}
	if !isScheduler {
		return legacyRepeatableJobError(job.RepeatJobKey)
	}
	// most arguments are read from the scheduler itself
	repeat := ObjFromMap(mustGet(job.Opts, "repeat"))
	if repeat == nil {
		repeat = NewObj()
	}
	_, err := q.upsertJobScheduler(ctx, job.RepeatJobKey, repeat, job.Name, job.Data, job.Opts, false, job.ID)
	return err
}
