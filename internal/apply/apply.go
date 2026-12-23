// Package apply writes a change into a live .eprj3 project and proves that it
// arrived, or puts the project back.
package apply

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zhoushoujianwork/eprj3-lab/internal/client"
	"github.com/zhoushoujianwork/eprj3-lab/internal/eprj3"
)

// Change is what an AI may submit: one file and the edits in it.
type Change struct {
	File string     `json:"file"` // relative to the project folder
	Ops  []eprj3.Op `json:"ops"`
}

// Editor is the official editor window that has the project open.
type Editor interface {
	Show(doc string) error
	Save(docType string) error
	Source(doc string) (string, error)
}

// Validator is the official format validator.
type Validator interface {
	Validate(file string) ([]client.Problem, error)
}

// Status says what state the project was left in.
type Status string

const (
	Applied    Status = "applied"     // written and confirmed in the editor
	Rejected   Status = "rejected"    // nothing was written
	RolledBack Status = "rolled_back" // written, not confirmed, original restored
	Unknown    Status = "unknown"     // needs a person to look
)

// Result reports one run.
type Result struct {
	Status   Status `json:"status"`
	Reason   string `json:"reason,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
	SyncMS   int64  `json:"syncMs,omitempty"`
}

// Applier runs changes.
type Applier struct {
	Editor      Editor
	Validator   Validator
	SnapshotDir string
	SyncTimeout time.Duration
	Poll        time.Duration
}

func rejected(format string, a ...any) Result {
	return Result{Status: Rejected, Reason: fmt.Sprintf(format, a...)}
}

// Run applies the change to the project folder root.
func (a *Applier) Run(root string, ch Change) Result {
	path, err := resolve(root, ch.File)
	if err != nil {
		return rejected("%v", err)
	}
	if len(ch.Ops) == 0 {
		return rejected("改动为空")
	}
	first, err := readFile(path)
	if err != nil {
		return rejected("%v", err)
	}
	// Save first: a disk write silently discards unsaved edits.
	if err := a.Editor.Show(first.DocUUID); err != nil {
		return rejected("打开目标文档失败：%v", err)
	}
	if err := a.Editor.Save(first.DocType); err != nil {
		return rejected("写入前保存失败：%v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		return rejected("%v", err)
	}
	f, err := eprj3.Parse(before)
	if err != nil {
		return rejected("%v", err)
	}
	for _, op := range ch.Ops {
		if err := f.Apply(op); err != nil {
			return rejected("%v", err)
		}
	}
	after := f.Bytes()
	for _, op := range ch.Ops {
		if err := f.Verify(op); err != nil {
			return rejected("同一批改动互相冲突：%v", err)
		}
	}

	snap, err := a.snapshot(path, before)
	if err != nil {
		return rejected("保存快照失败：%v", err)
	}
	if err := a.validate(snap, after); err != nil {
		return rejected("%v", err)
	}
	now, err := os.ReadFile(path)
	if err != nil {
		return rejected("%v", err)
	}
	if !bytes.Equal(now, before) {
		return rejected("校验期间工程又被修改，请重新读取后再试")
	}
	if err := replaceFile(path, after); err != nil {
		return rejected("写入失败，原文件未动：%v", err)
	}

	start := time.Now()
	syncErr := a.waitSync(f.DocUUID, ch.Ops)
	if syncErr == nil {
		return Result{Status: Applied, Snapshot: snap, SyncMS: time.Since(start).Milliseconds()}
	}
	return a.rollback(path, snap, before, after, syncErr)
}

func readFile(path string) (*eprj3.File, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return eprj3.Parse(b)
}

// resolve keeps the change inside the project folder.
func resolve(root, rel string) (string, error) {
	if ext := filepath.Ext(rel); ext != ".esch2" && ext != ".epcb2" {
		return "", fmt.Errorf("只支持 .esch2 和 .epcb2 文件：%s", rel)
	}
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("文件不在工程目录内：%s", rel)
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	path, err := filepath.EvalSymlinks(filepath.Join(root, rel))
	if err != nil {
		return "", err
	}
	if in, err := filepath.Rel(root, path); err != nil || !filepath.IsLocal(in) {
		return "", fmt.Errorf("文件不在工程目录内：%s", rel)
	}
	return path, nil
}

func (a *Applier) snapshot(path string, data []byte) (string, error) {
	if err := os.MkdirAll(a.SnapshotDir, 0o700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(a.SnapshotDir, time.Now().Format("20060102-150405-"))
	if err != nil {
		return "", err
	}
	snap := filepath.Join(dir, filepath.Base(path))
	return snap, os.WriteFile(snap, data, 0o600)
}

// validate rejects errors the change introduces. Files saved by the editor
// itself already fail some official checks, so existing errors are ignored.
func (a *Applier) validate(snap string, after []byte) error {
	dir, err := os.MkdirTemp(filepath.Dir(snap), "candidate-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	cand := filepath.Join(dir, filepath.Base(snap))
	if err := os.WriteFile(cand, after, 0o600); err != nil {
		return err
	}
	old, err := a.Validator.Validate(snap)
	if err != nil {
		return fmt.Errorf("官方校验无法运行：%w", err)
	}
	found, err := a.Validator.Validate(cand)
	if err != nil {
		return fmt.Errorf("官方校验无法运行：%w", err)
	}
	key := func(p client.Problem) string {
		return strings.Join([]string{p.Code, p.DocUUID, p.Type, p.ID, p.Field}, "\x00")
	}
	known := map[string]int{}
	for _, p := range old {
		if p.Severity == "error" {
			known[key(p)]++
		}
	}
	var fresh []string
	for _, p := range found {
		if p.Severity != "error" {
			continue
		}
		if known[key(p)]--; known[key(p)] < 0 {
			fresh = append(fresh, fmt.Sprintf("%s %s：%s", p.Type, p.ID, p.Message))
		}
	}
	if len(fresh) > 0 {
		return fmt.Errorf("官方校验发现新增错误：%s", strings.Join(fresh, "；"))
	}
	return nil
}

// replaceFile swaps the file in one step so the editor never sees half a file.
func replaceFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".eprj3-lab-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	err = errors.Join(err, tmp.Sync(), tmp.Chmod(info.Mode().Perm()), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// waitSync polls until the editor holds every change.
func (a *Applier) waitSync(doc string, ops []eprj3.Op) error {
	deadline := time.Now().Add(a.SyncTimeout)
	for {
		err := a.inEditor(doc, ops)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(a.Poll)
	}
}

func (a *Applier) inEditor(doc string, ops []eprj3.Op) error {
	src, err := a.Editor.Source(doc)
	if err != nil {
		return err
	}
	f, err := eprj3.Parse([]byte(src))
	if err != nil {
		return err
	}
	for _, op := range ops {
		if err := f.Verify(op); err != nil {
			return err
		}
	}
	return nil
}

func (a *Applier) rollback(path, snap string, before, after []byte, cause error) Result {
	r := Result{Status: Unknown, Snapshot: snap}
	now, err := os.ReadFile(path)
	if err != nil {
		r.Reason = fmt.Sprintf("编辑器未确认改动（%v），且无法读取文件：%v", cause, err)
		return r
	}
	if !bytes.Equal(now, after) {
		r.Reason = fmt.Sprintf("编辑器未确认改动（%v）；文件之后又被修改，为避免覆盖没有自动恢复", cause)
		return r
	}
	if err := replaceFile(path, before); err != nil {
		r.Reason = fmt.Sprintf("编辑器未确认改动（%v），恢复失败：%v", cause, err)
		return r
	}
	r.Status = RolledBack
	r.Reason = fmt.Sprintf("编辑器未确认改动：%v", cause)
	return r
}
