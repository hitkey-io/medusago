package http

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
)

// This file ports path-to-regexp, the matcher syntax of Express 5:
//
//   - version 8 (8.4.2), used by the router 2 layers (app.use, app.get, ...)
//   - version 9 (9.0.0), used by RoutesFinder (@medusajs/framework)
//
// Both parse the same syntax (":param", "*wildcard", "{optional}" groups,
// "\" escapes, quoted names) with the same errors, and differ in the regular
// expression they build. The sources are built exactly like upstream and run
// with Go's regexp when it can express them, else with a backtracking engine
// in ECMAScript mode (lookaheads and back references).

// PathError mirrors path-to-regexp's PathError (a TypeError).
type PathError struct {
	Message      string
	OriginalPath string
}

func (e *PathError) Error() string {
	text := e.Message
	if e.OriginalPath != "" {
		text += ": " + e.OriginalPath
	}
	return text + "; visit https://git.new/pathToRegexpError for info"
}

type p2rToken struct {
	// typ is "text", "param", "wildcard" or "group".
	typ    string
	value  string
	name   string
	tokens []p2rToken
}

func isIDStart(r rune) bool {
	return r == '$' || r == '_' || unicode.IsLetter(r) || unicode.Is(unicode.Nl, r) || unicode.Is(unicode.Other_ID_Start, r)
}

func isIDContinue(r rune) bool {
	return r == '$' || r == '\u200c' || r == '\u200d' || isIDStart(r) ||
		unicode.In(r, unicode.Mn, unicode.Mc, unicode.Nd, unicode.Pc, unicode.Other_ID_Continue)
}

// p2rParse mirrors parse(str): the tokens of a path (indexes count code
// points, like the spread of the string upstream).
func p2rParse(str string) ([]p2rToken, error) {
	chars := []rune(str)
	index := 0
	// at returns chars[i] and whether it exists (undefined upstream).
	at := func(i int) (rune, bool) {
		if i < len(chars) {
			return chars[i], true
		}
		return 0, false
	}
	var consumeUntil func(end rune, hasEnd bool) ([]p2rToken, error)
	consumeUntil = func(end rune, hasEnd bool) ([]p2rToken, error) {
		var output []p2rToken
		path := ""
		writePath := func() {
			if path == "" {
				return
			}
			output = append(output, p2rToken{typ: "text", value: path})
			path = ""
		}
		for index < len(chars) {
			value := chars[index]
			index++
			if hasEnd && value == end {
				writePath()
				return output, nil
			}
			if value == '\\' {
				if index == len(chars) {
					return nil, &PathError{Message: fmt.Sprintf("Unexpected end after \\ at index %d", index), OriginalPath: str}
				}
				path += string(chars[index])
				index++
				continue
			}
			if value == ':' || value == '*' {
				typ := "wildcard"
				if value == ':' {
					typ = "param"
				}
				name := ""
				if c, ok := at(index); ok && isIDStart(c) {
					for {
						name += string(chars[index])
						index++
						c, ok := at(index)
						if !ok || !isIDContinue(c) {
							break
						}
					}
				} else if ok && c == '"' {
					quoteStart := index
					for index < len(chars) {
						index++
						if c, ok := at(index); ok && c == '"' {
							index++
							quoteStart = 0
							break
						}
						// Increment over escape characters.
						if c, ok := at(index); ok && c == '\\' {
							index++
						}
						if c, ok := at(index); ok {
							name += string(c)
						} else {
							name += "undefined"
						}
					}
					if quoteStart != 0 {
						return nil, &PathError{Message: fmt.Sprintf("Unterminated quote at index %d", quoteStart), OriginalPath: str}
					}
				}
				if name == "" {
					return nil, &PathError{Message: fmt.Sprintf("Missing parameter name at index %d", index), OriginalPath: str}
				}
				writePath()
				output = append(output, p2rToken{typ: typ, name: name})
				continue
			}
			if value == '{' {
				writePath()
				tokens, err := consumeUntil('}', true)
				if err != nil {
					return nil, err
				}
				output = append(output, p2rToken{typ: "group", tokens: tokens})
				continue
			}
			if strings.ContainsRune("}()[]+?!", value) {
				return nil, &PathError{Message: fmt.Sprintf("Unexpected %s at index %d", string(value), index-1), OriginalPath: str}
			}
			path += string(value)
		}
		if hasEnd {
			return nil, &PathError{Message: fmt.Sprintf("Unexpected end at index %d, expected %s", index, string(end)), OriginalPath: str}
		}
		writePath()
		return output, nil
	}
	return consumeUntil(0, false)
}

// p2rFlatten mirrors flatten: every sequence of tokens the optional groups
// produce, the group included before the group left out.
func p2rFlatten(tokens []p2rToken, index int, result *[]p2rToken, callback func(*[]p2rToken) error) error {
	for index < len(tokens) {
		token := tokens[index]
		index++
		if token.typ == "group" {
			l := len(*result)
			next := index
			err := p2rFlatten(token.tokens, 0, result, func(seq *[]p2rToken) error {
				return p2rFlatten(tokens, next, seq, callback)
			})
			if err != nil {
				return err
			}
			*result = (*result)[:l]
			continue
		}
		*result = append(*result, token)
	}
	return callback(result)
}

var p2rEscapeRe = regexp.MustCompile(`[.+*?^${}()\[\]|/\\]`)

// p2rEscape mirrors escape: a regular expression source for literal text.
func p2rEscape(s string) string { return p2rEscapeRe.ReplaceAllString(s, `\$0`) }

// p2rNegate mirrors negate: a character that does not start a or b.
func p2rNegate(a, b string) string {
	if utf16Len(b) > utf16Len(a) {
		return p2rNegate(b, a)
	}
	if a == b {
		b = ""
	}
	if utf16Len(b) > 1 {
		return "(?:(?!" + p2rEscape(a) + "|" + p2rEscape(b) + ")[^])"
	}
	if utf16Len(a) > 1 {
		return "(?:(?!" + p2rEscape(a) + ")[^" + p2rEscape(b) + "])"
	}
	return "[^" + p2rEscape(a+b) + "]"
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// p2rKey is a capture key: a param or a wildcard.
type p2rKey struct {
	Type string
	Name string
}

// p2rSourceV8 mirrors toRegExpSource of path-to-regexp 8.
func p2rSourceV8(tokens []p2rToken, delimiter string, keys *[]p2rKey, originalPath string) (string, error) {
	result := ""
	backtrack := ""
	wildcardBacktrack := ""
	prevCaptureType := 0
	hasSegmentCapture := 0
	hasInSegment := func(index int, typ string) bool {
		for index < len(tokens) {
			token := tokens[index]
			index++
			if token.typ == typ {
				return true
			}
			if token.typ == "text" && strings.Contains(token.value, delimiter) {
				break
			}
		}
		return false
	}
	peekText := func(index int) string {
		out := ""
		for index < len(tokens) {
			token := tokens[index]
			index++
			if token.typ != "text" {
				break
			}
			out += token.value
		}
		return out
	}
	for index := 0; index < len(tokens); {
		token := tokens[index]
		index++
		if token.typ == "text" {
			result += p2rEscape(token.value)
			backtrack += token.value
			if prevCaptureType == 2 {
				wildcardBacktrack += token.value
			}
			if strings.Contains(token.value, delimiter) {
				hasSegmentCapture = 0
			}
			continue
		}
		if token.typ == "param" || token.typ == "wildcard" {
			if prevCaptureType != 0 && backtrack == "" {
				return "", &PathError{Message: fmt.Sprintf(`Missing text before "%s" %s`, token.name, token.typ), OriginalPath: originalPath}
			}
			if token.typ == "param" {
				switch {
				case hasSegmentCapture&2 != 0: // Seen wildcard in segment.
					result += "(" + p2rNegate(delimiter, backtrack) + "+)"
				case hasInSegment(index, "wildcard"): // See wildcard later in segment.
					result += "(" + p2rNegate(delimiter, peekText(index)) + "+)"
				case hasSegmentCapture&1 != 0: // Seen parameter in segment.
					result += "(" + p2rNegate(delimiter, backtrack) + "+|" + p2rEscape(backtrack) + ")"
				default:
					result += "(" + p2rNegate(delimiter, "") + "+)"
				}
				prevCaptureType = 1
				hasSegmentCapture |= 1
			} else {
				switch {
				case hasSegmentCapture&2 != 0: // Seen wildcard in segment.
					result += "(" + p2rNegate(backtrack, "") + "+)"
				case wildcardBacktrack != "": // No capture in segment, seen wildcard in path.
					result += "(" + p2rNegate(wildcardBacktrack, "") + "+|" + p2rNegate(delimiter, "") + "+)"
				default:
					result += "([^]+)"
				}
				wildcardBacktrack = ""
				prevCaptureType = 2
				hasSegmentCapture |= 2
			}
			*keys = append(*keys, p2rKey{Type: token.typ, Name: token.name})
			backtrack = ""
			continue
		}
		return "", fmt.Errorf("Unknown token type: %s", token.typ)
	}
	return result, nil
}

// p2rSourceV9 mirrors toRegExpSource of path-to-regexp 9.
func p2rSourceV9(tokens []p2rToken, delimiter string, keys *[]p2rKey, originalPath string, trailing bool) (string, error) {
	result := ""
	prefix := ""
	hasWildcardAhead := false
	hasSegmentWildcard := false
	wildcardBacktrack := ""
	seekWildcard := func(index int) bool {
		for index < len(tokens) {
			token := tokens[index]
			index++
			if token.typ == "wildcard" {
				return true
			}
		}
		return false
	}
	// textRemaining returns the text up to the next capture of the segment,
	// "" (undefined upstream) when the segment or the path ends first.
	textRemaining := func(index int) string {
		out := ""
		for index < len(tokens) {
			token := tokens[index]
			index++
			if token.typ != "text" {
				return out
			}
			if strings.Contains(token.value, delimiter) {
				break
			}
			out += token.value
		}
		return ""
	}
	for index := 0; index < len(tokens); {
		token := tokens[index]
		index++
		if token.typ == "text" {
			value := p2rEscape(token.value)
			result += value
			wildcardBacktrack += value
			prefix += token.value
			if strings.Contains(token.value, delimiter) {
				hasSegmentWildcard = false
			}
			continue
		}
		if token.typ == "param" || token.typ == "wildcard" {
			if result != "" && prefix == "" {
				return "", &PathError{Message: fmt.Sprintf(`Missing text before "%s" %s`, token.name, token.typ), OriginalPath: originalPath}
			}
			*keys = append(*keys, p2rKey{Type: token.typ, Name: token.name})
			if token.typ == "param" {
				if hasSegmentWildcard {
					value := p2rNegate(delimiter, prefix)
					result += "(" + value + "+?|" + value + "*" + p2rEscape(prefix) + ")"
				} else if text := textRemaining(index); text != "" {
					result += "(?=(" + p2rNegate(delimiter, "") + "+?)" + p2rEscape(text) + ")(?:\\" + fmt.Sprint(len(*keys)) + ")"
				} else {
					result += "(" + p2rNegate(delimiter, "") + "+)"
				}
			} else {
				// If we had a wildcard, close lookahead and reset.
				if hasWildcardAhead {
					result += ")" + wildcardBacktrack
				}
				hasWildcardAhead = seekWildcard(index)
				// Lock earlier wildcards; leave the last one greedy.
				if hasWildcardAhead {
					result += "(?=([^]+?)"
				} else {
					result += "([^]+)"
				}
				hasSegmentWildcard = true
				wildcardBacktrack = ""
			}
			wildcardBacktrack += "(?:\\" + fmt.Sprint(len(*keys)) + ")"
			prefix = ""
			continue
		}
		return "", fmt.Errorf("Unknown token type: %s", token.typ)
	}
	if trailing && !strings.HasSuffix(prefix, delimiter) {
		result += "(?:" + p2rEscape(delimiter) + "$)?"
	}
	return result, nil
}

// p2rOptions mirrors PathToRegexpOptions (delimiter "/", sensitive false).
type p2rOptions struct {
	End       bool
	Trailing  bool
	Sensitive bool
}

// pathToRegexpV8 mirrors pathToRegexp of path-to-regexp 8.
func pathToRegexpV8(path string, o p2rOptions) (source string, keys []p2rKey, err error) {
	return pathToRegexpSource(path, o, 8)
}

// pathToRegexpV9 mirrors pathToRegexp of path-to-regexp 9.
func pathToRegexpV9(path string, o p2rOptions) (source string, keys []p2rKey, err error) {
	return pathToRegexpSource(path, o, 9)
}

func pathToRegexpSource(path string, o p2rOptions, version int) (string, []p2rKey, error) {
	const delimiter = "/"
	tokens, err := p2rParse(path)
	if err != nil {
		return "", nil, err
	}
	var keys []p2rKey
	source := ""
	combinations := 0
	err = p2rFlatten(tokens, 0, &[]p2rToken{}, func(seq *[]p2rToken) error {
		if combinations >= 256 {
			return &PathError{Message: "Too many path combinations", OriginalPath: path}
		}
		if combinations > 0 {
			source += "|"
		}
		var s string
		var err error
		if version == 8 {
			s, err = p2rSourceV8(*seq, delimiter, &keys, path)
		} else {
			s, err = p2rSourceV9(*seq, delimiter, &keys, path, o.Trailing)
		}
		if err != nil {
			return err
		}
		source += s
		combinations++
		return nil
	})
	if err != nil {
		return "", nil, err
	}
	pattern := "^(?:" + source + ")"
	if version == 8 && o.Trailing {
		pattern += "(?:" + p2rEscape(delimiter) + "$)?"
	}
	if o.End {
		pattern += "$"
	} else {
		pattern += "(?=" + p2rEscape(delimiter) + "|$)"
	}
	return pattern, keys, nil
}

// jsRegExp runs a JavaScript regular expression source: with Go's regexp
// when the source has no lookaround or back reference (the end:false
// lookahead `(?=\/|$)` is rewritten into a trailing group), else with
// regexp2 in ECMAScript mode.
type jsRegExp struct {
	source string
	re2    *regexp.Regexp
	// lookaheadGroup is set when the last group of re2 stands for the
	// trailing `(?=\/|$)` lookahead.
	lookaheadGroup bool
	alt            *regexp2.Regexp
}

const endLookahead = `(?=\/|$)`

var backReferenceRe = regexp.MustCompile(`\\[1-9]`)

func compileJSRegExp(source string, ignoreCase bool) (*jsRegExp, error) {
	r := &jsRegExp{source: source}
	body := source
	lookahead := strings.HasSuffix(body, endLookahead)
	if lookahead {
		body = strings.TrimSuffix(body, endLookahead)
	}
	if !strings.Contains(body, "(?=") && !strings.Contains(body, "(?!") && !backReferenceRe.MatchString(body) {
		goSource := strings.ReplaceAll(body, "[^]", `[\s\S]`)
		if lookahead {
			goSource += `(?:(/)|$)`
		}
		if ignoreCase {
			goSource = "(?i)" + goSource
		}
		re, err := regexp.Compile(goSource)
		if err == nil {
			r.re2 = re
			r.lookaheadGroup = lookahead
			return r, nil
		}
	}
	opts := regexp2.ECMAScript
	if ignoreCase {
		opts |= regexp2.IgnoreCase
	}
	re, err := regexp2.Compile(source, regexp2.RegexOptions(opts))
	if err != nil {
		return nil, err
	}
	r.alt = re
	return r, nil
}

// exec mirrors RegExp.prototype.exec: groups[0] is the match, ok[i] is false
// for groups that did not participate (undefined).
func (r *jsRegExp) exec(s string) (groups []string, ok []bool, matched bool) {
	if r.re2 != nil {
		idx := r.re2.FindStringSubmatchIndex(s)
		if idx == nil {
			return nil, nil, false
		}
		n := len(idx) / 2
		if r.lookaheadGroup {
			n--
		}
		groups = make([]string, n)
		ok = make([]bool, n)
		for i := 0; i < n; i++ {
			if idx[2*i] >= 0 {
				groups[i] = s[idx[2*i]:idx[2*i+1]]
				ok[i] = true
			}
		}
		if r.lookaheadGroup && idx[2*n] >= 0 {
			// the separator matched by the rewritten lookahead is not part of
			// the match
			groups[0] = s[idx[0]:idx[2*n]]
		}
		return groups, ok, true
	}
	m, err := r.alt.FindStringMatch(s)
	if err != nil || m == nil {
		return nil, nil, false
	}
	n := m.GroupCount()
	groups = make([]string, n)
	ok = make([]bool, n)
	for i := 0; i < n; i++ {
		g := m.GroupByNumber(i)
		if g != nil && len(g.Captures) > 0 {
			groups[i] = g.String()
			ok[i] = true
		}
	}
	return groups, ok, true
}

// test mirrors RegExp.prototype.test.
func (r *jsRegExp) test(s string) bool {
	if r.re2 != nil {
		return r.re2.MatchString(s)
	}
	ok, err := r.alt.MatchString(s)
	return err == nil && ok
}

// URIError mirrors the URIError decodeURIComponent throws, with the message
// and status the router gives it ("Failed to decode param '...'").
type URIError struct {
	Message    string
	StatusCode int
}

func (e *URIError) Error() string { return e.Message }

// HTTPStatus is the status finalhandler answers with.
func (e *URIError) HTTPStatus() int { return e.StatusCode }

// decodeURIComponent mirrors the JavaScript function: every escape is
// decoded, escapes that are not valid UTF-8 sequences throw.
func decodeURIComponent(s string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '%' {
			b.WriteByte(s[i])
			i++
			continue
		}
		c, ok := unhex2(s, i)
		if !ok {
			return "", false
		}
		i += 3
		if c < 0x80 {
			b.WriteByte(c)
			continue
		}
		n := 0
		switch {
		case c&0xE0 == 0xC0:
			n = 2
		case c&0xF0 == 0xE0:
			n = 3
		case c&0xF8 == 0xF0:
			n = 4
		default:
			return "", false
		}
		seq := []byte{c}
		for k := 1; k < n; k++ {
			if i >= len(s) || s[i] != '%' {
				return "", false
			}
			cc, ok := unhex2(s, i)
			if !ok || cc&0xC0 != 0x80 {
				return "", false
			}
			seq = append(seq, cc)
			i += 3
		}
		if r, size := utf8.DecodeRune(seq); r == utf8.RuneError || size != n {
			return "", false
		}
		b.Write(seq)
	}
	return b.String(), true
}

func unhex2(s string, i int) (byte, bool) {
	if i+2 >= len(s) {
		return 0, false
	}
	h, ok1 := unhex(s[i+1])
	l, ok2 := unhex(s[i+2])
	if !ok1 || !ok2 {
		return 0, false
	}
	return h<<4 | l, true
}

func unhex(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// decodeParam mirrors the router's decodeParam: values with an escape are
// decoded with decodeURIComponent; a failure is a 400 URIError.
func decodeParam(val string) (string, error) {
	if val == "" || !strings.Contains(val, "%") {
		return val, nil
	}
	d, ok := decodeURIComponent(val)
	if !ok {
		return "", &URIError{Message: "Failed to decode param '" + val + "'", StatusCode: 400}
	}
	return d, nil
}

// pathMatch is the result of a layer matcher: the matched path and the
// params (wildcard params are arrays of segments).
type pathMatch struct {
	path      string
	params    map[string]string
	wildcards map[string][]string
	// keys are the param names in match order.
	keys []string
}

// pathMatcher mirrors match(path, { decode: decodeParam, ... }) of
// path-to-regexp 8.
type pathMatcher struct {
	re   *jsRegExp
	keys []p2rKey
}

func newPathMatcher(path string, o p2rOptions) (*pathMatcher, error) {
	source, keys, err := pathToRegexpV8(path, o)
	if err != nil {
		return nil, err
	}
	re, err := compileJSRegExp(source, !o.Sensitive)
	if err != nil {
		return nil, err
	}
	return &pathMatcher{re: re, keys: keys}, nil
}

func (m *pathMatcher) match(input string) (*pathMatch, error) {
	groups, ok, matched := m.re.exec(input)
	if !matched {
		return nil, nil
	}
	res := &pathMatch{path: groups[0], params: map[string]string{}}
	for i := 1; i < len(groups); i++ {
		if !ok[i] || i-1 >= len(m.keys) {
			continue
		}
		key := m.keys[i-1]
		if key.Type == "param" {
			v, err := decodeParam(groups[i])
			if err != nil {
				return nil, err
			}
			res.setParam(key.Name, v)
			continue
		}
		parts := strings.Split(groups[i], "/")
		values := make([]string, len(parts))
		for j, p := range parts {
			v, err := decodeParam(p)
			if err != nil {
				return nil, err
			}
			values[j] = v
		}
		res.setWildcard(key.Name, values)
	}
	return res, nil
}

func (m *pathMatch) setParam(name, v string) {
	if m.wildcards != nil {
		delete(m.wildcards, name)
	}
	if _, seen := m.params[name]; !seen {
		m.keys = appendKey(m.keys, name)
	}
	m.params[name] = v
}

func (m *pathMatch) setWildcard(name string, v []string) {
	if m.wildcards == nil {
		m.wildcards = map[string][]string{}
	}
	delete(m.params, name)
	m.keys = appendKey(m.keys, name)
	m.wildcards[name] = v
}

func appendKey(keys []string, name string) []string {
	for _, k := range keys {
		if k == name {
			return keys
		}
	}
	return append(keys, name)
}
