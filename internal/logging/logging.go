// Package logging owns chrome-mask.log.
//
// Logging is OPT-IN: a default run writes no log file at all. The log records
// profile IDs, the flags each profile launches with and proxy-bridge addresses
// — genuinely useful when something breaks, but not something to leave
// accumulating on disk unasked, least of all for a tool whose whole point is
// leaving less of a trace.
//
// The destination is swapped live rather than only at startup, so the settings
// toggle takes effect without a restart.
package logging

import (
	"fmt"
	"io"
	"log"
	"os"
	"sync"
	"time"
)

// FileName is the log's name; it lands next to the executable because the app
// runs with its own directory as the working directory.
const FileName = "chrome-mask.log"

var (
	mu   sync.Mutex
	file *os.File
)

func init() {
	// A windowsgui build has no stderr, so log's default destination is a dead
	// handle rather than a console. Discard explicitly until told otherwise.
	log.SetOutput(io.Discard)
	log.SetFlags(log.LstdFlags | log.Lshortfile)
}

// SetEnabled opens or closes the log file. Calling it with the state it is
// already in is a no-op, so the settings page can call it unconditionally.
func SetEnabled(on bool) error {
	mu.Lock()
	defer mu.Unlock()
	if on == (file != nil) {
		return nil
	}
	if !on {
		// Point log elsewhere BEFORE closing, or a concurrent log.Printf could
		// write to a closed handle.
		log.SetOutput(io.Discard)
		err := file.Close()
		file = nil
		return err
	}
	f, err := os.OpenFile(FileName, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	file = f
	log.SetOutput(redactingWriter{f})
	log.Printf("logging enabled")
	return nil
}

// Emergency writes a message to the log file even when logging is switched off,
// and reports the file it wrote to ("" if it could not).
//
// For failures that stop the app from starting. A windowsgui binary has no
// console to complain to, so without this a startup panic is a silent
// disappearance — the window simply never opens. Opting out of routine logging
// is not the same as opting out of being told why the app won't start, so this
// one path ignores the preference.
func Emergency(format string, a ...any) string {
	mu.Lock()
	defer mu.Unlock()

	line := time.Now().Format("2006/01/02 15:04:05") + " FATAL " + Redact(fmt.Sprintf(format, a...)) + "\n"
	if file != nil {
		_, _ = file.WriteString(line)
		return FileName
	}
	f, err := os.OpenFile(FileName, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return ""
	}
	defer f.Close()
	if _, err := f.WriteString(line); err != nil {
		return ""
	}
	return FileName
}

// Enabled reports whether the log file is currently open.
func Enabled() bool {
	mu.Lock()
	defer mu.Unlock()
	return file != nil
}
