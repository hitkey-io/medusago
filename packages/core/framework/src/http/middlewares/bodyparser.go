package middlewares

import (
	"bufio"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"errors"
	"io"
	"mime"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/andybalholm/brotli"
	"github.com/klauspost/compress/zstd"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/encoding/ianaindex"

	medusahttp "github.com/hitkey-io/medusago/packages/core/framework/src/http"
	"github.com/hitkey-io/medusago/packages/core/utils/src/dal"
)

// This file mirrors bodyparser.ts and the body-parser 2 parsers it uses
// (json strict, text, urlencoded extended) with the behaviour of their read
// step: the charset checks, Content-Encoding (gzip, deflate, br, zstd), the
// size limit and the errors.

// BodyParser returns the json/text/urlencoded parser for a config (nil =
// defaults), for ApiLoaderOptions.BodyParser. The ApiLoader only calls it
// for routes whose config is not false, after setting req.body ??= {}.
func BodyParser(kind string, cfg *medusahttp.BodyParserConfig) medusahttp.MiddlewareFunction {
	limit := int64(100 * 1024)
	preserve := false
	if cfg != nil {
		if cfg.SizeLimit != "" {
			if n, ok := parseBytes(cfg.SizeLimit); ok {
				limit = n
			}
		}
		preserve = cfg.PreserveRawBody
	}
	return func(req *medusahttp.MedusaRequest, res *medusahttp.MedusaResponse, next medusahttp.NextFunction) error {
		// body-parser 2 leaves req.body undefined for requests without a
		// body; Medusa's bodyparser sets req.body ??= {} first
		if req.Body == nil {
			req.Body = dal.NewRecord()
		}
		// onFinished.isFinished(req): an earlier parser read the body
		if _, done := req.Locals["_body"]; done {
			next(nil)
			return nil
		}
		if !hasBody(req) {
			next(nil)
			return nil
		}
		if !typeIs(req.Header.Get("Content-Type"), kind) {
			next(nil)
			return nil
		}

		// the text parser has no charset check: iconv decodes any charset it
		// knows
		charset := contentCharset(req.Header.Get("Content-Type"))
		if charset == "" {
			charset = "utf-8"
		}
		if (kind == "json" && !strings.HasPrefix(charset, "utf-")) ||
			(kind == "urlencoded" && charset != "utf-8" && charset != "iso-8859-1") {
			return &HttpError{StatusCode: 415, Message: `unsupported charset "` + strings.ToUpper(charset) + `"`}
		}
		// with verify (preserveRawBody), the charset must exist before reading
		if preserve && lookupCharset(charset) == nil {
			return &HttpError{StatusCode: 415, Message: `unsupported charset "` + strings.ToUpper(charset) + `"`}
		}

		contentEncoding := strings.ToLower(req.Header.Get("Content-Encoding"))
		if contentEncoding == "" {
			contentEncoding = "identity"
		}
		req.Locals["_body"] = true
		var raw []byte
		if contentEncoding == "identity" {
			var err error
			if raw, err = readIdentity(req, limit); err != nil {
				return err
			}
		} else {
			stream, err := decompressionStream(contentEncoding, req.Request.Body)
			if err != nil {
				return err
			}
			if raw, err = readLimited(stream, limit); err != nil {
				return err
			}
		}
		if preserve {
			req.RawBody = raw
		}
		enc := lookupCharset(charset)
		if enc == nil {
			return &HttpError{StatusCode: 415, Message: `unsupported charset "` + strings.ToUpper(charset) + `"`}
		}
		str := enc(raw)
		switch kind {
		case "json":
			if len(str) == 0 {
				req.Body = dal.NewRecord()
				break
			}
			if str[0] != '{' && str[0] != '[' {
				// undefined at the end: str.indexOf(undefined) looks for "undefined"
				first := "undefined"
				if m := firstNonWhitespaceRe.FindStringSubmatch(str); m != nil && m[1] != "" {
					first = m[1]
				}
				if first != "{" && first != "[" {
					return &HttpError{StatusCode: 400, Message: strictSyntaxError(str, first).Error()}
				}
			}
			if err := ValidateJSONLikeV8(str); err != nil {
				return &HttpError{StatusCode: 400, Message: err.Error()}
			}
			v, err := dal.DecodeOrderedJSON([]byte(str))
			if err != nil {
				return &HttpError{StatusCode: 400, Message: err.Error()}
			}
			req.Body = v
		case "text":
			req.Body = str
		case "urlencoded":
			if len(str) == 0 {
				req.Body = dal.NewRecord()
				break
			}
			if strings.Count(str, "&")+1 > 1000 {
				return &HttpError{StatusCode: 413, Message: "too many parameters"}
			}
			body, err := medusahttp.ParseQSBodyWithCharset(str, charset)
			if err != nil {
				return &HttpError{StatusCode: 400, Message: "The input exceeded the depth"}
			}
			req.Body = body
		}
		next(nil)
		return nil
	}
}

// firstNonWhitespaceRe mirrors FIRST_NON_WHITESPACE_REGEXP (the first
// character, "" at the end).
var firstNonWhitespaceRe = regexp.MustCompile(`^[\x20\x09\x0a\x0d]*([^\x20\x09\x0a\x0d]|$)`)

// readIdentity mirrors raw-body with the request Content-Length: a length
// above the limit is refused before reading, a body that does not match the
// length is an error.
func readIdentity(req *medusahttp.MedusaRequest, limit int64) ([]byte, error) {
	length := int64(-1)
	if cl := req.Header.Get("Content-Length"); cl != "" {
		if n, err := strconv.ParseInt(cl, 10, 64); err == nil {
			length = n
		}
	}
	if length > limit {
		return nil, &HttpError{StatusCode: 413, Message: "request entity too large"}
	}
	raw, err := io.ReadAll(io.LimitReader(req.Request.Body, limit+1))
	if err != nil {
		return nil, &HttpError{StatusCode: 400, Message: "request aborted"}
	}
	if int64(len(raw)) > limit {
		return nil, &HttpError{StatusCode: 413, Message: "request entity too large"}
	}
	if length >= 0 && int64(len(raw)) != length {
		return nil, &HttpError{StatusCode: 400, Message: "request size did not match content length"}
	}
	return raw, nil
}

// readLimited reads at most limit bytes, mirroring raw-body's limit.
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, &HttpError{StatusCode: 400, Message: zlibMessage(err)}
	}
	if int64(len(raw)) > limit {
		return nil, &HttpError{StatusCode: 413, Message: "request entity too large"}
	}
	return raw, nil
}

// decompressionStream mirrors createDecompressionStream of body-parser 2.
func decompressionStream(encoding string, body io.Reader) (io.Reader, error) {
	switch encoding {
	case "deflate":
		return &lazyReader{open: func() (io.Reader, error) {
			br := bufio.NewReader(body)
			// zlib checks the two header bytes as soon as it has them
			if h, _ := br.Peek(2); len(h) == 2 && (h[0]&0x0f != 8 || (uint(h[0])<<8|uint(h[1]))%31 != 0) {
				return nil, zlib.ErrHeader
			}
			return zlib.NewReader(br)
		}}, nil
	case "gzip":
		return &lazyReader{open: func() (io.Reader, error) {
			br := bufio.NewReader(body)
			// gunzip checks the magic bytes one by one
			if h, _ := br.Peek(2); (len(h) > 0 && h[0] != 0x1f) || (len(h) > 1 && h[1] != 0x8b) {
				return nil, gzip.ErrHeader
			}
			return gzip.NewReader(br)
		}}, nil
	case "br":
		return brotli.NewReader(body), nil
	case "zstd":
		return &lazyReader{open: func() (io.Reader, error) {
			d, err := zstd.NewReader(body)
			if err != nil {
				return nil, err
			}
			return d.IOReadCloser(), nil
		}}, nil
	}
	return nil, &HttpError{StatusCode: 415, Message: `unsupported content encoding "` + encoding + `"`}
}

// lazyReader opens the decompressor on the first read, so that header
// errors surface as read errors (like the zlib stream errors).
type lazyReader struct {
	open func() (io.Reader, error)
	r    io.Reader
	err  error
}

func (l *lazyReader) Read(p []byte) (int, error) {
	if l.r == nil && l.err == nil {
		l.r, l.err = l.open()
	}
	if l.err != nil {
		return 0, l.err
	}
	return l.r.Read(p)
}

// zlibMessage maps a decompression error to the message of the Node zlib
// error body-parser forwards (best effort: Go's decompressors report
// different conditions).
func zlibMessage(err error) string {
	switch {
	case errors.Is(err, gzip.ErrHeader), errors.Is(err, zlib.ErrHeader):
		return "incorrect header check"
	case errors.Is(err, gzip.ErrChecksum), errors.Is(err, zlib.ErrChecksum):
		return "incorrect data check"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "unexpected end of file"
	case errors.Is(err, zstd.ErrMagicMismatch):
		return "Unknown frame descriptor"
	}
	var corrupt flate.CorruptInputError
	if errors.As(err, &corrupt) {
		return "invalid block type"
	}
	if strings.HasPrefix(err.Error(), "brotli:") {
		return "Decompression failed"
	}
	return err.Error()
}

// lookupCharset mirrors iconv.encodingExists / iconv.decode: nil when the
// charset is unknown. UTF-8 is decoded like Buffer#toString (each invalid
// sequence becomes U+FFFD).
func lookupCharset(charset string) func([]byte) string {
	switch charset {
	case "utf-8", "utf8", "unicode-1-1-utf-8":
		return decodeUTF8
	case "iso-8859-1", "latin1", "binary", "l1":
		return decodeWith(charmap.ISO8859_1)
	}
	var enc encoding.Encoding
	if e, err := ianaindex.IANA.Encoding(charset); err == nil && e != nil {
		enc = e
	} else if e, err := htmlindex.Get(charset); err == nil && e != nil {
		enc = e
	}
	if enc == nil {
		return nil
	}
	return decodeWith(enc)
}

func decodeWith(enc encoding.Encoding) func([]byte) string {
	return func(b []byte) string {
		out, err := enc.NewDecoder().Bytes(b)
		if err != nil {
			return string(bytes.ToValidUTF8(b, []byte("�")))
		}
		return string(out)
	}
}

// decodeUTF8 decodes UTF-8 like the WHATWG decoder (Buffer#toString): each
// maximal invalid subsequence becomes one U+FFFD, a leading BOM is kept.
func decodeUTF8(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	var out strings.Builder
	for i := 0; i < len(b); {
		c := b[i]
		if c < 0x80 {
			out.WriteByte(c)
			i++
			continue
		}
		r, size := utf8.DecodeRune(b[i:])
		if r != utf8.RuneError || size > 1 {
			out.Write(b[i : i+size])
			i += size
			continue
		}
		// invalid: skip the lead byte and the continuation bytes that could
		// still have completed it
		n, lo, hi := 0, byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			n = 1
		case c == 0xE0:
			n, lo = 2, 0xA0
		case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
			n = 2
		case c == 0xED:
			n, hi = 2, 0x9F
		case c == 0xF0:
			n, lo = 3, 0x90
		case c >= 0xF1 && c <= 0xF3:
			n = 3
		case c == 0xF4:
			n, hi = 3, 0x8F
		}
		j := i + 1
		for k := 0; k < n && j < len(b); k++ {
			if b[j] < lo || b[j] > hi {
				break
			}
			lo, hi = 0x80, 0xBF
			j++
		}
		out.WriteString("�")
		i = j
	}
	return out.String()
}

func hasBody(req *medusahttp.MedusaRequest) bool {
	if len(req.TransferEncoding) > 0 || req.Header.Get("Transfer-Encoding") != "" {
		return true
	}
	cl := req.Header.Get("Content-Length")
	if cl == "" {
		return req.ContentLength > 0
	}
	_, err := strconv.ParseFloat(cl, 64)
	return err == nil
}

func typeIs(contentType, kind string) bool {
	if contentType == "" {
		return false
	}
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	switch kind {
	case "json":
		return mt == "application/json"
	case "text":
		return mt == "text/plain"
	case "urlencoded":
		return mt == "application/x-www-form-urlencoded"
	}
	return false
}

func contentCharset(contentType string) string {
	_, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return ""
	}
	return strings.ToLower(params["charset"])
}

var bytesRe = regexp.MustCompile(`(?i)^((-|\+)?(\d+(?:\.\d+)?)) *(kb|mb|gb|tb|pb|b)?$`)

// parseBytes mirrors the bytes package parse.
func parseBytes(s string) (int64, bool) {
	m := bytesRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n, true
		}
		return 0, false
	}
	f, _ := strconv.ParseFloat(m[1], 64)
	mult := map[string]float64{"": 1, "b": 1, "kb": 1 << 10, "mb": 1 << 20, "gb": 1 << 30, "tb": 1 << 40, "pb": 1 << 50}[strings.ToLower(m[4])]
	return int64(f * mult), true
}
