// Package build turns a design file into a real project through the official
// editor, checking each stage against what the editor reads back.
package build

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/zhoushoujianwork/eprj3-lab/internal/client"
	"github.com/zhoushoujianwork/eprj3-lab/internal/design"
)

//go:embed js/*.js
var scripts embed.FS

// Project identifies what was created.
type Project struct {
	UUID string `json:"uuid"`
	Page string `json:"page"`
	PCB  string `json:"pcb"`
	Path string `json:"path"`
}

// Footprint is one imported component.
type Footprint struct {
	ID       string  `json:"id"`
	Ref      string  `json:"ref"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	Rotation float64 `json:"rotation"`
	Pads     []Pad   `json:"pads"`
}

// Pad is one pad of an imported component, in mil.
type Pad struct {
	Number string          `json:"number"`
	Net    string          `json:"net"`
	X      float64         `json:"x"`
	Y      float64         `json:"y"`
	Layer  int             `json:"layer"`
	Shape  json.RawMessage `json:"pad"`
}

// Builder runs the stages in one editor window.
type Builder struct {
	S       *client.Session
	Log     func(format string, a ...any)
	Project Project
}

func (b *Builder) stage(name string, args, out any, timeout time.Duration) error {
	code, err := scripts.ReadFile("js/" + name + ".js")
	if err != nil {
		return err
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var in map[string]any
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	start := time.Now()
	if err := b.S.Invoke(string(code), in, out, timeout); err != nil {
		return fmt.Errorf("%s 阶段：%w", name, err)
	}
	b.Log("%s 完成，%.1f 秒", name, time.Since(start).Seconds())
	return nil
}

// Schematic creates the project, draws the schematic and proves pin by pin
// that its netlist is the designed one.
func (b *Builder) Schematic(d *design.Design) error {
	if err := b.stage("project", map[string]any{"name": d.Name, "title": d.Title}, &b.Project, 90*time.Second); err != nil {
		return err
	}
	b.Log("工程 %s", b.Project.Path)
	if err := b.S.Show(b.Project.Page); err != nil {
		return err
	}
	nc, power := d.NC, d.Power
	if nc == nil {
		nc = []string{}
	}
	if power == nil {
		power = map[string]string{}
	}
	var want map[string][]string
	if err := b.stage("schematic", map[string]any{"parts": d.Parts, "nets": d.Nets, "power": power, "nc": nc}, &want, 120*time.Second); err != nil {
		return err
	}
	var got struct {
		Netlist struct {
			Components map[string]struct {
				Props   map[string]any    `json:"props"`
				PinNets map[string]pinNet `json:"pinInfoMap"`
			} `json:"components"`
		} `json:"netlist"`
		DRC []struct{ Type, Rule, Net string } `json:"drc"`
	}
	if err := b.stage("netlist", map[string]any{}, &got, 60*time.Second); err != nil {
		return err
	}
	have := map[string]string{}
	for _, c := range got.Netlist.Components {
		ref, _ := c.Props["Designator"].(string)
		for num, p := range c.PinNets {
			if p.Net != "" {
				have[ref+"."+num] = p.Net
			}
		}
	}
	if err := sameNets(want, have); err != nil {
		return fmt.Errorf("网表与设计不一致：%w", err)
	}
	warnings := 0
	for _, e := range got.DRC {
		if e.Type != "warn" {
			return fmt.Errorf("原理图 DRC %s：%s %s", e.Type, e.Rule, e.Net)
		}
		warnings++
	}
	b.Log("网表逐脚一致：%d 个网络，%d 个引脚；原理图 DRC 没有错误，%d 条警告", len(want), len(have), warnings)
	return nil
}

type pinNet struct {
	Net string `json:"net"`
}

func sameNets(want map[string][]string, have map[string]string) error {
	var diff []string
	left := map[string]string{}
	for pin, net := range have {
		left[pin] = net
	}
	for net, pins := range want {
		for _, pin := range pins {
			if have[pin] != net {
				diff = append(diff, fmt.Sprintf("%s 应接 %s，实际 %q", pin, net, have[pin]))
			}
			delete(left, pin)
		}
	}
	for pin, net := range left {
		diff = append(diff, fmt.Sprintf("%s 多接了 %s", pin, net))
	}
	if len(diff) == 0 {
		return nil
	}
	sort.Strings(diff)
	return fmt.Errorf("%s", strings.Join(diff, "；"))
}

// Import brings the schematic into the PCB.
func (b *Builder) Import() error {
	if err := b.S.Show(b.Project.PCB); err != nil {
		return err
	}
	var ok bool
	return b.stage("import", map[string]any{}, &ok, 90*time.Second)
}

func (b *Builder) footprints() (fps []Footprint, err error) {
	return fps, b.stage("footprints", map[string]any{}, &fps, 60*time.Second)
}

const mil = 1 / 0.0254 // mil per mm

// Layout draws the outline, places every part and reads the positions back.
func (b *Builder) Layout(d *design.Design) error {
	fps, err := b.footprints()
	if err != nil {
		return err
	}
	ids := map[string]string{}
	for _, f := range fps {
		ids[f.Ref] = f.ID
	}
	type target struct {
		ID       string  `json:"id"`
		Ref      string  `json:"ref"`
		X        float64 `json:"x"`
		Y        float64 `json:"y"`
		Rotation float64 `json:"rotation"`
	}
	var targets []target
	for _, p := range d.Parts {
		if ids[p.Ref] == "" {
			return fmt.Errorf("PCB 里没有 %s", p.Ref)
		}
		targets = append(targets, target{ids[p.Ref], p.Ref, p.PCB[0] * mil, p.PCB[1] * mil, p.PCB[2]})
	}
	if len(fps) != len(targets) {
		return fmt.Errorf("PCB 有 %d 个器件，设计是 %d 个", len(fps), len(targets))
	}
	var ok bool
	return b.stage("layout", map[string]any{
		"parts": targets, "width": d.Board.WidthMM * mil, "height": d.Board.HeightMM * mil, "radius": d.Board.RadiusMM * mil,
	}, &ok, 60*time.Second)
}

// Route gives every surface pad of the poured net its own via, runs the
// official autorouter on all other nets, then fills the poured net on both layers.
func (b *Builder) Route(d *design.Design, limit time.Duration) error {
	fps, err := b.footprints()
	if err != nil {
		return err
	}
	var vias []Via
	if d.Pour != "" {
		if vias, err = Fanout(fps, d.Pour, d.Board.WidthMM*mil, d.Board.HeightMM*mil); err != nil {
			return err
		}
		var n int
		if err := b.stage("fanout", map[string]any{"vias": vias, "net": d.Pour, "hole": viaHole, "diameter": viaDiameter, "width": fanWidth}, &n, 60*time.Second); err != nil {
			return err
		}
	}
	labels, err := Labels(fps, vias, d.Board.WidthMM*mil, d.Board.HeightMM*mil)
	if err != nil {
		return err
	}
	var ok bool
	if err := b.stage("labels", map[string]any{"labels": labels}, &ok, 60*time.Second); err != nil {
		return err
	}
	var job string
	if err := b.stage("route", map[string]any{"ignore": d.Pour}, &job, 60*time.Second); err != nil {
		return err
	}
	for end := time.Now().Add(limit); ; time.Sleep(time.Second) {
		var st struct {
			State    string
			Progress float64
			Error    *struct{ Code, Message string }
		}
		if err := b.S.Invoke(`return await eda.pcb_Document.getAutoJobStatus(__CLI__.args.job)`, map[string]any{"job": job}, &st, 30*time.Second); err != nil {
			return err
		}
		if st.State == "completed" {
			break
		}
		if st.State == "failed" || st.State == "canceled" {
			return fmt.Errorf("自动布线 %s：%+v", st.State, st.Error)
		}
		if time.Now().After(end) {
			var ok bool
			err := b.S.Invoke(`return !!(await eda.pcb_Document.cancelAutoJob(__CLI__.args.job))`, map[string]any{"job": job}, &ok, 30*time.Second)
			return fmt.Errorf("自动布线超过 %s，停在 %.0f%%（取消：%v %v）", limit, st.Progress, ok, err)
		}
	}
	if d.Pour == "" {
		return nil
	}
	var n int
	return b.stage("pour", map[string]any{"net": d.Pour, "width": d.Board.WidthMM * mil, "height": d.Board.HeightMM * mil}, &n, 90*time.Second)
}

// Report is the final check of the PCB.
type Report struct {
	Project    string          `json:"project"`
	DRC        string          `json:"drc"` // passed only when every rule ran and nothing was found
	Violations json.RawMessage `json:"violations"`
	Lines      int             `json:"lines"`
	Vias       int             `json:"vias"`
}

// Check saves the PCB and runs the full DRC.
func (b *Builder) Check() (*Report, error) {
	r := &Report{Project: b.Project.Path}
	return r, b.stage("check", map[string]any{}, r, 120*time.Second)
}
