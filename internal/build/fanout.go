package build

import (
	"encoding/json"
	"fmt"
	"math"
)

// Sizes in mil. The via is 0.3 mm hole, 0.6 mm pad.
const (
	viaDiameter = 24.0
	viaHole     = 12.0
	fanWidth    = 12.0
	fanGap      = 8.0 // to anything on another net
	edgeGap     = 30.0
	topLayer    = 1
	bottomLayer = 2
)

// Via joins one surface pad to the copper on the other side.
type Via struct {
	Pad   string  `json:"pad"` // like "U1.1"
	Layer int     `json:"layer"`
	PadX  float64 `json:"padX"`
	PadY  float64 `json:"padY"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}

type disc struct {
	name, net string
	x, y, r   float64
}

// Fanout finds a via beside every surface pad of the net, so that the pour
// reaches the pad even when tracks close it in. Pads count as circles around
// their longest side, which errs towards more clearance.
func Fanout(fps []Footprint, net string, width, height float64) ([]Via, error) {
	var pads []disc
	for _, f := range fps {
		for _, p := range f.Pads {
			r, err := p.radius()
			if err != nil {
				return nil, fmt.Errorf("%s.%s：%w", f.Ref, p.Number, err)
			}
			pads = append(pads, disc{f.Ref + "." + p.Number, p.Net, p.X, p.Y, r})
		}
	}
	var out []Via
	i := 0
	for _, f := range fps {
		for _, p := range f.Pads {
			pad := pads[i]
			i++
			if p.Net != net || (p.Layer != topLayer && p.Layer != bottomLayer) {
				continue
			}
			v, ok := place(pad, math.Atan2(p.Y-f.Y, p.X-f.X), pads, out, width, height)
			if !ok {
				return nil, fmt.Errorf("%s 旁边放不下接地过孔，请把周围器件挪开一些", pad.name)
			}
			v.Layer = p.Layer
			out = append(out, v)
		}
	}
	return out, nil
}

// place tries outward first, then turns away step by step, then moves further.
func place(pad disc, outward float64, pads []disc, vias []Via, width, height float64) (Via, bool) {
	for extra := 6.0; extra <= 60; extra += 6 {
		for _, turn := range []float64{0, 45, -45, 90, -90, 135, -135, 180} {
			d, a := pad.r+viaDiameter/2+extra, outward+turn*math.Pi/180
			v := Via{Pad: pad.name, PadX: pad.x, PadY: pad.y, X: pad.x + d*math.Cos(a), Y: pad.y + d*math.Sin(a)}
			if v.X >= edgeGap && v.Y >= edgeGap && v.X <= width-edgeGap && v.Y <= height-edgeGap && clear(v, pad, pads, vias) {
				return v, true
			}
		}
	}
	return Via{}, false
}

func clear(v Via, own disc, pads []disc, vias []Via) bool {
	for _, p := range pads {
		if p == own {
			continue
		}
		// Never put a via into another pad, not even one on the same net.
		if math.Hypot(p.x-v.X, p.y-v.Y) < p.r+viaDiameter/2+fanGap {
			return false
		}
		if p.net != own.net && segment(p.x, p.y, v) < p.r+fanWidth/2+fanGap {
			return false
		}
	}
	for _, o := range vias {
		if math.Hypot(o.X-v.X, o.Y-v.Y) < viaDiameter+fanGap {
			return false
		}
	}
	return true
}

// segment is the distance from a point to the track between pad and via.
func segment(x, y float64, v Via) float64 {
	dx, dy := v.X-v.PadX, v.Y-v.PadY
	t := math.Max(0, math.Min(1, ((x-v.PadX)*dx+(y-v.PadY)*dy)/(dx*dx+dy*dy)))
	return math.Hypot(x-v.PadX-t*dx, y-v.PadY-t*dy)
}

func (p Pad) radius() (float64, error) {
	var shape []any
	if err := json.Unmarshal(p.Shape, &shape); err != nil || len(shape) < 3 {
		return 0, fmt.Errorf("不认识的焊盘形状 %.80s", p.Shape)
	}
	w, ok1 := shape[1].(float64)
	h, ok2 := shape[2].(float64)
	if !ok1 || !ok2 {
		return 0, fmt.Errorf("不认识的焊盘形状 %.80s", p.Shape)
	}
	return math.Max(w, h) / 2, nil
}
