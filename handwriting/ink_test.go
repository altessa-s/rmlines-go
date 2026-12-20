package handwriting

import (
	"context"
	"math"
	"os"
	"reflect"
	"slices"
	"testing"

	rm "github.com/altessa-s/rmlines-go"
)

// TestErasersClipOnlyEarlierInk pins that an eraser removes the ink under it only from strokes
// drawn before it, and never from highlighter strokes or later ink.
func TestErasersClipOnlyEarlierInk(t *testing.T) {
	line := rm.Stroke{Tool: rm.ToolBallpoint2, Points: []rm.StrokePoint{{X: 0}, {X: 10}}}
	marker := rm.Stroke{Tool: rm.ToolHighlighter2, Color: rm.ColorHighlighterGray, Points: line.Points}
	crossing := []rm.StrokePoint{{X: 5, Y: -3, Width: 8}, {X: 5, Y: 3, Width: 8}}
	dot := []rm.StrokePoint{{X: 5, Width: 8}}
	box := []rm.StrokePoint{{X: 4, Y: -2}, {X: 6, Y: -2}, {X: 6, Y: 2}, {X: 4, Y: 2}}
	whole := trajectory{X: []float64{0, 100}, Y: []float64{0, 0}}
	clipped := []trajectory{
		{X: []float64{0, 40}, Y: []float64{0, 0}},
		{X: []float64{60, 100}, Y: []float64{0, 0}},
		whole,
	}

	intact := []trajectory{whole, whole}
	for _, test := range []struct {
		name   string
		eraser rm.Stroke
		want   []trajectory
	}{
		{"masked path", rm.Stroke{Tool: rm.ToolMaskedEraser, Points: crossing}, clipped},
		{"masked point", rm.Stroke{Tool: rm.ToolMaskedEraser, Points: dot}, clipped},
		{"ordinary path", rm.Stroke{Tool: rm.ToolEraser, Points: crossing}, clipped},
		{"ordinary point", rm.Stroke{Tool: rm.ToolEraser, Points: dot}, intact},
		{"area polygon", rm.Stroke{Tool: rm.ToolEraserArea, Points: box}, intact},
		{"area point", rm.Stroke{Tool: rm.ToolEraserArea, Points: dot}, intact},
	} {
		t.Run(test.name, func(t *testing.T) {
			ink, err := visibleInk(context.Background(), []rm.Stroke{line, marker, test.eraser, line})
			if err != nil || !reflect.DeepEqual(ink, test.want) {
				t.Fatalf("got %+v, %v; want %+v", ink, err, test.want)
			}
		})
	}
}

// TestMaskedEraserFixture parses a page of a gray highlighter followed by a masked eraser and pins
// that no pen ink is left and that the same cut matches the renderer's pixel test.
func TestMaskedEraserFixture(t *testing.T) {
	data, err := os.ReadFile("testdata/masked-eraser.rm")
	if err != nil {
		t.Fatal(err)
	}

	page, err := rm.Parse(data)
	if err != nil {
		t.Fatal(err)
	}

	if len(page.Strokes) != 2 || page.Strokes[0].Tool != rm.ToolHighlighter2 ||
		page.Strokes[0].Color != rm.ColorHighlighterGray || page.Strokes[1].Tool != rm.ToolMaskedEraser {
		t.Fatalf("expected gray highlighter followed by masked eraser, got %+v", page.Strokes)
	}

	if ink, err := visibleInk(t.Context(), page.Strokes); err != nil || len(ink) != 0 {
		t.Fatalf("highlighter and eraser yielded %+v, %v", ink, err)
	}

	// Use the highlighter's path as pen ink to check the same cut as the renderer.
	// Its pixel test samples scene x=-15 (visible) and x=10 (erased) at y=20.
	pen := page.Strokes[0]
	pen.Tool = rm.ToolBallpoint2
	ink, err := visibleInk(t.Context(), []rm.Stroke{pen, page.Strokes[1]})
	want := trajectory{X: []float64{-200, -40}, Y: []float64{200, 200}}

	closeEnough := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if err != nil || len(ink) != 1 || !slices.EqualFunc(ink[0].X, want.X, closeEnough) || !slices.Equal(ink[0].Y, want.Y) {
		t.Fatalf("got %+v, %v; want one trajectory %+v", ink, err, want)
	}
}

// TestFullyErasedPageStaysLocal pins that a page whose only ink is erased yields an empty result
// without any request being made.
func TestFullyErasedPageStaysLocal(t *testing.T) {
	p := rm.StrokePoint{X: 5, Y: 7, Width: 8}

	result, err := Recognize(context.Background(), nil, "", []rm.Stroke{
		{Tool: rm.ToolFineliner2, Points: []rm.StrokePoint{p}},
		{Tool: rm.ToolMaskedEraser, Points: []rm.StrokePoint{p}},
	}, "en-US")
	if err != nil || result.Text != "" {
		t.Fatalf("%+v %v", result, err)
	}
}

// TestEraserPreservesVisibleSamples pins that an eraser which misses or only touches a line leaves
// every sample, repeated ones included, and one that crosses it splits the line.
func TestEraserPreservesVisibleSamples(t *testing.T) {
	line := rm.Stroke{Points: []rm.StrokePoint{{X: 0}, {X: 2}, {X: 2}, {X: 10}}}
	for _, tc := range []struct {
		name string
		y    float32
		want []trajectory
	}{
		{"distant", 4, []trajectory{{X: []float64{0, 20, 20, 100}, Y: []float64{0, 0, 0, 0}}}},
		{"tangent", 1, []trajectory{{X: []float64{0, 20, 20, 100}, Y: []float64{0, 0, 0, 0}}}},
		{"crossing", 0, []trajectory{{X: []float64{0, 20, 20, 40}, Y: []float64{0, 0, 0, 0}}, {X: []float64{60, 100}, Y: []float64{0, 0}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eraser := rm.Stroke{Tool: rm.ToolMaskedEraser, Points: []rm.StrokePoint{{X: 5, Y: tc.y, Width: 8}}}

			got, err := visibleInk(t.Context(), []rm.Stroke{line, eraser})
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %v, %v; want %v", got, err, tc.want)
			}
		})
	}
}

// BenchmarkCutManyMasks measures cut on one line against 256 small masks.
func BenchmarkCutManyMasks(b *testing.B) {
	line := []point{{0, 0}, {1024, 0}}

	masks := make([]region, 256)
	for i := range masks {
		masks[i] = disk(point{float64(4*i + 2), 0}, 1)
	}

	for b.Loop() {
		if got := cut(line, masks); len(got) != len(masks)+1 {
			b.Fatalf("got %d visible runs", len(got))
		}
	}
}
