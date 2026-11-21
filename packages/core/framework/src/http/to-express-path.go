package http

import (
	"strconv"
	"strings"
)

// ToExpressPath mirrors toExpressPath (http/utils/to-express-path.ts; kept
// in this package because utils imports it): converts the Express 4 wildcard
// syntax of a matcher to the Express 5 one. Each bare `*` (not preceded by
// `{`, not followed by a name start) becomes an optional named wildcard
// `{*splat<n>}`, so `/admin/products/*` keeps matching `/admin/products/`
// and any nested path, as it did in Express 4.
func ToExpressPath(matcher string) string {
	if !strings.Contains(matcher, "*") {
		return matcher
	}
	var b strings.Builder
	index := 0
	for i := 0; i < len(matcher); i++ {
		c := matcher[i]
		if c == '*' && (i == 0 || matcher[i-1] != '{') && !(i+1 < len(matcher) && isNameStart(matcher[i+1])) {
			b.WriteString("{*splat" + strconv.Itoa(index) + "}")
			index++
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// isNameStart mirrors the [A-Za-z_$] lookahead of toExpressPath.
func isNameStart(c byte) bool {
	return c == '_' || c == '$' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}
