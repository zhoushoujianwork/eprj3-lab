package client

import (
	"strings"
	"testing"
)

// Replies recorded from the official client 4.1.123.
func TestDecode(t *testing.T) {
	v, err := decode([]byte(`{"isError":false,"content":[{"type":"text","text":"{\n  \"ok\": true,\n  \"path\": \"doctor\",\n  \"data\": {\"connected\": false}\n}"}]}`))
	if err != nil || string(v) != `{"connected": false}` {
		t.Errorf("%s %v", v, err)
	}
	_, err = decode([]byte(`{"isError":true,"content":[{"type":"text","text":"{\"ok\":false,\"error\":{\"code\":\"FORMAT_VALIDATE_FAILED\",\"message\":\"ENOENT\"}}"}]}`))
	if err == nil || !strings.Contains(err.Error(), "ENOENT") {
		t.Errorf("%v", err)
	}
	for _, s := range []string{`{"content":[]}`, `{"content":[{"text":"hello"}]}`, `{"content":[{"text":"{\"ok\":true}"}]}`} {
		if _, err := decode([]byte(s)); err == nil {
			t.Errorf("应报错：%s", s)
		}
	}
}
