package build

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/zhoushoujianwork/eprj3-lab/internal/design"
)

func pad(num, net string, x, y float64) Pad {
	return Pad{Number: num, Net: net, X: x, Y: y, Layer: 1, Shape: json.RawMessage(`["RECT",30,34,0]`)}
}

func TestFanoutKeepsClear(t *testing.T) {
	fps := []Footprint{
		{Ref: "C1", X: 500, Y: 500, Pads: []Pad{pad("1", "A", 470, 500), pad("2", "GND", 530, 500)}},
		// Sits exactly where the first choice would go.
		{Ref: "R1", X: 600, Y: 500, Pads: []Pad{pad("1", "B", 580, 500), pad("2", "GND", 640, 500)}},
	}
	vias, err := Fanout(fps, "GND", 1000, 1000)
	if err != nil || len(vias) != 2 {
		t.Fatalf("%v %v", vias, err)
	}
	for _, v := range vias {
		for _, f := range fps {
			for _, p := range f.Pads {
				if f.Ref+"."+p.Number == v.Pad {
					continue
				}
				if d := math.Hypot(p.X-v.X, p.Y-v.Y) - 17 - viaDiameter/2; d < fanGap {
					t.Errorf("%s 的过孔离 %s.%s 只有 %.1f mil", v.Pad, f.Ref, p.Number, d)
				}
			}
		}
	}
}

func TestFanoutReportsNoRoom(t *testing.T) {
	fps := []Footprint{{Ref: "C1", X: 50, Y: 50, Pads: []Pad{pad("1", "GND", 50, 50)}}}
	if _, err := Fanout(fps, "GND", 100, 100); err == nil || !strings.Contains(err.Error(), "C1.1") {
		t.Errorf("%v", err)
	}
}

func TestLabelsCoverNothing(t *testing.T) {
	var fps []Footprint
	for i, ref := range []string{"C1", "C2", "R10"} { // stacked 80 mil apart
		y := 400 + 80*float64(i)
		fps = append(fps, Footprint{Ref: ref, X: 500, Y: y, Pads: []Pad{pad("1", "A", 470, y), pad("2", "GND", 530, y)}})
	}
	labels, err := Labels(fps, nil, 1000, 1000)
	if err != nil || len(labels) != 3 {
		t.Fatalf("%v %v", labels, err)
	}
	for i, l := range labels {
		r := around(l.X, l.Y, letterWidth*float64(len(l.Ref)), letterHeight)
		for _, f := range fps {
			for _, p := range f.Pads {
				if r.hits(around(p.X, p.Y, 30, 34)) {
					t.Errorf("%s 压住了 %s.%s", l.Ref, f.Ref, p.Number)
				}
			}
		}
		for _, o := range labels[:i] {
			if r.hits(around(o.X, o.Y, letterWidth*float64(len(o.Ref)), letterHeight)) {
				t.Errorf("%s 和 %s 重叠", l.Ref, o.Ref)
			}
		}
	}
	crowded := []Footprint{{Ref: "C1", X: 50, Y: 50, Pads: []Pad{pad("1", "A", 50, 50)}}}
	if _, err := Labels(crowded, nil, 100, 100); err == nil {
		t.Error("放不下时应报错")
	}
}

func TestSameNets(t *testing.T) {
	want := map[string][]string{"A": {"R1.1", "R2.1"}}
	if err := sameNets(want, map[string]string{"R1.1": "A", "R2.1": "A"}); err != nil {
		t.Error(err)
	}
	for name, have := range map[string]map[string]string{
		"漏接": {"R1.1": "A"},
		"接错": {"R1.1": "A", "R2.1": "B"},
		"多接": {"R1.1": "A", "R2.1": "A", "R3.1": "A"},
	} {
		if sameNets(want, have) == nil {
			t.Errorf("%s 没有被发现", name)
		}
	}
}

func TestExamplesAreValid(t *testing.T) {
	f, err := os.Open("../../examples/blinker/design.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := design.Read(f); err != nil {
		t.Error(err)
	}
}
