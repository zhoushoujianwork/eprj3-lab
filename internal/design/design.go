// Package design defines the board description an AI writes and the program builds.
package design

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
)

// Design describes one board.
type Design struct {
	Name  string              `json:"name"` // letters, digits and "-"
	Title string              `json:"title"`
	Board Board               `json:"board"`
	Parts []Part              `json:"parts"`
	Nets  map[string][]string `json:"nets"`            // net name to pins, as "U1.8" or "D1.K"
	Power map[string]string   `json:"power,omitempty"` // net name to "Power" or "Ground" symbol
	Pour  string              `json:"pour,omitempty"`  // net filled on both copper layers
	NC    []string            `json:"nc,omitempty"`    // pins left open on purpose
}

// Board is a rectangle whose lower left corner is the origin.
type Board struct {
	WidthMM  float64 `json:"widthMm"`
	HeightMM float64 `json:"heightMm"`
	RadiusMM float64 `json:"radiusMm,omitempty"`
}

// Part is one component. LCSC is the ordering code; Value is what the author
// expects it to be and is checked against the library description.
type Part struct {
	Ref   string     `json:"ref"`
	LCSC  string     `json:"lcsc"`
	Value string     `json:"value"`
	Sch   [3]float64 `json:"sch"` // x, y in schematic units (10 mil), rotation
	PCB   [3]float64 `json:"pcb"` // x, y in mm, rotation
}

var (
	namePattern = regexp.MustCompile(`^[A-Za-z0-9-]+$`)
	refPattern  = regexp.MustCompile(`^[A-Z]+[0-9]+$`)
	lcscPattern = regexp.MustCompile(`^C[0-9]+$`)
)

// Read parses and checks a design.
func Read(r io.Reader) (*Design, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var d Design
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("设计文件无法解析：%w", err)
	}
	return &d, d.check()
}

func (d *Design) check() error {
	if !namePattern.MatchString(d.Name) {
		return fmt.Errorf("name 只能用字母、数字和中划线：%q", d.Name)
	}
	if d.Board.WidthMM <= 0 || d.Board.HeightMM <= 0 {
		return fmt.Errorf("板框尺寸必须大于 0")
	}
	refs := map[string]bool{}
	for _, p := range d.Parts {
		if !refPattern.MatchString(p.Ref) || refs[p.Ref] {
			return fmt.Errorf("位号无效或重复：%q", p.Ref)
		}
		if !lcscPattern.MatchString(p.LCSC) || p.Value == "" {
			return fmt.Errorf("%s 需要立创料号和 value", p.Ref)
		}
		if x, y := p.PCB[0], p.PCB[1]; x < 0 || y < 0 || x > d.Board.WidthMM || y > d.Board.HeightMM {
			return fmt.Errorf("%s 不在板内", p.Ref)
		}
		refs[p.Ref] = true
	}
	used := map[string]string{}
	use := func(net, pin string) error {
		ref, name, ok := strings.Cut(pin, ".")
		if !ok || name == "" || !refs[ref] {
			return fmt.Errorf("%s：引脚 %q 指向不存在的器件", net, pin)
		}
		if other, dup := used[pin]; dup {
			return fmt.Errorf("引脚 %s 同时出现在 %s 和 %s", pin, other, net)
		}
		used[pin] = net
		return nil
	}
	for net, pins := range d.Nets {
		if net == "" || len(pins) < 2 {
			return fmt.Errorf("网络 %q 至少要有两个引脚", net)
		}
		for _, pin := range pins {
			if err := use(net, pin); err != nil {
				return err
			}
		}
	}
	for _, pin := range d.NC {
		if err := use("nc", pin); err != nil {
			return err
		}
	}
	if d.Pour != "" && d.Nets[d.Pour] == nil {
		return fmt.Errorf("pour 指向不存在的网络 %s", d.Pour)
	}
	for net, kind := range d.Power {
		if d.Nets[net] == nil || !slices.Contains([]string{"Power", "Ground"}, kind) {
			return fmt.Errorf("power 中的 %s 无效", net)
		}
	}
	return nil
}
