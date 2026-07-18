package telefish

import "time"

type fakeLogger struct{}

func (fakeLogger) Error(args ...interface{})                 {}
func (fakeLogger) Errorf(format string, args ...interface{}) {}
func (fakeLogger) Warn(args ...interface{})                  {}
func (fakeLogger) Warnf(format string, args ...interface{})  {}
func (fakeLogger) Info(args ...interface{})                  {}
func (fakeLogger) Infof(format string, args ...interface{})  {}
func (fakeLogger) Debug(args ...interface{})                 {}
func (fakeLogger) Debugf(format string, args ...interface{}) {}
func (fakeLogger) Trace(args ...interface{})                 {}
func (fakeLogger) Tracef(format string, args ...interface{}) {}

type emittedMetric struct {
	measurement string
	tags        map[string]string
	fields      map[string]interface{}
	ts          time.Time
}

type fakeEmitter struct {
	metrics []emittedMetric
}

func (e *fakeEmitter) Emit(measurement string, tags map[string]string, fields map[string]interface{}, ts time.Time) {
	e.metrics = append(e.metrics, emittedMetric{measurement: measurement, tags: tags, fields: fields, ts: ts})
}

type errAuth struct{}

func (errAuth) Error() string { return "authentication failed (HTTP 401)" }
