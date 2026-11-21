package http

import (
	"errors"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
)

// This file ports qs.parse (qs 6.17) for the two ways Medusa parses
// strings: the query string (loaders/api.ts: qs.parse(str, { arrayLimit:
// Infinity })) and form bodies (body-parser 2 urlencoded, extended). Objects
// are *dal.Record (keys in JavaScript order), arrays []any, leaves strings.

// ParseQS mirrors qs.parse(str, { arrayLimit: Infinity }) as loaders/api.ts
// sets req.query on every request.
func ParseQS(str string) *dal.Record {
	r, _ := parseQS(str, qsOptions{depth: 5, arrayLimit: math.MaxInt, parameterLimit: 1000, charset: "utf-8"})
	return r
}

// ParseQSBody mirrors the qs options of body-parser urlencoded (extended)
// for a UTF-8 body of at most 100 parameters.
func ParseQSBody(str string) *dal.Record {
	r, _ := ParseQSBodyWithCharset(str, "utf-8")
	if r == nil {
		return dal.NewRecord()
	}
	return r
}

// ErrQSDepthExceeded is the RangeError of strictDepth.
var ErrQSDepthExceeded = errors.New("qs depth exceeded")

// ParseQSBodyWithCharset mirrors the qs.parse call of body-parser 2
// urlencoded (extended): allowPrototypes, depth 32 with strictDepth, an
// arrayLimit of max(100, parameter count) and the body charset (utf-8 or
// iso-8859-1). A key deeper than the depth is a RangeError.
func ParseQSBodyWithCharset(str, charset string) (*dal.Record, error) {
	count := strings.Count(str, "&") + 1
	return parseQS(str, qsOptions{
		depth:           32,
		strictDepth:     true,
		arrayLimit:      max(100, count),
		parameterLimit:  1000,
		allowPrototypes: true,
		charset:         charset,
	})
}

type qsOptions struct {
	depth           int
	strictDepth     bool
	arrayLimit      int
	parameterLimit  int
	allowPrototypes bool
	charset         string
}

// qsObject is a JavaScript object: Object.keys lists the array index keys
// first, ascending, then the others in insertion order.
type qsObject struct {
	order    []string
	values   map[string]any
	overflow *int
	conflict *int
}

func newQSObject() *qsObject { return &qsObject{values: map[string]any{}} }

func (o *qsObject) has(k string) bool { _, ok := o.values[k]; return ok }

func (o *qsObject) set(k string, v any) {
	if _, ok := o.values[k]; !ok {
		o.order = append(o.order, k)
	}
	o.values[k] = v
}

func (o *qsObject) keys() []string {
	var idx []string
	var others []string
	for _, k := range o.order {
		if isArrayIndex(k) {
			idx = append(idx, k)
		} else {
			others = append(others, k)
		}
	}
	sort.Slice(idx, func(i, j int) bool {
		a, _ := strconv.ParseUint(idx[i], 10, 64)
		b, _ := strconv.ParseUint(idx[j], 10, 64)
		return a < b
	})
	return append(idx, others...)
}

// qsArray is a JavaScript array that may have holes.
type qsArray struct {
	items    map[int]any
	length   int
	conflict *int
}

func newQSArray() *qsArray { return &qsArray{items: map[int]any{}} }

func (a *qsArray) has(i int) bool { _, ok := a.items[i]; return ok }

func (a *qsArray) set(i int, v any) {
	a.items[i] = v
	if i+1 > a.length {
		a.length = i + 1
	}
}

func (a *qsArray) push(v any) { a.set(a.length, v) }

// indexes are the indexes of the present elements, ascending.
func (a *qsArray) indexes() []int {
	ks := make([]int, 0, len(a.items))
	for k := range a.items {
		ks = append(ks, k)
	}
	sort.Ints(ks)
	return ks
}

func (a *qsArray) countElements() int { return len(a.items) }

// concat mirrors [].concat(...values): arrays are spread (holes kept).
func qsConcat(values ...any) *qsArray {
	out := newQSArray()
	for _, v := range values {
		if arr, ok := v.(*qsArray); ok {
			base := out.length
			for _, i := range arr.indexes() {
				out.set(base+i, arr.items[i])
			}
			out.length = base + arr.length
			continue
		}
		out.push(v)
	}
	return out
}

func intPtr(n int) *int { return &n }

func isOverflow(v any) bool {
	o, ok := v.(*qsObject)
	return ok && o.overflow != nil
}

func conflictOf(v any) *int {
	switch x := v.(type) {
	case *qsObject:
		return x.conflict
	case *qsArray:
		return x.conflict
	}
	return nil
}

func setConflict(v any, n int) {
	switch x := v.(type) {
	case *qsObject:
		x.conflict = intPtr(n)
	case *qsArray:
		x.conflict = intPtr(n)
	}
}

// arrayToObject mirrors utils.arrayToObject.
func arrayToObject(a *qsArray) *qsObject {
	o := newQSObject()
	for _, i := range a.indexes() {
		o.set(strconv.Itoa(i), a.items[i])
	}
	return o
}

// qsCombine mirrors utils.combine.
func qsCombine(a, b any, arrayLimit int) any {
	if isOverflow(a) {
		o := a.(*qsObject)
		var bValues []any
		if arr, ok := b.(*qsArray); ok {
			for i := 0; i < arr.length; i++ {
				bValues = append(bValues, arr.items[i])
			}
		} else {
			bValues = []any{b}
		}
		newIndex := *o.overflow
		for _, v := range bValues {
			newIndex++
			o.set(strconv.Itoa(newIndex), v)
		}
		o.overflow = intPtr(newIndex)
		return o
	}
	result := qsConcat(a, b)
	if result.length > arrayLimit {
		o := arrayToObject(result)
		o.overflow = intPtr(result.length - 1)
		return o
	}
	return result
}

// limitedPair mirrors utils.limitedPair.
func limitedPair(first, second any, arrayLimit int) any {
	pair := qsConcat(first)
	pair.push(second)
	if pair.length > arrayLimit {
		o := arrayToObject(pair)
		o.overflow = intPtr(1)
		return o
	}
	return pair
}

// objectPrototypeKeys are the own properties of Object.prototype.
var objectPrototypeKeys = map[string]bool{
	"constructor": true, "__defineGetter__": true, "__defineSetter__": true, "hasOwnProperty": true,
	"__lookupGetter__": true, "__lookupSetter__": true, "isPrototypeOf": true, "propertyIsEnumerable": true,
	"toString": true, "valueOf": true, "__proto__": true, "toLocaleString": true,
}

var (
	qsOpenBracketRe  = regexp.MustCompile(`(?i)%5B`)
	qsCloseBracketRe = regexp.MustCompile(`(?i)%5D`)
	qsHexEscapeRe    = regexp.MustCompile(`%[0-9a-fA-F]{2}`)
)

// qsDecode mirrors utils.decode.
func qsDecode(s, charset string) string {
	if !strings.Contains(s, "%") {
		return strings.ReplaceAll(s, "+", " ")
	}
	withoutPlus := strings.ReplaceAll(s, "+", " ")
	if charset == "iso-8859-1" {
		return qsHexEscapeRe.ReplaceAllStringFunc(withoutPlus, func(m string) string {
			c, _ := unhex2(m, 0)
			return string(rune(c))
		})
	}
	if d, ok := decodeURIComponent(withoutPlus); ok {
		return d
	}
	return withoutPlus
}

// parseValues mirrors parseQueryStringValues.
func parseValues(str string, o qsOptions) *qsObject {
	obj := newQSObject()
	clean := qsOpenBracketRe.ReplaceAllString(str, "[")
	clean = qsCloseBracketRe.ReplaceAllString(clean, "]")
	parts := strings.Split(clean, "&")
	if len(parts) > o.parameterLimit {
		parts = parts[:o.parameterLimit]
	}
	for _, part := range parts {
		bracketEqualsPos := strings.Index(part, "]=")
		pos := strings.Index(part, "=")
		if bracketEqualsPos != -1 {
			pos = bracketEqualsPos + 1
		}
		var key string
		var val any
		if pos == -1 {
			key = qsDecode(part, o.charset)
			val = ""
		} else {
			key = qsDecode(part[:pos], o.charset)
			val = qsDecode(part[pos+1:], o.charset)
		}
		existing := obj.has(key)
		if existing {
			// duplicates "combine"
			obj.set(key, qsCombine(obj.values[key], val, o.arrayLimit))
		} else {
			obj.set(key, val)
		}
	}
	return obj
}

func stripWrappingBrackets(key string) string {
	if len(key) >= 2 && key[0] == '[' && key[len(key)-1] == ']' {
		return key[1 : len(key)-1]
	}
	return key
}

// splitKeyIntoSegments mirrors splitKeyIntoSegments (allowDots false). A
// nil result drops the key (a prototype key without allowPrototypes).
func splitKeyIntoSegments(key string, o qsOptions) ([]string, error) {
	if o.depth <= 0 {
		if objectPrototypeKeys[stripWrappingBrackets(key)] && !o.allowPrototypes {
			return nil, nil
		}
		return []string{key}, nil
	}
	var segments []string
	first := strings.Index(key, "[")
	parent := key
	if first >= 0 {
		parent = key[:first]
	}
	if parent != "" {
		if objectPrototypeKeys[parent] && !o.allowPrototypes {
			return nil, nil
		}
		segments = append(segments, parent)
	}
	n := len(key)
	open := first
	collected := 0
	for open >= 0 && collected < o.depth {
		level := 1
		i := open + 1
		closeAt := -1
		for i < n && closeAt < 0 {
			switch key[i] {
			case '[':
				level++
			case ']':
				level--
				if level == 0 {
					closeAt = i
				}
			}
			i++
		}
		if closeAt < 0 {
			segments = append(segments, "["+key[open:]+"]")
			return segments, nil
		}
		seg := key[open : closeAt+1]
		content := seg[1 : len(seg)-1]
		if objectPrototypeKeys[content] && !o.allowPrototypes {
			return nil, nil
		}
		segments = append(segments, seg)
		collected++
		next := strings.Index(key[closeAt+1:], "[")
		if next < 0 {
			open = -1
		} else {
			open = closeAt + 1 + next
		}
	}
	if open >= 0 {
		if o.strictDepth {
			return nil, ErrQSDepthExceeded
		}
		segments = append(segments, "["+key[open:]+"]")
	}
	return segments, nil
}

// arrayIndexOf mirrors the isValidArrayIndex test of parseObject: parseInt
// gives back the same string.
func arrayIndexOf(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
	}
	if len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f >= 1e21 || strconv.FormatFloat(f, 'f', -1, 64) != s || f > math.MaxInt32*2 {
		return 0, false
	}
	return int(f), true
}

// parseObject mirrors parseObject (values already parsed).
func parseObject(chain []string, val any, o qsOptions) any {
	leaf := val
	for i := len(chain) - 1; i >= 0; i-- {
		root := chain[i]
		var obj any
		if root == "[]" {
			if isOverflow(leaf) {
				obj = leaf
			} else {
				obj = qsCombine(newQSArray(), leaf, o.arrayLimit)
			}
		} else {
			cleanRoot := stripWrappingBrackets(root)
			index, valid := arrayIndexOf(cleanRoot)
			isValidArrayIndex := valid && root != cleanRoot
			switch {
			case isValidArrayIndex && index < o.arrayLimit:
				arr := newQSArray()
				arr.set(index, leaf)
				obj = arr
			case isValidArrayIndex:
				ob := newQSObject()
				ob.set(strconv.Itoa(index), leaf)
				ob.overflow = intPtr(index)
				obj = ob
			case cleanRoot != "__proto__":
				ob := newQSObject()
				ob.set(cleanRoot, leaf)
				obj = ob
			default:
				obj = newQSObject()
			}
		}
		leaf = obj
	}
	return leaf
}

func isQSContainer(v any) bool {
	switch v.(type) {
	case *qsObject, *qsArray:
		return true
	}
	return false
}

// truthy mirrors JavaScript truthiness for qs values.
func qsTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	}
	return true
}

func maxNumericIndex(o *qsObject, min int) int {
	m := min
	for _, k := range o.order {
		if n, err := strconv.Atoi(k); err == nil && strconv.Itoa(n) == k && n > m {
			m = n
		}
	}
	return m
}

// qsMerge mirrors utils.merge (strictMerge true, plainObjects false).
func qsMerge(target, source any, o qsOptions) any {
	if !qsTruthy(source) {
		return target
	}
	if !isQSContainer(source) {
		switch t := target.(type) {
		case *qsArray:
			nextIndex := t.length
			if t.countElements() >= o.arrayLimit {
				ob := arrayToObject(qsConcat(t, source))
				ob.overflow = intPtr(nextIndex)
				return ob
			}
			t.set(nextIndex, source)
		case *qsObject:
			switch {
			case t.overflow != nil:
				newIndex := *t.overflow + 1
				t.set(strconv.Itoa(newIndex), source)
				t.overflow = intPtr(newIndex)
			case t.conflict != nil:
				nextConflict := *t.conflict + 1
				t.set(strconv.Itoa(nextConflict), source)
				t.conflict = intPtr(nextConflict)
			default:
				conflict := limitedPair(t, source, o.arrayLimit)
				if arr, ok := conflict.(*qsArray); ok {
					arr.conflict = intPtr(1)
				}
				return conflict
			}
		default:
			return limitedPair(target, source, o.arrayLimit)
		}
		return target
	}

	if !isQSContainer(target) {
		if isOverflow(source) {
			s := source.(*qsObject)
			result := newQSObject()
			result.set("0", target)
			for _, k := range s.keys() {
				n, _ := strconv.Atoi(k)
				result.set(strconv.Itoa(n+1), s.values[k])
			}
			result.overflow = intPtr(*s.overflow + 1)
			return result
		}
		combined := qsConcat(target, source)
		if combined.length > o.arrayLimit {
			ob := arrayToObject(combined)
			ob.overflow = intPtr(combined.length - 1)
			return ob
		}
		return combined
	}

	var mergeTarget *qsObject
	tArr, targetIsArray := target.(*qsArray)
	sArr, sourceIsArray := source.(*qsArray)
	if targetIsArray && !sourceIsArray {
		mergeTarget = arrayToObject(tArr)
		if tArr.conflict != nil {
			mergeTarget.conflict = intPtr(tArr.length - 1)
		}
	}
	if targetIsArray && sourceIsArray {
		for _, i := range sArr.indexes() {
			item := sArr.items[i]
			if tArr.has(i) {
				targetItem := tArr.items[i]
				if isQSContainer(targetItem) && isQSContainer(item) {
					tArr.set(i, qsMerge(targetItem, item, o))
				} else {
					tArr.set(tArr.length, item)
				}
			} else {
				tArr.set(i, item)
			}
		}
		if tArr.countElements() > o.arrayLimit {
			ob := arrayToObject(tArr)
			ob.overflow = intPtr(tArr.length - 1)
			return ob
		}
		return tArr
	}
	if mergeTarget == nil {
		mergeTarget = target.(*qsObject)
	}
	acc := mergeTarget
	var sourceKeys []string
	var sourceValue func(string) any
	if sourceIsArray {
		for _, i := range sArr.indexes() {
			sourceKeys = append(sourceKeys, strconv.Itoa(i))
		}
		sourceValue = func(k string) any { n, _ := strconv.Atoi(k); return sArr.items[n] }
	} else {
		so := source.(*qsObject)
		sourceKeys = so.keys()
		sourceValue = func(k string) any { return so.values[k] }
	}
	for _, key := range sourceKeys {
		value := sourceValue(key)
		if acc.has(key) {
			acc.set(key, qsMerge(acc.values[key], value, o))
		} else {
			acc.set(key, value)
		}
		if isOverflow(source) && acc.overflow == nil {
			acc.overflow = intPtr(maxNumericIndex(acc, *source.(*qsObject).overflow))
		}
		if acc.overflow != nil {
			if n, err := strconv.Atoi(key); err == nil && strconv.Itoa(n) == key && n >= 0 && n > *acc.overflow {
				acc.overflow = intPtr(n)
			}
		}
		if acc.conflict != nil {
			if n, err := strconv.Atoi(key); err == nil && strconv.Itoa(n) == key && n > *acc.conflict {
				acc.conflict = intPtr(n)
			}
		}
	}
	return acc
}

// compact mirrors utils.compact (the holes of every array are removed) and
// converts the result to records and slices.
func qsExport(v any) any {
	switch x := v.(type) {
	case *qsObject:
		r := dal.NewRecord()
		for _, k := range x.keys() {
			r.Set(k, qsExport(x.values[k]))
		}
		return r
	case *qsArray:
		out := make([]any, 0, len(x.items))
		for _, i := range x.indexes() {
			out = append(out, qsExport(x.items[i]))
		}
		return out
	}
	return v
}

func parseQS(str string, o qsOptions) (*dal.Record, error) {
	if str == "" {
		return dal.NewRecord(), nil
	}
	temp := parseValues(str, o)
	var obj any = newQSObject()
	for _, key := range temp.keys() {
		if key == "" {
			continue
		}
		segments, err := splitKeyIntoSegments(key, o)
		if err != nil {
			return nil, err
		}
		if segments == nil {
			continue
		}
		obj = qsMerge(obj, parseObject(segments, temp.values[key], o), o)
	}
	switch x := qsExport(obj).(type) {
	case *dal.Record:
		return x, nil
	case []any:
		r := dal.NewRecord()
		for i, v := range x {
			r.Set(strconv.Itoa(i), v)
		}
		return r, nil
	}
	return dal.NewRecord(), nil
}
