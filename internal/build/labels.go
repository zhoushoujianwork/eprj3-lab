package build

import (
	"fmt"
	"math"
)

// Label is an upright designator, positioned by its centre.
type Label struct {
	Ref string  `json:"ref"`
	X   float64 `json:"x"`
	Y   float64 `json:"y"`
}

type rect struct{ x0, y0, x1, y1 float64 }

func (a rect) hits(b rect) bool { return a.x0 < b.x1 && b.x0 < a.x1 && a.y0 < b.y1 && b.y0 < a.y1 }

func around(x, y, w, h float64) rect { return rect{x - w/2, y - h/2, x + w/2, y + h/2} }

const (
	letterWidth  = 30.0 // the default 45 mil font, measured in the editor
	letterHeight = 45.0
	bodyMargin   = 12.0 // silkscreen outline around the pads
	labelGap     = 4.0
)

// Labels puts every designator next to its part without covering any part, via
// or other designator.
func Labels(fps []Footprint, vias []Via, width, height float64) ([]Label, error) {
	bodies := make([]rect, len(fps))
	for i, f := range fps {
		b := rect{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
		for _, p := range f.Pads {
			r, err := p.radius()
			if err != nil {
				return nil, fmt.Errorf("%s.%s：%w", f.Ref, p.Number, err)
			}
			b = rect{math.Min(b.x0, p.X-r), math.Min(b.y0, p.Y-r), math.Max(b.x1, p.X+r), math.Max(b.y1, p.Y+r)}
		}
		bodies[i] = rect{b.x0 - bodyMargin, b.y0 - bodyMargin, b.x1 + bodyMargin, b.y1 + bodyMargin}
	}
	taken := append([]rect(nil), bodies...)
	for _, v := range vias {
		taken = append(taken, around(v.X, v.Y, viaDiameter, viaDiameter))
	}
	var out []Label
next:
	for i, f := range fps {
		b, w, h := bodies[i], letterWidth*float64(len(f.Ref)), letterHeight
		cx, cy := (b.x0+b.x1)/2, (b.y0+b.y1)/2
		for extra := labelGap; extra <= 80; extra += 10 {
			for _, slide := range []float64{0, 0.5, -0.5, 1, -1} {
				dx, dy := slide*(b.x1-b.x0)/2, slide*(b.y1-b.y0)/2
				for _, c := range [][2]float64{
					{cx + dx, b.y1 + h/2 + extra}, {cx + dx, b.y0 - h/2 - extra},
					{b.x1 + w/2 + extra, cy + dy}, {b.x0 - w/2 - extra, cy + dy},
				} {
					r := around(c[0], c[1], w, h)
					if r.x0 < edgeGap || r.y0 < edgeGap || r.x1 > width-edgeGap || r.y1 > height-edgeGap || hitsAny(r, taken) {
						continue
					}
					taken = append(taken, r)
					out = append(out, Label{f.Ref, c[0], c[1]})
					continue next
				}
			}
		}
		return nil, fmt.Errorf("%s 旁边放不下位号，请把周围器件挪开一些", f.Ref)
	}
	return out, nil
}

func hitsAny(r rect, all []rect) bool {
	for _, o := range all {
		if r.hits(o) {
			return true
		}
	}
	return false
}
