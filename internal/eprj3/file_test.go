package eprj3

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// Shape taken from files written by the official client 4.1.123.
const page = `{"type":"DOCHEAD","ticket":6}||{"docType":"SYMBOL","uuid":"s1"}|
{"type":"ATTR","ticket":900,"id":"a1"}||{"value":"in symbol","key":"Name"}|
{"type":"DOCHEAD","ticket":3}||{"docType":"SCH_PAGE","uuid":"p1"}|
{"type":"META","ticket":3,"id":"META"}||{"title":"P1"}|
{"type":"ATTR","ticket":10,"id":"a1"}||{"x":490,"value":"R1","key":"Designator","note":"<厚膜> & 10kΩ"}|
{"type":"LINE","ticket":11,"id":"dead"}|||
{"type":"LINE","ticket":12,"id":"l1"}||{"startX":380,"endX":480}`

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func parse(t *testing.T, s string) *File {
	t.Helper()
	f, err := Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestRoundTrip(t *testing.T) {
	for _, s := range []string{page, page + "|\n", page + "\n"} {
		if got := string(parse(t, s).Bytes()); got != s {
			t.Errorf("内容被改变：\n%s", got)
		}
	}
}

func TestSetTouchesOnlyTheTargetRecord(t *testing.T) {
	f := parse(t, page)
	if err := f.Apply(Op{Op: "set", Type: "ATTR", ID: "a1", Expect: Fields{"value": raw(`"R1"`)}, Set: Fields{"value": raw(`"R9"`)}}); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(page, `"ticket":10,"id":"a1"}||{"x":490,"value":"R1"`, `"ticket":13,"id":"a1"}||{"x":490,"value":"R9"`, 1)
	if got := string(f.Bytes()); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestAddAndDelete(t *testing.T) {
	f := parse(t, page)
	add := Op{Op: "add", Type: "LINE", ID: "new", Body: raw(`{"startX": 1}`)}
	del := Op{Op: "delete", Type: "LINE", ID: "l1", Expect: Fields{"startX": raw("380")}}
	for _, op := range []Op{add, del} {
		if err := f.Apply(op); err != nil {
			t.Fatal(err)
		}
	}
	g := parse(t, string(f.Bytes()))
	for _, op := range []Op{add, del} {
		if err := g.Verify(op); err != nil {
			t.Error(err)
		}
	}
	if !strings.HasSuffix(string(f.Bytes()), "{\"type\":\"LINE\",\"ticket\":14,\"id\":\"l1\"}|||\n{\"type\":\"LINE\",\"ticket\":13,\"id\":\"new\"}||{\"startX\":1}") {
		t.Errorf("记录格式不对：\n%s", f.Bytes())
	}
}

func TestLastRecordHasNoTerminator(t *testing.T) {
	seen := Fields{"startX": raw("380")}
	for tail, want := range map[string]string{"": `{"startX":1,"endX":480}`, "|\n": `{"startX":1,"endX":480}|` + "\n"} {
		f := parse(t, page+tail)
		if err := f.Apply(Op{Op: "set", Type: "LINE", ID: "l1", Expect: seen, Set: Fields{"startX": raw("1")}}); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(string(f.Bytes()), want) {
			t.Errorf("结尾不对：%q", f.Bytes()[len(f.Bytes())-40:])
		}
	}
}

func TestRefusals(t *testing.T) {
	seen := Fields{"value": raw(`"R1"`)}
	cases := []struct {
		name     string
		op       Op
		conflict bool
	}{
		{"内容已变", Op{Op: "set", Type: "ATTR", ID: "a1", Expect: Fields{"value": raw(`"R2"`)}, Set: seen}, true},
		{"记录不存在", Op{Op: "set", Type: "ATTR", ID: "zz", Expect: seen, Set: seen}, true},
		{"记录已删除", Op{Op: "delete", Type: "LINE", ID: "dead", Expect: seen}, true},
		{"id 已使用", Op{Op: "add", Type: "LINE", ID: "a1", Body: raw(`{"x":1}`)}, true},
		{"没有 expect", Op{Op: "delete", Type: "ATTR", ID: "a1"}, false},
		{"字段拼错", Op{Op: "set", Type: "ATTR", ID: "a1", Expect: seen, Set: Fields{"valeu": raw(`"R9"`)}}, false},
		{"文档头", Op{Op: "delete", Type: "META", ID: "META", Expect: Fields{"title": raw(`"P1"`)}}, false},
		{"未知操作", Op{Op: "move", Type: "ATTR", ID: "a1"}, false},
	}
	for _, c := range cases {
		f := parse(t, page)
		err := f.Apply(c.op)
		var conflict *ConflictError
		if err == nil || errors.As(err, &conflict) != c.conflict {
			t.Errorf("%s：err = %v", c.name, err)
		}
		if string(f.Bytes()) != page {
			t.Errorf("%s：被拒绝的改动仍修改了内容", c.name)
		}
	}
}

func TestParseRejectsBrokenFiles(t *testing.T) {
	for _, s := range []string{"", page + "|\n{\"type\":\"ATTR\",\"ticket\":BROKEN", page + "|\nnot a record", strings.ReplaceAll(page, "\n", "\r\n")} {
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("应拒绝：%.60q", s)
		}
	}
}
