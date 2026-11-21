package bullmq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	mathrand "math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// PriorityLimit mirrors PRIORITY_LIMIT (2 ** 21 - 1).
const PriorityLimit = 1<<21 - 1

var optsDecodeMap = map[string]string{
	"de":   "deduplication",
	"fpof": "failParentOnFailure",
	"cpof": "continueParentOnFailure",
	"idof": "ignoreDependencyOnFailure",
	"kl":   "keepLogs",
	"rdof": "removeDependencyOnFailure",
}

var optsEncodeMap = func() map[string]string {
	out := map[string]string{}
	for k, v := range optsDecodeMap {
		out[v] = k
	}
	return out
}()

// Job mirrors bullmq's Job.
type Job struct {
	queue *Queue
	ID    string
	Name  string
	// Data is the job payload: the value given to Add, or the JSON.parse'd
	// payload of a job read from Redis (objects as *Obj).
	Data any
	// RawData is the stored JSON of the payload (read jobs).
	RawData         []byte
	Opts            *Obj
	Timestamp       int64
	Delay           int64
	AttemptsMade    int
	AttemptsStarted int
	ProcessedOn     int64
	FinishedOn      int64
	FailedReason    string
	Stacktrace      []string
	RepeatJobKey    string
	// DeduplicationID mirrors deduplicationId (opts.deduplication.id, or
	// the "deid" field of a stored job).
	DeduplicationID string
	// DeferredFailure mirrors deferredFailure ("defa"): a job that stalled
	// more than allowed fails without being processed.
	DeferredFailure string
	StalledCounter  int
	// Token is the lock token of a job fetched by a worker.
	Token string
}

// newJob mirrors the Job constructor (bullmq 6: opts = { attempts: 0,
// ...rest }, without the repeatJobKey).
func newJob(q *Queue, name string, data any, opts *Obj, id any) *Job {
	rest := opts.Clone()
	repeatJobKey, _ := rest.Get("repeatJobKey")
	rest.Delete("repeatJobKey")
	o := NewObj("attempts", 0).Assign(rest)
	j := &Job{queue: q, Name: name, Data: data, Opts: o}
	if s, ok := id.(string); ok {
		j.ID = s
	}
	if s, ok := repeatJobKey.(string); ok {
		j.RepeatJobKey = s
	}
	j.Delay = int64(numOr(o, "delay", 0))
	if ts, ok := opts.Get("timestamp"); ok && truthy(ts) {
		j.Timestamp = int64(toNumber(ts))
	} else {
		j.Timestamp = time.Now().UnixMilli()
	}
	backoff, _ := opts.Get("backoff")
	o.Set("backoff", normalizeBackoff(backoff))
	if d := ObjFromMap(mustGet(o, "deduplication")); d != nil {
		if id, ok := d.Get("id"); ok && id != nil {
			j.DeduplicationID = jsString(id)
		}
	}
	return j
}

// Queue returns the queue of the job.
func (j *Job) Queue() *Queue { return j.queue }

// optsAsJSON mirrors optsAsJSON (short keys; undefined values, nil here,
// are dropped).
func optsAsJSON(opts *Obj) *Obj {
	out := NewObj()
	for _, k := range opts.Keys() {
		v, _ := opts.Get(k)
		if v == nil {
			continue
		}
		if short, ok := optsEncodeMap[k]; ok {
			out.Set(short, v)
		} else {
			out.Set(k, v)
		}
	}
	return out
}

func optsFromJSON(raw string) *Obj {
	if raw == "" {
		raw = "{}"
	}
	v, err := parseJSON([]byte(raw))
	o, _ := v.(*Obj)
	if err != nil || o == nil {
		return NewObj()
	}
	out := NewObj()
	for _, k := range o.Keys() {
		val, _ := o.Get(k)
		if long, ok := optsDecodeMap[k]; ok {
			out.Set(long, val)
		} else {
			out.Set(k, val)
		}
	}
	return out
}

type commandArgs struct {
	command string
	args    []any
}

// validateOptions mirrors validateOptions.
func (j *Job) validateOptions(data []byte) error {
	if limit := numOr(j.Opts, "sizeLimit", 0); limit > 0 && float64(len(data)) > limit {
		return fmt.Errorf("The size of job %s exceeds the limit %s bytes", j.Name, formatNumber(limit))
	}
	var enabled []string
	for _, k := range []string{"removeDependencyOnFailure", "failParentOnFailure", "continueParentOnFailure", "ignoreDependencyOnFailure"} {
		if truthy(mustGet(j.Opts, k)) {
			enabled = append(enabled, k)
		}
	}
	if len(enabled) > 1 {
		return fmt.Errorf("The following options cannot be used together: %s", strings.Join(enabled, ", "))
	}
	if id, ok := mustGet(j.Opts, "jobId").(string); ok && id != "" {
		if n, err := strconv.ParseInt(leadingInt(id), 10, 64); err == nil && strconv.FormatInt(n, 10) == id {
			return errors.New("Custom Id cannot be integers")
		}
		// legacy repeatable job ids ("repeat:<key>:<millis>") are kept
		if strings.Contains(id, ":") && len(strings.Split(id, ":")) != 3 {
			return errors.New("Custom Id cannot contain :")
		}
	}
	if p := numOr(j.Opts, "priority", 0); p != 0 {
		if math.Trunc(p) != p {
			return errors.New("Priority should not be float")
		}
		if p > PriorityLimit {
			return fmt.Errorf("Priority should be between 0 and %d", PriorityLimit)
		}
	}
	if dedup := mustGet(j.Opts, "deduplication"); truthy(dedup) {
		if !truthy(mustGet(ObjFromMap(dedup), "id")) {
			return errors.New("Deduplication id must be provided")
		}
	}
	if _, ok := j.Opts.Get("debounce"); ok {
		return errors.New("Debounce option has been removed. Use deduplication option instead")
	}
	if b := ObjFromMap(mustGet(j.Opts, "backoff")); b != nil {
		if jitter, ok := b.Get("jitter"); ok {
			if f := toNumber(jitter); !math.IsNaN(f) && (f < 0 || f > 1) {
				return errors.New("Jitter should be between 0 and 1")
			}
		}
	}
	return nil
}

// jsNumber mirrors typeof v === "number".
func jsNumber(v any) (float64, bool) {
	switch v.(type) {
	case int, int64, int32, float64, float32, json.Number:
		return toNumber(v), true
	}
	return 0, false
}

// leadingInt mirrors the digits parseInt(s, 10) reads ("" when none).
func leadingInt(s string) string {
	i := 0
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		i++
	}
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return s[:i]
}

// addJobArgs mirrors Job.create / addJobToTransaction: the command and
// its arguments.
func (j *Job) addJobArgs() (commandArgs, error) {
	q := j.queue
	data := j.Data
	if data == nil {
		data = NewObj()
	}
	dataJSON, err := jsonStringify(data)
	if err != nil {
		return commandArgs{}, err
	}
	if err := j.validateOptions(dataJSON); err != nil {
		return commandArgs{}, err
	}
	var jobID any = ""
	if j.ID != "" {
		jobID = j.ID
	}
	var repeatJobKey, deduplicationKey any
	if j.RepeatJobKey != "" {
		repeatJobKey = j.RepeatJobKey
	}
	if j.DeduplicationID != "" {
		deduplicationKey = q.keys["de"] + ":" + j.DeduplicationID
	}
	// [prefix, custom id, name, timestamp, parentKey, parent dependencies
	// key, parent, repeat job key, deduplication key, defer parent release]
	packedArgs := pack([]any{q.ToKey(""), jobID, j.Name, j.Timestamp, nil, nil, nil, repeatJobKey, deduplicationKey, nil})
	packedOpts := pack(optsAsJSON(j.Opts))
	delay, isNumber := jsNumber(mustGet(j.Opts, "delay"))
	switch {
	case isNumber && delay > 0:
		return commandArgs{"addDelayedJob", []any{q.keys["marker"], q.keys["meta"], q.keys["id"], q.keys["delayed"], q.keys["completed"], q.keys["events"],
			packedArgs, string(dataJSON), packedOpts}}, nil
	case truthy(mustGet(j.Opts, "priority")):
		return commandArgs{"addPrioritizedJob", []any{q.keys["marker"], q.keys["meta"], q.keys["id"], q.keys["prioritized"], q.keys["delayed"],
			q.keys["completed"], q.keys["active"], q.keys["events"], q.keys["pc"], packedArgs, string(dataJSON), packedOpts}}, nil
	}
	return commandArgs{"addStandardJob", []any{q.keys["wait"], q.keys["paused"], q.keys["meta"], q.keys["id"], q.keys["completed"], q.keys["delayed"],
		q.keys["active"], q.keys["events"], q.keys["marker"], packedArgs, string(dataJSON), packedOpts}}, nil
}

// jobFromJSON mirrors Job.fromJSON over the job hash.
func jobFromJSON(q *Queue, raw map[string]string, jobID string) *Job {
	dataRaw := raw["data"]
	if dataRaw == "" {
		dataRaw = "{}"
	}
	data, _ := parseJSON([]byte(dataRaw))
	opts := optsFromJSON(raw["opts"])
	id := raw["id"]
	if id == "" {
		id = jobID
	}
	j := newJob(q, raw["name"], data, opts, id)
	j.RawData = []byte(dataRaw)
	j.Delay, _ = strconv.ParseInt(raw["delay"], 10, 64)
	j.Timestamp, _ = strconv.ParseInt(raw["timestamp"], 10, 64)
	j.FinishedOn, _ = strconv.ParseInt(raw["finishedOn"], 10, 64)
	j.ProcessedOn, _ = strconv.ParseInt(raw["processedOn"], 10, 64)
	if raw["rjk"] != "" {
		j.RepeatJobKey = raw["rjk"]
	}
	if raw["deid"] != "" {
		j.DeduplicationID = raw["deid"]
	}
	j.DeferredFailure = raw["defa"]
	j.StalledCounter, _ = strconv.Atoi(raw["stc"])
	j.FailedReason = raw["failedReason"]
	j.AttemptsStarted, _ = strconv.Atoi(raw["ats"])
	atm := raw["attemptsMade"]
	if atm == "" {
		atm = raw["atm"]
	}
	j.AttemptsMade, _ = strconv.Atoi(atm)
	if raw["stacktrace"] != "" {
		_ = json.Unmarshal([]byte(raw["stacktrace"]), &j.Stacktrace)
	}
	return j
}

// jobFromArray mirrors array2obj + fromJSON for a moveToActive reply.
func jobFromArray(q *Queue, arr []any, jobID string) *Job {
	raw := map[string]string{}
	for i := 0; i+1 < len(arr); i += 2 {
		raw[argString(arr[i])] = argString(arr[i+1])
	}
	return jobFromJSON(q, raw, jobID)
}

// DecodeData decodes the raw payload into v.
func (j *Job) DecodeData(v any) error {
	if j.RawData != nil {
		return json.Unmarshal(j.RawData, v)
	}
	b, err := jsonStringify(j.Data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// UpdateData mirrors job.updateData(data).
func (j *Job) UpdateData(ctx context.Context, data any) error {
	b, err := jsonStringify(data)
	if err != nil {
		return err
	}
	v, err := runCommand(ctx, j.queue.client, "updateData", j.queue.ToKey(j.ID), string(b)).Result()
	if err != nil {
		return err
	}
	if n, ok := v.(int64); ok && n < 0 {
		return finishedError(n, j.ID, "", "updateData", "")
	}
	j.Data = data
	j.RawData = b
	return nil
}

// Remove mirrors job.remove().
func (j *Job) Remove(ctx context.Context) error {
	n, err := j.queue.Remove(ctx, j.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("Job %s could not be removed because it is locked by another worker", j.ID)
	}
	return nil
}

func normalizeBackoff(backoff any) any {
	if backoff == nil {
		return nil
	}
	if f := toNumber(backoff); !math.IsNaN(f) && !math.IsInf(f, 0) {
		if _, isStr := backoff.(string); !isStr {
			return NewObj("type", "fixed", "delay", f)
		}
	}
	if !truthy(backoff) {
		return nil
	}
	return ObjFromMap(backoff)
}

// calculateBackoff mirrors Backoffs.calculate (builtin strategies, with
// jitter); ok false when there is no backoff.
func calculateBackoff(backoff any, attemptsMade int) (int64, bool, error) {
	b := ObjFromMap(backoff)
	if b == nil {
		return 0, false, nil
	}
	delay := numOr(b, "delay", 0)
	jitter := numOr(b, "jitter", 0)
	switch mustGet(b, "type") {
	case "fixed":
		if jitter > 0 {
			minDelay := delay * (1 - jitter)
			return int64(math.Floor(mathrand.Float64()*delay*jitter + minDelay)), true, nil
		}
		return int64(delay), true, nil
	case "exponential":
		maxDelay := math.Round(math.Pow(2, float64(attemptsMade-1)) * delay)
		if jitter > 0 {
			minDelay := maxDelay * (1 - jitter)
			return int64(math.Floor(mathrand.Float64()*maxDelay*jitter + minDelay)), true, nil
		}
		return int64(maxDelay), true, nil
	}
	return 0, false, fmt.Errorf("Unknown backoff strategy %v.\n      If a custom backoff strategy is used, specify it when the queue is created.", mustGet(b, "type"))
}

// getKeepJobs mirrors getKeepJobs.
func getKeepJobs(shouldRemove, workerKeepJobs any) any {
	if shouldRemove == nil {
		if workerKeepJobs != nil && truthy(workerKeepJobs) {
			return workerKeepJobs
		}
		return NewObj("count", -1)
	}
	switch x := shouldRemove.(type) {
	case bool:
		if x {
			return NewObj("count", 0)
		}
		return NewObj("count", -1)
	case *Obj, map[string]any:
		return ObjFromMap(x)
	}
	if f, ok := jsNumber(shouldRemove); ok {
		return NewObj("count", f)
	}
	if truthy(shouldRemove) {
		return NewObj("count", 0)
	}
	return NewObj("count", -1)
}

// objectToFlatArray mirrors objectToFlatArray (undefined values skipped).
func objectToFlatArray(o *Obj) []any {
	var out []any
	for _, k := range o.Keys() {
		v, _ := o.Get(k)
		if v == nil {
			continue
		}
		out = append(out, k, v)
	}
	return out
}

// moveToFinishedArgs mirrors moveToFinishedArgs (fieldsToUpdate nil:
// undefined).
func (w *Worker) moveToFinishedArgs(j *Job, val string, propVal string, shouldRemove any, target string, token string, timestamp int64, fetchNext bool, fieldsToUpdate *Obj) []any {
	q := j.queue
	workerKeep := w.opts.RemoveOnComplete
	if target == "failed" {
		workerKeep = w.opts.RemoveOnFail
	}
	fetch := 0
	if fetchNext && !w.closing.Load() {
		fetch = 1
	}
	var name any
	if w.opts.Name != "" {
		name = w.opts.Name
	}
	attempts, _ := j.Opts.Get("attempts")
	var fields any
	if fieldsToUpdate != nil {
		fields = pack(objectToFlatArray(fieldsToUpdate))
	}
	return []any{q.keys["wait"], q.keys["active"], q.keys["prioritized"], q.keys["events"], q.keys["stalled"], q.keys["limiter"], q.keys["delayed"],
		q.keys["paused"], q.keys["meta"], q.keys["pc"], q.keys[target], q.ToKey(j.ID), q.ToKey("metrics:" + target), q.keys["marker"],
		j.ID, timestamp, propVal, val, target, fetch, q.ToKey(""),
		pack(NewObj("token", token, "name", name, "keepJobs", getKeepJobs(shouldRemove, workerKeep), "limiter", nil, "lockDuration", w.opts.LockDuration,
			"attempts", attempts, "maxMetricsSize", "", "fpof", truthy(mustGet(j.Opts, "failParentOnFailure")),
			"cpof", truthy(mustGet(j.Opts, "continueParentOnFailure")),
			"idof", truthy(mustGet(j.Opts, "ignoreDependencyOnFailure")), "rdof", truthy(mustGet(j.Opts, "removeDependencyOnFailure")))),
		fields,
	}
}

// moveToCompleted mirrors job.moveToCompleted(returnValue, token, false).
func (w *Worker) moveToCompleted(ctx context.Context, j *Job, returnValue any) error {
	val := "null"
	if returnValue != nil {
		b, err := jsonStringify(returnValue)
		if err != nil {
			return err
		}
		val = string(b)
	}
	removeOnComplete, _ := j.Opts.Get("removeOnComplete")
	args := w.moveToFinishedArgs(j, val, "returnvalue", removeOnComplete, "completed", j.Token, time.Now().UnixMilli(), false, nil)
	v, err := runCommand(ctx, j.queue.client, "moveToFinished", args...).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return err
	}
	if n, ok := v.(int64); ok && n < 0 {
		return finishedError(n, j.ID, "", "moveToFinished", "active")
	}
	j.AttemptsMade++
	return nil
}

// moveToFailed mirrors job.moveToFailed(err, token, false): an automatic
// retry (immediate or delayed by the backoff) while attempts remain, else
// the failed set. The failed reason and the stack trace are written by the
// command itself (fieldsToUpdate).
func (w *Worker) moveToFailed(ctx context.Context, j *Job, jobErr error) error {
	q := j.queue
	message := jobErr.Error()
	j.FailedReason = message
	shouldRetry := false
	var retryDelay int64
	var unrecoverable *UnrecoverableError
	if float64(j.AttemptsMade+1) < numOr(j.Opts, "attempts", 0) && !errors.As(jobErr, &unrecoverable) {
		backoff, _ := j.Opts.Get("backoff")
		delay, hasDelay, err := calculateBackoff(backoff, j.AttemptsMade+1)
		if err != nil {
			return err
		}
		if !hasDelay || delay != -1 {
			shouldRetry = true
			if hasDelay {
				retryDelay = delay
			}
		}
	}
	if j.Stacktrace == nil {
		j.Stacktrace = []string{}
	}
	j.Stacktrace = append(j.Stacktrace, "Error: "+message)
	if limit, ok := j.Opts.Get("stackTraceLimit"); ok && limit != nil {
		n := int(toNumber(limit))
		if n == 0 {
			j.Stacktrace = []string{}
		} else if len(j.Stacktrace) > n {
			j.Stacktrace = j.Stacktrace[len(j.Stacktrace)-n:]
		}
	}
	trace, _ := jsonStringify(j.Stacktrace)
	fields := NewObj("failedReason", message, "stacktrace", string(trace))
	packedFields := pack(objectToFlatArray(fields))
	var command string
	var v any
	var err error
	switch {
	case shouldRetry && retryDelay != 0:
		command = "moveToDelayed"
		v, err = runCommand(ctx, q.client, command, q.keys["marker"], q.keys["active"], q.keys["prioritized"], q.keys["delayed"], q.ToKey(j.ID),
			q.keys["events"], q.keys["meta"], q.keys["stalled"], q.keys["wait"], q.keys["limiter"], q.keys["pc"],
			q.ToKey(""), time.Now().UnixMilli(), j.ID, j.Token, retryDelay, "0", packedFields, 0, nil).Result()
	case shouldRetry:
		command = "retryJob"
		v, err = runCommand(ctx, q.client, command, q.keys["active"], q.keys["wait"], q.keys["paused"], q.ToKey(j.ID), q.keys["meta"], q.keys["events"],
			q.keys["delayed"], q.keys["prioritized"], q.keys["pc"], q.keys["marker"], q.keys["stalled"],
			q.ToKey(""), time.Now().UnixMilli(), pushCmd(j.Opts), j.ID, j.Token, packedFields).Result()
	default:
		command = "moveToFinished"
		removeOnFail, _ := j.Opts.Get("removeOnFail")
		args := w.moveToFinishedArgs(j, message, "failedReason", removeOnFail, "failed", j.Token, time.Now().UnixMilli(), false, fields)
		v, err = runCommand(ctx, q.client, command, args...).Result()
	}
	if err != nil && !errors.Is(err, redis.Nil) {
		return fmt.Errorf("Error \"moveToFailed\" with command %s: %v", command, err)
	}
	if n, ok := v.(int64); ok && n < 0 {
		return finishedError(n, j.ID, "", command, "active")
	}
	if shouldRetry && retryDelay != 0 {
		j.Delay = retryDelay
	}
	j.AttemptsMade++
	return nil
}

func pushCmd(opts *Obj) string {
	if truthy(mustGet(opts, "lifo")) {
		return "RPUSH"
	}
	return "LPUSH"
}

// UnrecoverableError mirrors UnrecoverableError: the job fails without
// further attempts.
type UnrecoverableError struct{ Message string }

func (e *UnrecoverableError) Error() string { return e.Message }
