package telefish

import (
	"strings"
	"testing"
	"time"
)

func TestEncodeLine_TagsAndFieldsSortedAndEscaped(t *testing.T) {
	ts := time.Unix(0, 1700000000000000000)
	line := encodeLine("redfish power",
		map[string]string{"b tag": "v1", "a=tag": "v,2"},
		map[string]interface{}{"consumed_watts": 450.5, "name": "PS 1"},
		ts)

	want := `redfish\ power,a\=tag=v\,2,b\ tag=v1 consumed_watts=450.5,name="PS 1" 1700000000000000000` + "\n"
	if line != want {
		t.Errorf("encodeLine =\n%q\nwant\n%q", line, want)
	}
}

func TestEncodeLine_EmptyTagsAreOmitted(t *testing.T) {
	ts := time.Unix(0, 1700000000000000000)
	line := encodeLine("redfish_registry", map[string]string{"target_id": "", "az": ""},
		map[string]interface{}{"active": int64(3)}, ts)
	if strings.Contains(line, ",") {
		t.Errorf("expected no tags in output, got %q", line)
	}
}

func TestEncodeFieldValue_TypeEncoding(t *testing.T) {
	cases := []struct {
		in   interface{}
		want string
	}{
		{int64(42), "42i"},
		{int(7), "7i"},
		{uint64(9), "9i"},
		{3.5, "3.5"},
		{true, "true"},
		{false, "false"},
		{"hi \"there\"", `"hi \"there\""`},
	}
	for _, c := range cases {
		got := encodeFieldValue(c.in)
		if got != c.want {
			t.Errorf("encodeFieldValue(%#v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestLineProtocolEmitter_NoFieldsIsNoOp(t *testing.T) {
	var sb strings.Builder
	e := NewLineProtocolEmitter(&sb)
	e.Emit("redfish_power", map[string]string{"target_id": "t1"}, nil, time.Now())
	if sb.Len() != 0 {
		t.Errorf("expected no output for a metric with no fields, got %q", sb.String())
	}
}

func TestLineProtocolEmitter_WritesOneLinePerEmit(t *testing.T) {
	var sb strings.Builder
	e := NewLineProtocolEmitter(&sb)
	now := time.Now()
	e.Emit("redfish_power", map[string]string{"target_id": "t1"}, map[string]interface{}{"consumed_watts": 100.0}, now)
	e.Emit("redfish_power", map[string]string{"target_id": "t2"}, map[string]interface{}{"consumed_watts": 200.0}, now)

	lines := strings.Split(strings.TrimRight(sb.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(lines), sb.String())
	}
}
