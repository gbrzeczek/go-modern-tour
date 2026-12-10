package typedata

import (
	"bytes"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	in := map[string][]byte{"fmt": []byte("abc"), "golang.org/x/tour/pic": {}, "io": bytes.Repeat([]byte{7}, 300)}
	var buf bytes.Buffer
	if err := Write(&buf, in); err != nil {
		t.Fatal(err)
	}
	out, err := Read(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip mismatch: %v", out)
	}
	if _, err := Read(buf.Bytes()[:buf.Len()-1]); err == nil {
		t.Error("truncated archive should fail")
	}
	if _, err := Read([]byte("nope")); err == nil {
		t.Error("bad magic should fail")
	}
}
