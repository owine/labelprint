package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// zplLabelTop is ZPL_LABEL_TOP: the ^LT (label top, in dots) raw ZPL prints
// with, by orientation. LPrint passes raw ZPL through untouched, so without
// this it prints at whatever ^LT the last job left on the printer. A nil
// *zplLabelTop is the setting turned off; 0,0 is on.
type zplLabelTop struct{ Upright, Inverted int }

// maxLabelTop is ^LT's range either way, from Zebra's ZPL guide.
const maxLabelTop = 120

func parseZPLLabelTop(v string) (*zplLabelTop, error) {
	if v == "" {
		return nil, nil
	}
	up, inv, ok := strings.Cut(v, ",")
	upright, err1 := strconv.Atoi(strings.TrimSpace(up))
	inverted, err2 := strconv.Atoi(strings.TrimSpace(inv))
	if !ok || err1 != nil || err2 != nil || max(upright, inverted) > maxLabelTop || min(upright, inverted) < -maxLabelTop {
		return nil, fmt.Errorf(`ZPL_LABEL_TOP=%q: want "<upright>,<inverted>", two whole numbers from %d to %d`,
			v, -maxLabelTop, maxLabelTop)
	}
	return &zplLabelTop{Upright: upright, Inverted: inverted}, nil
}

var (
	// Files sent as they are. ~DY can carry raw binary, where a ^XA would be
	// data. ^JU can save the printer's settings, and with them the ^LT put in
	// an earlier format. After ^CC/~CC the caret isn't the command prefix any
	// more, unless it's ~CC^, which changes nothing: Windows drivers start
	// files with it.
	zplNoRewrite = regexp.MustCompile(`(?i)~DY|\^JU|[\^~]CC(?:[^^]|$)`)
	// A format to leave alone: it sets its own ^LT, or it's a template (^DF,
	// which would store ours).
	zplKeepTop = regexp.MustCompile(`(?i)\^(?:LT|DF)`)
	// The last ^PO, since .* is greedy. Anything but I is N, the default.
	zplLastOrientation = regexp.MustCompile(`(?is)^.*\^PO\s*(I?)`)
)

// apply returns data with ^LT, and ^PO where the format has none, inserted
// after each ^XA. Both stay set on the printer until the next one or a power
// cycle, so every format gets its own, whichever way up it is: otherwise it
// would print with the last job's. data isn't modified, and is returned as it
// is when there's nothing to insert. This is for the print path only; the
// preview shows the upload.
func (lt *zplLabelTop) apply(data []byte) []byte {
	if lt == nil || zplNoRewrite.Match(data) {
		return data
	}
	var out []byte
	inverted := false // carried from format to format, as on the printer
	rest := data
	for m := zplFormatRe.FindSubmatchIndex(rest); m != nil; m = zplFormatRe.FindSubmatchIndex(rest) {
		start, end := m[2], m[3] // between ^XA and ^XZ
		format := rest[start:end]
		po := zplLastOrientation.FindSubmatchIndex(format)
		if po != nil {
			inverted = po[3] > po[2]
		}
		out = append(out, rest[:start]...)
		if !zplKeepTop.Match(format) {
			top, orientation := lt.Upright, "^PON"
			if inverted {
				top, orientation = lt.Inverted, "^POI"
			}
			out = fmt.Appendf(out, "^LT%d", top)
			if po == nil {
				out = append(out, orientation...)
			}
		}
		out = append(out, rest[start:m[1]]...)
		rest = rest[m[1]:]
	}
	if out == nil {
		return data
	}
	return append(out, rest...)
}
