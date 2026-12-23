// Package client talks to the official LCEDA-Pro command line through one
// long-lived MCP process: starting the executable per call costs seconds.
package client

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Client is a connection to the official command line. It is not safe for concurrent use.
type Client struct {
	cmd     *exec.Cmd
	in      io.WriteCloser
	replies chan reply
	id      int
	broken  error
}

type reply struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Start launches the official executable in MCP mode.
func Start(exe string) (*Client, error) {
	cmd := exec.Command(exe, "--mcp", "stdio")
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("无法启动官方客户端命令行：%w", err)
	}
	c := &Client{cmd: cmd, in: in, replies: make(chan reply, 8)}
	go func() {
		defer close(c.replies)
		r := bufio.NewReader(out)
		for {
			line, err := r.ReadBytes('\n')
			var m reply
			if json.Unmarshal(line, &m) == nil && m.ID != 0 {
				c.replies <- m
			}
			if err != nil {
				return
			}
		}
	}()
	_, err = c.rpc("initialize", map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "eprj3-lab", "version": "0"},
	}, 60*time.Second)
	if err == nil {
		_, err = io.WriteString(in, `{"jsonrpc":"2.0","method":"notifications/initialized"}`+"\n")
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// Close ends the command line process. The editor itself is not affected.
func (c *Client) Close() {
	// It exits by itself once stdin closes; killing it would orphan its children.
	c.in.Close()
	t := time.AfterFunc(5*time.Second, func() { c.cmd.Process.Kill() })
	defer t.Stop()
	c.cmd.Wait()
}

func (c *Client) rpc(method string, params any, timeout time.Duration) (json.RawMessage, error) {
	if c.broken != nil {
		return nil, c.broken
	}
	c.id++
	b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.id, "method": method, "params": params})
	if err != nil {
		return nil, err
	}
	if _, err := c.in.Write(append(b, '\n')); err != nil {
		c.broken = fmt.Errorf("官方命令行已断开：%w", err)
		return nil, c.broken
	}
	t := time.NewTimer(timeout)
	defer t.Stop()
	for {
		select {
		case m, ok := <-c.replies:
			if !ok {
				c.broken = errors.New("官方命令行已退出")
				return nil, c.broken
			}
			if m.ID != c.id {
				continue // late answer to a call that already timed out
			}
			if m.Error != nil {
				return nil, errors.New(m.Error.Message)
			}
			return m.Result, nil
		case <-t.C:
			return nil, fmt.Errorf("官方命令行 %s 超过 %s 没有返回，结果未知", method, timeout)
		}
	}
}

// call runs one official command and returns its value.
func (c *Client) call(path string, input map[string]any, timeout time.Duration) (json.RawMessage, error) {
	res, err := c.rpc("tools/call", map[string]any{"name": "LCEDA-Pro.call", "arguments": map[string]any{"path": path, "input": input}}, timeout)
	if err != nil {
		return nil, fmt.Errorf("%s：%w", path, err)
	}
	v, err := decode(res)
	if err != nil {
		return nil, fmt.Errorf("%s：%w", path, err)
	}
	return v, nil
}

func decode(res json.RawMessage) (json.RawMessage, error) {
	var r struct {
		IsError bool `json:"isError"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(res, &r); err != nil {
		return nil, err
	}
	if len(r.Content) == 0 {
		return nil, errors.New("返回内容为空")
	}
	text := r.Content[0].Text
	var env struct {
		OK    *bool           `json:"ok"`
		Data  json.RawMessage `json:"data"` // the plain CLI calls this "value"
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(text), &env); err != nil || env.OK == nil {
		return nil, fmt.Errorf("无法识别的返回：%.300s", text)
	}
	if !*env.OK || r.IsError {
		if env.Error != nil {
			return nil, fmt.Errorf("%s %s", env.Error.Code, env.Error.Message)
		}
		return nil, fmt.Errorf("执行失败：%.300s", text)
	}
	if len(env.Data) == 0 {
		return nil, fmt.Errorf("返回里没有 data：%.300s", text)
	}
	return env.Data, nil
}

// Problem is one finding of the official format validator.
type Problem struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Field    string `json:"field"`
	DocUUID  string `json:"docUuid"`
	Type     string `json:"type"`
	ID       string `json:"id"`
}

// Validate runs the official format validator on one file.
func (c *Client) Validate(file string) ([]Problem, error) {
	v, err := c.call("format.validate", map[string]any{"file": file}, 60*time.Second)
	if err != nil {
		return nil, err
	}
	var r struct {
		OK       *bool     `json:"ok"`
		Problems []Problem `json:"problems"`
	}
	if err := json.Unmarshal(v, &r); err != nil {
		return nil, err
	}
	if r.OK == nil || (!*r.OK && len(r.Problems) == 0) {
		return nil, fmt.Errorf("校验结果不完整：%.300s", v)
	}
	return r.Problems, nil
}

// Session is one open editor window.
type Session struct {
	c       *Client
	ID      string
	project string
	opened  bool // opened by us, so we may close it
	server  bool // the editor service was started by us
}

// connected reports whether the editor service is running.
func (c *Client) connected() (bool, error) {
	v, err := c.call("doctor", map[string]any{}, 30*time.Second)
	if err != nil {
		return false, err
	}
	var d struct{ Connected bool }
	err = json.Unmarshal(v, &d)
	return d.Connected, err
}

// settled is connected, but waits out a service that is shutting down: such a
// service refuses every caller.
func (c *Client) settled() (bool, error) {
	for i := 0; ; i++ {
		up, err := c.connected()
		if err == nil || !strings.Contains(err.Error(), "SERVER_SHUTTING_DOWN") || i == 50 {
			return up, err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Open reuses the window that already has the project open, or opens a hidden one.
func (c *Client) Open(project string) (*Session, error) {
	project, err := filepath.Abs(project)
	if err != nil {
		return nil, err
	}
	return c.open(project)
}

// OpenBlank opens a hidden window without a project.
func (c *Client) OpenBlank() (*Session, error) { return c.open("") }

func (c *Client) open(project string) (*Session, error) {
	connected, err := c.settled()
	if err != nil {
		return nil, err
	}
	if connected && project != "" {
		v, err := c.call("session.list", map[string]any{}, 30*time.Second)
		if err != nil {
			return nil, err
		}
		var list []struct{ SessionID, Path, Status string }
		if err := json.Unmarshal(v, &list); err != nil {
			return nil, err
		}
		for _, s := range list {
			if s.Status == "alive" && filepath.Clean(s.Path) == project {
				return &Session{c: c, ID: s.SessionID, project: project}, nil
			}
		}
	}
	in := map[string]any{"headless": true}
	if project != "" {
		in["path"] = project
	}
	v, err := c.call("open", in, 90*time.Second)
	if err != nil {
		return nil, err
	}
	var o struct{ SessionID string }
	if err := json.Unmarshal(v, &o); err != nil || o.SessionID == "" {
		return nil, fmt.Errorf("打开工程没有返回会话：%.300s", v)
	}
	s := &Session{c: c, ID: o.SessionID, project: project, opened: true, server: !connected}
	if err := s.waitWindow(); err != nil {
		return nil, errors.Join(err, s.Close())
	}
	return s, nil
}

var loadedTitle = regexp.MustCompile(` - V\d`)

// waitWindow waits until the window has started. Calls made before that can
// hang forever; the version number in the title is the only outside sign.
func (s *Session) waitWindow() error {
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		v, err := s.c.call("session.list", map[string]any{}, 30*time.Second)
		if err != nil {
			return err
		}
		var list []struct{ SessionID, Title string }
		if err := json.Unmarshal(v, &list); err != nil {
			return err
		}
		for _, w := range list {
			if w.SessionID == s.ID && loadedTitle.MatchString(w.Title) {
				return nil
			}
		}
	}
	return errors.New("编辑器窗口没有按时启动")
}

// Close closes the window only if Open created it.
func (s *Session) Close() error {
	if !s.opened {
		return nil
	}
	_, err := s.c.call("session.close", map[string]any{"session": s.ID, "destroy": true}, 30*time.Second)
	if err != nil || !s.server {
		return err
	}
	if _, err = s.c.call("stop", map[string]any{}, 30*time.Second); err != nil {
		return err
	}
	_, err = s.c.settled()
	return err
}

// Invoke runs JavaScript in the editor and decodes what it returns into out.
func (s *Session) Invoke(code string, args map[string]any, out any, timeout time.Duration) error {
	in := map[string]any{"session": s.ID, "code": code, "timeout": timeout.Milliseconds()}
	if args != nil {
		in["args"] = args
	}
	v, err := s.c.call("invoke", in, timeout+5*time.Second)
	if err != nil {
		return err
	}
	return json.Unmarshal(v, out)
}

// Touching the project before it is ready leaves every later openDocument call
// hanging, so waitForReady has to be the first thing a new window hears. It
// answers false at once while the window has no project, and openDocument may
// still answer undefined right after it, hence the retries.
const showCode = `const { doc: id, project } = __CLI__.args;
const retry = async f => {
  for (let i = 0; i < 40; i++) {
    const v = await f();
    if (v) return v;
    await new Promise(r => setTimeout(r, 500));
  }
};
if (!(await retry(() => eda.dmt_Project.waitForReady(project, 20000)))) return '工程没有就绪';
const tab = await retry(() => eda.dmt_EditorControl.openDocument(id));
if (!tab) return '编辑器打不开目标文档';
await eda.dmt_EditorControl.waitForDocumentReady(tab);
const cur = await eda.dmt_SelectControl.getCurrentDocumentInfo();
return cur && cur.uuid === id ? '' : '编辑器停在其他文档';`

// Show waits for the project to load and brings the document to the front.
func (s *Session) Show(doc string) error {
	return s.run(showCode, map[string]any{"doc": doc, "project": s.project})
}

// run executes code that answers with an empty string, or with what went wrong.
func (s *Session) run(code string, args map[string]any) error {
	var failure string
	if err := s.Invoke(code, args, &failure, 60*time.Second); err != nil {
		return err
	}
	if failure != "" {
		return errors.New(failure)
	}
	return nil
}

// Save writes the front document to disk and waits until it is there.
func (s *Session) Save(docType string) error {
	api := "sch_Document"
	if docType == "PCB" {
		api = "pcb_Document"
	}
	return s.run(`const cur = await eda.dmt_SelectControl.getCurrentDocumentInfo();
if ((await eda.`+api+`.save()) !== true) return 'save 返回失败';
const r = await eda.sch_SourceDocument.waitForPersistReady({ projectId: cur.parentProjectUuid });
return r.ok ? '' : r.error.code + ' ' + r.error.message;`, nil)
}

// Source returns the document as the editor currently holds it.
func (s *Session) Source(doc string) (string, error) {
	var r struct{ Doc, Source string }
	err := s.Invoke(`const cur = await eda.dmt_SelectControl.getCurrentDocumentInfo();
return { doc: cur ? cur.uuid : '', source: (await eda.sys_FileManager.getDocumentSource()) || '' };`, nil, &r, 30*time.Second)
	if err != nil {
		return "", err
	}
	if r.Doc != doc {
		return "", fmt.Errorf("编辑器当前显示的不是目标文档，请不要在写入期间切换页面")
	}
	if r.Source == "" {
		return "", errors.New("编辑器没有返回文档源码")
	}
	return r.Source, nil
}
