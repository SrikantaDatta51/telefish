package telefish

import (
	"fmt"
	"os"
	"strings"
	"time"
)

// Logger is the logging surface every telefish component depends on.
// It intentionally mirrors Telegraf's plugin Logger interface so code ported
// from the in-tree plugin scaffold needed no call-site changes.
type Logger interface {
	Error(args ...interface{})
	Errorf(format string, args ...interface{})
	Warn(args ...interface{})
	Warnf(format string, args ...interface{})
	Info(args ...interface{})
	Infof(format string, args ...interface{})
	Debug(args ...interface{})
	Debugf(format string, args ...interface{})
	Trace(args ...interface{})
	Tracef(format string, args ...interface{})
}

const maxLogLineBytes = 2000

var levelOrder = map[string]int{
	"error": 0,
	"warn":  1,
	"info":  2,
	"debug": 3,
	"trace": 4,
}

// StderrLogger writes level-filtered, timestamped log lines to stderr only.
//
// This is load-bearing, not stylistic: Telegraf's inputs.execd reads metrics
// from telefish's stdout as a raw line-protocol stream. A single log line
// on stdout would be parsed as a malformed metric and could desync or kill
// the execd pipe. All logging must go through this type, never fmt.Print* to
// stdout.
type StderrLogger struct {
	prefix string
	level  int
}

func NewStderrLogger(prefix, level string) *StderrLogger {
	lvl, ok := levelOrder[strings.ToLower(level)]
	if !ok {
		lvl = levelOrder["info"]
	}
	return &StderrLogger{prefix: prefix, level: lvl}
}

func (l *StderrLogger) log(level, msg string) {
	if levelOrder[level] > l.level {
		return
	}
	if len(msg) > maxLogLineBytes {
		msg = msg[:maxLogLineBytes] + fmt.Sprintf("...[snipped %d bytes]", len(msg)-maxLogLineBytes)
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	fmt.Fprintf(os.Stderr, "%s [%s] %s: %s\n", ts, strings.ToUpper(level), l.prefix, msg)
}

func (l *StderrLogger) Error(args ...interface{})                 { l.log("error", fmt.Sprint(args...)) }
func (l *StderrLogger) Errorf(format string, args ...interface{}) { l.log("error", fmt.Sprintf(format, args...)) }
func (l *StderrLogger) Warn(args ...interface{})                  { l.log("warn", fmt.Sprint(args...)) }
func (l *StderrLogger) Warnf(format string, args ...interface{})  { l.log("warn", fmt.Sprintf(format, args...)) }
func (l *StderrLogger) Info(args ...interface{})                  { l.log("info", fmt.Sprint(args...)) }
func (l *StderrLogger) Infof(format string, args ...interface{})  { l.log("info", fmt.Sprintf(format, args...)) }
func (l *StderrLogger) Debug(args ...interface{})                 { l.log("debug", fmt.Sprint(args...)) }
func (l *StderrLogger) Debugf(format string, args ...interface{}) { l.log("debug", fmt.Sprintf(format, args...)) }
func (l *StderrLogger) Trace(args ...interface{})                 { l.log("trace", fmt.Sprint(args...)) }
func (l *StderrLogger) Tracef(format string, args ...interface{}) { l.log("trace", fmt.Sprintf(format, args...)) }
