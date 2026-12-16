// Package uierr builds errors meant for the user to read.
//
// The backend does not know which language the UI is in, so it names the problem
// ("err.profileRunning|Shop A") and the frontend's errText turns that into a
// sentence. Every name needs an "err.<name>" entry in i18n.js or an ERR_ALIAS.
package uierr

import (
	"errors"
	"strings"
)

// New returns an error the UI can translate. args fill {0}, {1}… in the text.
func New(name string, args ...string) error {
	var b strings.Builder
	b.WriteString("err." + name)
	for _, a := range args {
		b.WriteString("|" + strings.ReplaceAll(a, "|", "/"))
	}
	return errors.New(b.String())
}
