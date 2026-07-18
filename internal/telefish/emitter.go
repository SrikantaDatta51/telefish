package telefish

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Emitter is the sink every collection path writes metrics to. In
// production it is a LineProtocolEmitter wrapping os.Stdout, per the
// inputs.execd protocol; tests use an in-memory fake.
type Emitter interface {
	Emit(measurement string, tags map[string]string, fields map[string]interface{}, ts time.Time)
}

// LineProtocolEmitter hand-encodes InfluxDB line protocol and writes it to
// an io.Writer. It deliberately avoids a third-party line-protocol library:
// with no Go toolchain available in this environment to compile against and
// verify a dependency's API, a small self-written encoder is the only piece
// whose exact output can be reasoned about and unit-tested with confidence.
type LineProtocolEmitter struct {
	mu sync.Mutex
	w  io.Writer
}

func NewLineProtocolEmitter(w io.Writer) *LineProtocolEmitter {
	return &LineProtocolEmitter{w: w}
}

func (e *LineProtocolEmitter) Emit(measurement string, tags map[string]string, fields map[string]interface{}, ts time.Time) {
	if len(fields) == 0 {
		// Mirrors telegraf accumulator semantics: a metric with no fields is
		// not a metric.
		return
	}
	line := encodeLine(measurement, tags, fields, ts)
	e.mu.Lock()
	defer e.mu.Unlock()
	io.WriteString(e.w, line)
}

func encodeLine(measurement string, tags map[string]string, fields map[string]interface{}, ts time.Time) string {
	var b strings.Builder
	b.WriteString(escapeMeasurement(measurement))

	tagKeys := make([]string, 0, len(tags))
	for k := range tags {
		if tags[k] == "" {
			continue
		}
		tagKeys = append(tagKeys, k)
	}
	sort.Strings(tagKeys)
	for _, k := range tagKeys {
		b.WriteByte(',')
		b.WriteString(escapeTag(k))
		b.WriteByte('=')
		b.WriteString(escapeTag(tags[k]))
	}

	fieldKeys := make([]string, 0, len(fields))
	for k := range fields {
		fieldKeys = append(fieldKeys, k)
	}
	sort.Strings(fieldKeys)

	b.WriteByte(' ')
	for i, k := range fieldKeys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(escapeTag(k))
		b.WriteByte('=')
		b.WriteString(encodeFieldValue(fields[k]))
	}

	b.WriteByte(' ')
	b.WriteString(strconv.FormatInt(ts.UnixNano(), 10))
	b.WriteByte('\n')
	return b.String()
}

var measurementReplacer = strings.NewReplacer(",", "\\,", " ", "\\ ")
var tagReplacer = strings.NewReplacer(",", "\\,", " ", "\\ ", "=", "\\=")
var stringFieldReplacer = strings.NewReplacer("\"", "\\\"", "\\", "\\\\")

func escapeMeasurement(s string) string {
	return measurementReplacer.Replace(s)
}

func escapeTag(s string) string {
	return tagReplacer.Replace(s)
}

func encodeFieldValue(v interface{}) string {
	switch val := v.(type) {
	case string:
		return "\"" + stringFieldReplacer.Replace(val) + "\""
	case bool:
		if val {
			return "true"
		}
		return "false"
	case int:
		return strconv.FormatInt(int64(val), 10) + "i"
	case int32:
		return strconv.FormatInt(int64(val), 10) + "i"
	case int64:
		return strconv.FormatInt(val, 10) + "i"
	case uint:
		return strconv.FormatUint(uint64(val), 10) + "i"
	case uint64:
		return strconv.FormatUint(val, 10) + "i"
	case float32:
		return strconv.FormatFloat(float64(val), 'f', -1, 32)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	default:
		return "\"" + stringFieldReplacer.Replace(fmt.Sprint(val)) + "\""
	}
}
