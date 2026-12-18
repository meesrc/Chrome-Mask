package logging

import (
	"io"
	"regexp"
	"strings"
)

// Redaction happens at the sink, not at each call site: a proxy URL can reach
// the log from launch arguments, a wrapped error, or a JS stack trace, and one
// forgotten call site is all it takes to write a password to disk. Call sites
// should still avoid logging proxy addresses; this is the backstop.
//
// It deliberately over-matches. Masking an innocent "@" in a URL path costs a
// little readability; missing one credential costs the user a proxy.
var (
	// url.Parse errors quote the whole input, and a malformed password may
	// contain the spaces that would otherwise end a token.
	quotedURL = regexp.MustCompile("(?i)([\"'`][a-z][a-z0-9+.\\-]*://)[^\"'`\\r\\n]*@")
	atToken   = regexp.MustCompile(`[^\s"'<>]*@[^\s"'<>]*`)
	// host:port:user:pass. A file:line:col position has only three fields, so
	// stack traces are left alone.
	fourField = regexp.MustCompile(`([\w\-]+(?:\.[\w\-]+)+:\d{1,5}):[^\s:"']+:[^\s"']+`)
	authValue = regexp.MustCompile(`(?i)(proxy-authorization["']?\s*[:=]\s*["'\[]*\w+\s+)[^\s"'\]]+`)

	// A node's share link is a credential from end to end — the VMess form is
	// one base64 blob with no "@" for the rules above to catch.
	shareLink = regexp.MustCompile(`(?i)\b(vless|vmess|trojan|ss)://[^\s"'<>]+`)

	schemeRe  = regexp.MustCompile(`(?i)[a-z][a-z0-9+.\-]*://`)
	dottedRe  = regexp.MustCompile(`^(?:[\w\-]+(?:\.[\w\-]+)+|\[[0-9A-Fa-f:]+\])(?::\d{1,5})?(?:/\S*)?$`)
	addressRe = regexp.MustCompile(`^(?:[\w\-]+(?:\.[\w\-]+)+|\[[0-9A-Fa-f:]+\]):\d{1,5}$`)
)

// Redact masks proxy credentials in s.
func Redact(s string) string {
	s = shareLink.ReplaceAllString(s, "${1}://***")
	s = quotedURL.ReplaceAllString(s, "${1}***@")
	s = atToken.ReplaceAllStringFunc(s, redactToken)
	s = fourField.ReplaceAllString(s, "${1}:***")
	return authValue.ReplaceAllString(s, "${1}***")
}

// redactToken handles one whitespace-delimited token containing "@".
//
// Both orders are in use — user:pass@host:port and the import shorthand
// host:port@user:pass — and a numeric password makes the two look alike. The
// address is therefore kept only when it is unmistakably on the right; in every
// other case the whole token is masked rather than guessed at.
func redactToken(tok string) string {
	if !strings.Contains(tok, ":") {
		return tok // an e-mail address or a lone "@", not a credential
	}
	prefix, rest := "", tok
	if loc := schemeRe.FindStringIndex(tok); loc != nil {
		prefix, rest = tok[:loc[1]], tok[loc[1]:]
	}
	at := strings.LastIndexByte(rest, '@')
	if at < 0 {
		return tok[:strings.IndexByte(tok, '@')+1] + "***"
	}
	left, right := rest[:at], rest[at+1:]
	if prefix != "" && dottedRe.MatchString(right) && !addressRe.MatchString(left) {
		return prefix + "***@" + right
	}
	return prefix + "***"
}

// redactingWriter masks credentials in everything written through it. The log
// package issues exactly one Write per message, so a credential is never split
// across two calls.
type redactingWriter struct{ w io.Writer }

func (r redactingWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(r.w, Redact(string(p))); err != nil {
		return 0, err
	}
	// Report the caller's length: a shorter count reads as a failed write.
	return len(p), nil
}
