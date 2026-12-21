package main

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// Every way open can fail on a bad upload is the user's error (400), and
// leaves nothing of the label in scratch space.
func TestOpenRefusesBadPDFs(t *testing.T) {
	requirePoppler(t)
	for _, c := range []struct {
		name string
		data []byte
		shim string // a pdfinfo in place of the real one
		want string
	}{
		{"corrupt bytes", []byte("%PDF-1.4\ngarbage"), "", "couldn't read that pdf: "},
		// Some pdfinfo versions refuse an empty PDF themselves; others report
		// "Pages: 0". Both are a 400, but only the second gets our wording.
		{"no pages", makeLabelPDF(0), "", ""},
		{"pdfinfo counts no pages", makeLabelPDF(0), `echo "Pages:           0"`, "that pdf has no pages"},
		{"-box fails", makeLabelPDF(1), `case " $* " in *" -box "*) echo "box broke" >&2; exit 1;; esac
exec "$REAL" "$@"`, "couldn't read that pdf: box broke"},
		{"no page boxes", makeLabelPDF(1), `case " $* " in *" -box "*) exit 0;; esac
exec "$REAL" "$@"`, "couldn't read that pdf's page sizes: no page boxes for page 1"},
	} {
		t.Run(c.name, func(t *testing.T) { // not parallel: t.Setenv
			if c.shim != "" {
				shimTool(t, "pdfinfo", c.shim)
			}
			tmp := t.TempDir()
			t.Setenv("TMPDIR", tmp)
			doc, err := newPDFRenderer(203, discardLog).open(t.Context(), c.data)
			var ue *userError
			if doc != nil || !errors.As(err, &ue) || ue.Status != 400 || !strings.HasPrefix(ue.Msg, c.want) {
				t.Errorf("open = %v, %v; want a 400 %q", doc, err, c.want)
			}
			if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
				t.Errorf("left in scratch space: %v (%v)", left, err)
			}
		})
	}
}

// No scratch space is our problem, not the upload's: a 500, never a 400.
func TestOpenWithoutScratchSpace(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir()+"/missing")
	_, err := newPDFRenderer(203, discardLog).open(t.Context(), makeLabelPDF(1))
	var ue *userError
	if err == nil || errors.As(err, &ue) || !strings.HasPrefix(err.Error(), "scratch space: ") {
		t.Fatalf("err = %v, want a plain scratch space error", err)
	}
}

func TestFitCanvasWithoutCanvas(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		w, h int
		pix  []uint8
	}{
		{"landscape turns clockwise", 3, 2, []uint8{
			1, 2, 3,
			4, 5, 6}},
		{"portrait stays", 2, 3, []uint8{
			4, 1,
			5, 2,
			6, 3}},
	} {
		got := fitCanvas(grayFrom(c.w, c.h, c.pix...), canvas{})
		want := []uint8{4, 1, 5, 2, 6, 3}
		if got.Rect.Dx() != 2 || got.Rect.Dy() != 3 || !slices.Equal(got.Pix, want) {
			t.Errorf("%s: %v %v, want 2x3 %v", c.name, got.Rect, got.Pix, want)
		}
	}
}
