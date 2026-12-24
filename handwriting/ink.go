// Copyright 2026 ALTESSA SOLUTIONS INC.
// Use of this source code is governed by an MIT-style license that can be
// found in the LICENSE file.

package handwriting

import (
	"cmp"
	"context"
	"errors"
	"math"
	"slices"

	rmlines "github.com/altessa-s/rmlines-go"
)

// point is a position on the page.
type point struct{ x, y float64 }

// minus returns the vector from q to p.
func (p point) minus(q point) point { return point{p.x - q.x, p.y - q.y} }

// dot returns the dot product of p and q.
func (p point) dot(q point) float64 { return p.x*q.x + p.y*q.y }

// cross returns the z component of the cross product of p and q.
func (p point) cross(q point) float64 { return p.x*q.y - p.y*q.x }

// between returns the point at fraction t of the way from a to b.
func between(a, b point, t float64) point {
	if t == 1 {
		return b
	}

	return point{a.x + t*(b.x-a.x), a.y + t*(b.y-a.y)}
}

// trajectory is one visible run of ink, as the recognition service takes it.
type trajectory struct {
	X []float64 `json:"x"`
	Y []float64 `json:"y"`
}

// visibleInk returns the ink that is still visible once every eraser has cut the strokes drawn
// before it. It keeps page drawing order, because an eraser only cuts trajectories already seen.
// Retain page drawing order: an eraser can only cut trajectories already seen.
func visibleInk(ctx context.Context, strokes []rmlines.Stroke) ([]trajectory, error) {
	var lines [][]point

	for _, s := range strokes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		if len(s.Points) == 0 || s.Tool.IsHighlighter() {
			continue
		}
		// The renderer skips area erasers and needs a segment for an ordinary eraser.
		if s.Tool == rmlines.ToolEraserArea || (s.Tool == rmlines.ToolEraser && len(s.Points) == 1) {
			continue
		}

		points := make([]point, len(s.Points))
		for i, p := range s.Points {
			points[i] = point{float64(p.X), float64(p.Y)}
			if !finite(points[i].x) || !finite(points[i].y) {
				return nil, errors.New("handwriting: invalid stroke coordinates")
			}
		}

		if !s.Tool.IsEraser() {
			lines = append(lines, points)
			continue
		}

		var (
			masks          []region
			previousRadius float64
		)

		for i, p := range points {
			width := float64(s.Points[i].Width) / rmlines.InkUnitsPerRawWidth
			if !finite(width) {
				return nil, errors.New("handwriting: invalid eraser width")
			}

			radius := min(max(width, rmlines.InkMinimumStrokeWidth), rmlines.InkMaximumStrokeWidth) / 2

			masks = append(masks, disk(p, radius))
			if i > 0 && p != points[i-1] {
				a := points[i-1]
				d := p.minus(a)
				length := math.Hypot(d.x, d.y)
				nx, ny := -d.y/length, d.x/length
				masks = append(masks, polygon([]point{
					{a.x + nx*previousRadius, a.y + ny*previousRadius}, {p.x + nx*radius, p.y + ny*radius},
					{p.x - nx*radius, p.y - ny*radius}, {a.x - nx*previousRadius, a.y - ny*previousRadius},
				}))
			}

			previousRadius = radius
		}

		var next [][]point

		for _, line := range lines {
			if err := ctx.Err(); err != nil {
				return nil, err
			}

			next = append(next, cut(line, masks)...)
		}

		lines = next
	}

	ink := make([]trajectory, len(lines))
	for i, line := range lines {
		t := trajectory{X: make([]float64, len(line)), Y: make([]float64, len(line))}
		for j, p := range line {
			t.X[j] = 10 * p.x
			t.Y[j] = 10 * p.y
		}

		ink[i] = t
	}

	return ink, nil
}

// finite reports whether x is neither NaN nor infinite.
func finite(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }

// bounds is an axis-aligned box.
type bounds struct{ xmin, ymin, xmax, ymax float64 }

// segmentBounds returns the box that holds the segment from a to b.
func segmentBounds(a, b point) bounds {
	return bounds{min(a.x, b.x), min(a.y, b.y), max(a.x, b.x), max(a.y, b.y)}
}

// overlaps reports whether the two boxes touch or intersect.
func (a bounds) overlaps(b bounds) bool {
	return a.xmin <= b.xmax && b.xmin <= a.xmax && a.ymin <= b.ymax && b.ymin <= a.ymax
}

// region is an eraser mask: a disk or a convex polygon with the box around it.
type region struct {
	bounds
	center   point
	radius   float64
	vertices []point
}

// disk returns the region of a round mask of radius r around p.
func disk(p point, r float64) region {
	return region{bounds: bounds{p.x - r, p.y - r, p.x + r, p.y + r}, center: p, radius: r}
}

// polygon returns the region of a convex polygon mask.
func polygon(points []point) region {
	b := segmentBounds(points[0], points[0])
	for _, p := range points[1:] {
		b.xmin = min(b.xmin, p.x)
		b.xmax = max(b.xmax, p.x)
		b.ymin = min(b.ymin, p.y)
		b.ymax = max(b.ymax, p.y)
	}

	return region{bounds: b, vertices: points}
}

// covers reports whether the region hides p.
func (r region) covers(p point) bool {
	if !r.overlaps(segmentBounds(p, p)) {
		return false
	}

	if r.vertices == nil {
		d := p.minus(r.center)
		return d.dot(d) <= r.radius*r.radius
	}

	inside := false

	a := r.vertices[len(r.vertices)-1]
	for _, b := range r.vertices {
		if p.minus(a).cross(b.minus(a)) == 0 && segmentBounds(a, b).overlaps(segmentBounds(p, p)) {
			return true
		}

		if (a.y > p.y) != (b.y > p.y) && p.x < a.x+(p.y-a.y)*(b.x-a.x)/(b.y-a.y) {
			inside = !inside
		}

		a = b
	}

	return inside
}

// addCut appends t to ts when it lies strictly inside the segment.
func addCut(ts []float64, t float64) []float64 {
	if t > 0 && t < 1 {
		return append(ts, t)
	}

	return ts
}

// crossings appends to ts where the region's edge crosses the segment from a to b. The crossings
// split the segment into pieces that are wholly covered or wholly visible.
// Intersections with the pen segment partition it into wholly covered or visible intervals.
func (r region) crossings(ts []float64, a, b point) []float64 {
	d := b.minus(a)
	if r.vertices == nil {
		q := a.minus(r.center)
		dd := d.dot(d)
		proj := q.dot(d)

		disc := dd*r.radius*r.radius - q.cross(d)*q.cross(d)
		if disc >= 0 && dd > 0 {
			root := math.Sqrt(disc)
			ts = addCut(ts, (-proj-root)/dd)
			ts = addCut(ts, (-proj+root)/dd)
		}

		return ts
	}

	p := r.vertices[len(r.vertices)-1]
	for _, q := range r.vertices {
		e := q.minus(p)
		den := d.cross(e)

		delta := p.minus(a)
		if den != 0 {
			u := delta.cross(d) / den
			if u >= 0 && u <= 1 {
				ts = addCut(ts, delta.cross(e)/den)
			}
		} else if delta.cross(d) == 0 && d.dot(d) > 0 {
			ts = addCut(ts, delta.dot(d)/d.dot(d))
			ts = addCut(ts, q.minus(a).dot(d)/d.dot(d))
		}

		p = q
	}

	return ts
}

// interval is a span of t along a segment.
type interval struct{ start, end float64 }

// coverage answers the span of t, from 0 to 1 along a to b, that r hides. Each
// mask is convex, so its intersections bound one interval, even when several
// polygon edges meet the segment at the same vertex.
func (r region) coverage(a, b point) (interval, bool) {
	scratch := [12]float64{0, 1}
	ts := r.crossings(scratch[:2], a, b)
	slices.Sort(ts)

	var span interval

	for i, end := range ts[1:] {
		start := ts[i]
		if start < end && r.covers(between(a, b, (start+end)/2)) {
			if span.end == 0 {
				span.start = start
			}

			span.end = end
		}
	}

	return span, span.end > 0
}

// cut returns the pieces of line that no mask hides.
func cut(line []point, masks []region) [][]point {
	if len(line) == 1 {
		for _, mask := range masks {
			if mask.covers(line[0]) {
				return nil
			}
		}

		return [][]point{line}
	}

	var (
		parts   [][]point
		run     []point
		covered []interval
	)

	changed := false

	for i, b := range line[1:] {
		a := line[i]
		box := segmentBounds(a, b)
		covered = covered[:0]

		for j := range masks {
			m := &masks[j]
			if m.overlaps(box) {
				if span, ok := m.coverage(a, b); ok {
					covered = append(covered, span)
				}
			}
		}

		if !changed {
			if len(covered) == 0 {
				continue
			}

			changed = true

			if i > 0 {
				// Keep the untouched prefix. Cap its capacity so extending a
				// clipped run cannot overwrite samples still being read.
				run = line[: i+1 : i+1]
			}
		}

		// Walk the union in drawing order. Only a covered interval breaks
		// a run, so a tangent leaves the original pen samples intact.
		slices.SortFunc(covered, func(a, b interval) int { return cmp.Compare(a.start, b.start) })

		at := 0.0
		for _, span := range covered {
			if at < span.start {
				if len(run) == 0 {
					run = append(run, between(a, b, at))
				}

				run = append(run, between(a, b, span.start))
			}

			if len(run) > 0 {
				parts = append(parts, run)
				run = nil
			}

			at = max(at, span.end)
		}

		if at < 1 {
			if len(run) == 0 {
				run = append(run, between(a, b, at))
			}

			run = append(run, b)
		}
	}

	if !changed {
		return [][]point{line}
	}

	if len(run) > 0 {
		parts = append(parts, run)
	}

	return parts
}
