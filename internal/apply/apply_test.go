package apply

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zhoushoujianwork/eprj3-lab/internal/client"
	"github.com/zhoushoujianwork/eprj3-lab/internal/eprj3"
)

const page = `{"type":"DOCHEAD","ticket":3}||{"docType":"SCH_PAGE","uuid":"p1"}|
{"type":"ATTR","ticket":10,"id":"a1"}||{"value":"R1"}`

// editor mimics the official one: it follows the disk, and Save writes pending edits.
type editor struct {
	path    string
	pending string // unsaved content
	stuck   bool   // never picks up disk changes
	saveErr error
	onRead  func()
}

func (e *editor) Show(string) error { return nil }
func (e *editor) Save(string) error {
	if e.saveErr == nil && e.pending != "" {
		return os.WriteFile(e.path, []byte(e.pending), 0o644)
	}
	return e.saveErr
}
func (e *editor) Source(string) (string, error) {
	if e.onRead != nil {
		e.onRead()
	}
	if e.stuck {
		return page, nil
	}
	b, err := os.ReadFile(e.path)
	return string(b), err
}

type validator func(content string) ([]client.Problem, error)

func (v validator) Validate(file string) ([]client.Problem, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	return v(string(b))
}

func clean(string) ([]client.Problem, error) { return nil, nil }

func change(from, to string) Change {
	q := func(s string) eprj3.Fields { b, _ := json.Marshal(s); return eprj3.Fields{"value": b} }
	return Change{File: "P1.esch2", Ops: []eprj3.Op{{Op: "set", Type: "ATTR", ID: "a1", Expect: q(from), Set: q(to)}}}
}

func setup(t *testing.T, v validator) (string, *editor, *Applier) {
	t.Helper()
	root := t.TempDir()
	e := &editor{path: filepath.Join(root, "P1.esch2")}
	if err := os.WriteFile(e.path, []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, e, &Applier{Editor: e, Validator: v, SnapshotDir: t.TempDir(), SyncTimeout: 20 * time.Millisecond, Poll: time.Millisecond}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestApplied(t *testing.T) {
	root, e, a := setup(t, clean)
	r := a.Run(root, change("R1", "R9"))
	if r.Status != Applied || !strings.Contains(read(t, e.path), `"value":"R9"`) {
		t.Fatalf("%+v", r)
	}
	if read(t, r.Snapshot) != page {
		t.Error("快照不是写入前的内容")
	}
	left, _ := os.ReadDir(root)
	if len(left) != 1 {
		t.Errorf("工程目录留下了临时文件：%v", left)
	}
}

func TestUnsavedEditIsKept(t *testing.T) {
	root, e, a := setup(t, clean)
	e.pending = strings.Replace(page, "R1", "R6", 1)
	if r := a.Run(root, change("R1", "R9")); r.Status != Rejected {
		t.Fatalf("%+v", r)
	}
	if read(t, e.path) != e.pending {
		t.Error("用户未保存的修改丢失")
	}
}

func TestRejectedWithoutWriting(t *testing.T) {
	bad := []client.Problem{{Severity: "error", Code: "X", ID: "a1"}}
	cases := map[string]func(*editor, *Applier, *Change){
		"保存失败": func(e *editor, _ *Applier, _ *Change) { e.saveErr = errors.New("x") },
		"校验不可用": func(_ *editor, a *Applier, _ *Change) {
			a.Validator = validator(func(string) ([]client.Problem, error) { return nil, errors.New("x") })
		},
		"新增错误": func(_ *editor, a *Applier, _ *Change) {
			a.Validator = validator(func(s string) ([]client.Problem, error) {
				if strings.Contains(s, "R9") {
					return bad, nil
				}
				return nil, nil
			})
		},
		"校验期间被修改": func(e *editor, a *Applier, _ *Change) {
			a.Validator = validator(func(string) ([]client.Problem, error) {
				return nil, os.WriteFile(e.path, []byte(page+"|\n"), 0o644)
			})
		},
		"目录外":  func(_ *editor, _ *Applier, c *Change) { c.File = "../P1.esch2" },
		"其他类型": func(_ *editor, _ *Applier, c *Change) { c.File = "x.eprj3" },
		"空改动":  func(_ *editor, _ *Applier, c *Change) { c.Ops = nil },
	}
	for name, prep := range cases {
		t.Run(name, func(t *testing.T) {
			root, e, a := setup(t, clean)
			c := change("R1", "R9")
			prep(e, a, &c)
			if r := a.Run(root, c); r.Status != Rejected {
				t.Errorf("%+v", r)
			}
			if strings.Contains(read(t, e.path), "R9") {
				t.Error("被拒绝的改动写进了工程")
			}
		})
	}
}

func TestExistingErrorsDoNotBlock(t *testing.T) {
	root, _, a := setup(t, func(string) ([]client.Problem, error) {
		return []client.Problem{{Severity: "error", Code: "SCHEMA_REQUIRED", ID: "PREFERENCE"}}, nil
	})
	if r := a.Run(root, change("R1", "R9")); r.Status != Applied {
		t.Fatalf("%+v", r)
	}
}

func TestSymlinkOutsideProject(t *testing.T) {
	root, _, a := setup(t, clean)
	out := filepath.Join(t.TempDir(), "o.esch2")
	if err := os.WriteFile(out, []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(root, "l.esch2")); err != nil {
		t.Skip(err)
	}
	c := change("R1", "R9")
	c.File = "l.esch2"
	if r := a.Run(root, c); r.Status != Rejected || read(t, out) != page {
		t.Fatalf("%+v", r)
	}
}

func TestRollback(t *testing.T) {
	root, e, a := setup(t, clean)
	e.stuck = true
	if r := a.Run(root, change("R1", "R9")); r.Status != RolledBack || read(t, e.path) != page {
		t.Fatalf("%+v", r)
	}
}

func TestRollbackNeverOverwritesNewerEdits(t *testing.T) {
	root, e, a := setup(t, clean)
	newer := strings.Replace(page, "R1", "R5", 1)
	e.stuck = true
	e.onRead = func() { os.WriteFile(e.path, []byte(newer), 0o644) }
	if r := a.Run(root, change("R1", "R9")); r.Status != Unknown || read(t, e.path) != newer {
		t.Fatalf("%+v", r)
	}
}
