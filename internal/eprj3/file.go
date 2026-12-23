// Package eprj3 reads and edits the record files inside an .eprj3 project
// (.esch2, .epcb2) without touching any record that was not asked for.
package eprj3

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

// Head is the envelope in front of "||".
type Head struct {
	Type   string `json:"type"`
	Ticket int64  `json:"ticket"`
	ID     string `json:"id"`
}

type record struct {
	raw  string // original line, without newline
	head Head
	body string // empty for a deleted record
	doc  int    // index of the owning document
	new  bool   // written by us
}

// File is one parsed record file.
type File struct {
	recs     []record
	main     int // index of the SCH_PAGE or PCB document
	DocType  string
	DocUUID  string
	trailing bool // file ends with a newline
}

type docHead struct {
	DocType string `json:"docType"`
	UUID    string `json:"uuid"`
}

// Parse reads a record file. It must contain exactly one schematic page or PCB.
func Parse(data []byte) (*File, error) {
	if bytes.Contains(data, []byte("\r\n")) {
		return nil, fmt.Errorf("文件使用 CRLF 换行，不是合法的 eprj3 记录文件")
	}
	f := &File{main: -1}
	text := string(data)
	if strings.HasSuffix(text, "\n") {
		f.trailing = true
		text = strings.TrimSuffix(text, "\n")
	}
	doc := -1
	for i, line := range strings.Split(text, "\n") {
		r := record{raw: line, doc: doc}
		if strings.TrimSpace(line) != "" {
			headText, body, ok := strings.Cut(line, "||")
			if !ok {
				return nil, fmt.Errorf("第 %d 行不是记录：缺少 || 分隔符", i+1)
			}
			if err := json.Unmarshal([]byte(headText), &r.head); err != nil {
				return nil, fmt.Errorf("第 %d 行记录头无法解析：%w", i+1, err)
			}
			r.body = strings.TrimSuffix(body, "|")
			if r.body != "" && !json.Valid([]byte(r.body)) {
				return nil, fmt.Errorf("第 %d 行记录内容不是合法 JSON", i+1)
			}
			if r.head.Type == "DOCHEAD" {
				doc++
				r.doc = doc
				var h docHead
				if err := json.Unmarshal([]byte(r.body), &h); err != nil {
					return nil, fmt.Errorf("第 %d 行文档头无法解析：%w", i+1, err)
				}
				if h.DocType == "SCH_PAGE" || h.DocType == "PCB" {
					if f.main >= 0 {
						return nil, fmt.Errorf("文件包含多个图页或 PCB，暂不支持")
					}
					f.main, f.DocType, f.DocUUID = doc, h.DocType, h.UUID
				}
			}
		}
		f.recs = append(f.recs, r)
	}
	if f.main < 0 {
		return nil, fmt.Errorf("文件里没有图页或 PCB")
	}
	return f, nil
}

// Bytes returns the file content. An unedited file round-trips byte for byte.
func (f *File) Bytes() []byte {
	var b strings.Builder
	for i, r := range f.recs {
		if i > 0 {
			b.WriteByte('\n')
		}
		raw := r.raw
		if r.new && i == len(f.recs)-1 && !f.trailing {
			// Records are separated by "|\n"; at the end of the file a lone "|"
			// would be read as part of the content.
			raw = strings.TrimSuffix(raw, "|")
		}
		b.WriteString(raw)
	}
	if f.trailing {
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// Body returns the live content of one record in the main document.
func (f *File) Body(typ, id string) (string, bool) {
	i := f.find(typ, id)
	if i < 0 || f.recs[i].body == "" {
		return "", false
	}
	return f.recs[i].body, true
}

// find returns the last record of that identity; later records win.
func (f *File) find(typ, id string) int {
	for i := len(f.recs) - 1; i >= 0; i-- {
		r := f.recs[i]
		if r.doc == f.main && r.head.Type == typ && r.head.ID == id {
			return i
		}
	}
	return -1
}

func (f *File) nextTicket() int64 {
	var max int64
	for _, r := range f.recs {
		if r.doc == f.main && r.head.Ticket > max {
			max = r.head.Ticket
		}
	}
	return max + 1
}

// Fields is a set of record fields, values kept exactly as written.
type Fields map[string]json.RawMessage

// Op is one requested change in the main document.
type Op struct {
	Op     string `json:"op"` // add, set or delete
	Type   string `json:"type"`
	ID     string `json:"id"`
	Expect Fields `json:"expect,omitempty"` // what the author saw; required for set and delete
	Set    Fields `json:"set,omitempty"`    // fields to replace
	// Body is the complete content of an added record.
	Body json.RawMessage `json:"body,omitempty"`
}

// ConflictError means the project no longer matches what the change was based on.
type ConflictError struct{ Reason string }

func (e *ConflictError) Error() string { return "内容已变化：" + e.Reason }

// Apply performs one change in memory.
func (f *File) Apply(op Op) error {
	name := op.Type + " " + op.ID
	if op.Type == "" || op.ID == "" {
		return fmt.Errorf("改动缺少 type 或 id")
	}
	if op.Type == "DOCHEAD" || op.Type == "META" {
		return fmt.Errorf("不允许修改 %s", op.Type)
	}
	i := f.find(op.Type, op.ID)
	switch op.Op {
	case "add":
		var body map[string]json.RawMessage
		if err := json.Unmarshal(op.Body, &body); err != nil || len(body) == 0 {
			return fmt.Errorf("%s：新增记录需要完整的 body 对象", name)
		}
		if f.idUsed(op.ID) {
			return &ConflictError{name + " 的 id 已被使用"}
		}
		var compact bytes.Buffer
		if err := json.Compact(&compact, op.Body); err != nil {
			return err
		}
		return f.append(Head{op.Type, f.nextTicket(), op.ID}, compact.String())
	case "set", "delete":
		if len(op.Expect) == 0 {
			return fmt.Errorf("%s：修改和删除必须带 expect，说明改动基于什么内容", name)
		}
		if i < 0 || f.recs[i].body == "" {
			return &ConflictError{name + " 不存在"}
		}
		if err := Match(f.recs[i].body, op.Expect); err != nil {
			return &ConflictError{name + " " + err.Error()}
		}
		h := Head{op.Type, f.nextTicket(), op.ID}
		if op.Op == "delete" {
			return f.replace(i, h, "")
		}
		if len(op.Set) == 0 {
			return fmt.Errorf("%s：set 不能为空", name)
		}
		body, err := setFields(f.recs[i].body, op.Set)
		if err != nil {
			return fmt.Errorf("%s：%w", name, err)
		}
		return f.replace(i, h, body)
	default:
		return fmt.Errorf("%s：未知操作 %q", name, op.Op)
	}
}

func (f *File) idUsed(id string) bool {
	for _, r := range f.recs {
		if r.doc == f.main && r.head.ID == id {
			return true
		}
	}
	return false
}

func render(h Head, body string) (string, error) {
	head, err := json.Marshal(h)
	return string(head) + "||" + body + "|", err
}

func (f *File) replace(i int, h Head, body string) error {
	raw, err := render(h, body)
	if err != nil {
		return err
	}
	f.recs[i] = record{raw: raw, head: h, body: body, doc: f.main, new: true}
	return nil
}

func (f *File) append(h Head, body string) error {
	raw, err := render(h, body)
	if err != nil {
		return err
	}
	last := -1
	for i, r := range f.recs {
		if r.doc == f.main && r.raw != "" {
			last = i
		}
	}
	// The final record of a file is written without its closing "|".
	if !strings.HasSuffix(f.recs[last].raw, "|") {
		f.recs[last].raw += "|"
	}
	f.recs = append(f.recs, record{})
	copy(f.recs[last+2:], f.recs[last+1:])
	f.recs[last+1] = record{raw: raw, head: h, body: body, doc: f.main, new: true}
	return nil
}

// Match checks that every wanted field has the same JSON value in body.
func Match(body string, want Fields) error {
	var got map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		return err
	}
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			return fmt.Errorf("没有字段 %s", k)
		}
		var a, b any
		if err := json.Unmarshal(w, &a); err != nil {
			return err
		}
		if err := json.Unmarshal(g, &b); err != nil {
			return err
		}
		if !reflect.DeepEqual(a, b) {
			return fmt.Errorf("%s 应为 %s，实际为 %s", k, w, g)
		}
	}
	return nil
}

// setFields replaces existing fields and keeps the order and text of the rest.
func setFields(body string, set Fields) (string, error) {
	dec := json.NewDecoder(strings.NewReader(body))
	if _, err := dec.Token(); err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteByte('{')
	done := 0
	for first := true; dec.More(); first = false {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		key, ok := tok.(string)
		if !ok {
			return "", fmt.Errorf("记录内容不是对象")
		}
		var val json.RawMessage
		if err := dec.Decode(&val); err != nil {
			return "", err
		}
		if v, ok := set[key]; ok {
			var c bytes.Buffer
			if err := json.Compact(&c, v); err != nil {
				return "", err
			}
			val = c.Bytes()
			done++
		}
		if !first {
			b.WriteByte(',')
		}
		k, err := json.Marshal(key)
		if err != nil {
			return "", err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(val)
	}
	b.WriteByte('}')
	if done != len(set) {
		for k := range set {
			if err := Match(body, Fields{k: json.RawMessage("null")}); err != nil && strings.HasPrefix(err.Error(), "没有字段") {
				return "", err
			}
		}
		return "", fmt.Errorf("字段重复，无法安全修改")
	}
	return b.String(), nil
}

// Verify checks that the change is present in this file.
func (f *File) Verify(op Op) error {
	body, live := f.Body(op.Type, op.ID)
	name := op.Type + " " + op.ID
	if op.Op == "delete" {
		if live {
			return fmt.Errorf("%s 仍然存在", name)
		}
		return nil
	}
	if !live {
		return fmt.Errorf("%s 不存在", name)
	}
	want := op.Set
	if op.Op == "add" {
		want = nil
		if err := json.Unmarshal(op.Body, &want); err != nil {
			return err
		}
	}
	if err := Match(body, want); err != nil {
		return fmt.Errorf("%s %w", name, err)
	}
	return nil
}
