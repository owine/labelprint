package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestZPLLabelTopOffSendsTheInput(t *testing.T) {
	t.Parallel()
	in := []byte("^XA^POI^FDx^FS^XZ")
	var off *zplLabelTop
	if got := off.apply(in); &got[0] != &in[0] || len(got) != len(in) {
		t.Errorf("got %q, want the input itself", got)
	}
}

func TestZPLLabelTopApply(t *testing.T) {
	t.Parallel()
	const same = "" // want the input back
	for _, c := range []struct{ name, in, want string }{
		{"upright", "^XA^PON^FDx^FS^XZ", "^XA^LT-4^PON^FDx^FS^XZ"},
		{"inverted", "^XA^FDx^FS^POI^XZ\n", "^XA^LT-12^FDx^FS^POI^XZ\n"},
		{"no ^PO", "^XA^FDx^FS^XZ", "^XA^LT-4^PON^FDx^FS^XZ"},
		{"lowercase", "^xa^poi^fdx^fs^xz", "^xa^LT-12^poi^fdx^fs^xz"},
		{"last ^PO wins", "^XA^POI^FDx^FS^PON^XZ", "^XA^LT-4^POI^FDx^FS^PON^XZ"},
		{"^PO without a value is N", "^XA^PO^FDx^FS^XZ", "^XA^LT-4^PO^FDx^FS^XZ"},
		{"^PO value on the next line", "^XA^PO\nI^XZ", "^XA^LT-12^PO\nI^XZ"},
		{"not a ^PO", "^XA^FDPOI^FS^XZ", "^XA^LT-4^PON^FDPOI^FS^XZ"},

		{"mixed", "^XA^PON^XZ\n^XA^POI^XZ\n^XA^PON^XZ", "^XA^LT-4^PON^XZ\n^XA^LT-12^POI^XZ\n^XA^LT-4^PON^XZ"},
		{"carried", "^XA^POI^XZ^XA^FDx^FS^XZ^XA^PON^XZ^XA^XZ",
			"^XA^LT-12^POI^XZ^XA^LT-12^POI^FDx^FS^XZ^XA^LT-4^PON^XZ^XA^LT-4^PON^XZ"},
		{"around the formats", "\xef\xbb\xbf~SD15\n^XA^XZ junk ^XA^XZ tail", "\xef\xbb\xbf~SD15\n^XA^LT-4^PON^XZ junk ^XA^LT-4^PON^XZ tail"},

		{"own ^LT", "^XA^LT5^POI^XZ", same},
		{"own ^lt", "^xa^poi^lt5^xz", same},
		{"^DF", "^XA^DFR:SHIP.ZPL^FS^FN1^FS^XZ", same},
		{"own ^LT, ^PO still carried", "^XA^LT5^POI^XZ^XA^XZ", "^XA^LT5^POI^XZ^XA^LT-12^POI^XZ"},
		{"^DF, ^PO still carried", "^XA^DFR:A.ZPL^POI^XZ^XA^XFR:A.ZPL^XZ", "^XA^DFR:A.ZPL^POI^XZ^XA^LT-12^POI^XFR:A.ZPL^XZ"},

		{"~DY", "~DYR:A,B,G,4,1,\x00^XA\xff^XA^XZ", same},
		{"~dy after a format", "^XA^XZ~dyR:A,B,G,4,1,abcd", same},
		{"^CC", "^XA^CC+^XZ+XA+XZ^XA^XZ", same},
		{"~cc", "~cc+^XA^XZ", same},
		{"~CC at the end", "^XA^XZ~CC", same},
		{"~CC then a newline", "~CC\n^XA^XZ", same},
		{"~CC^ changes nothing", "~CC^^XA^XZ", "~CC^^XA^LT-4^PON^XZ"},
		{"^cc^ changes nothing", "^xa^cc^^poi^xz", "^xa^LT-12^cc^^poi^xz"},
		{"~CC^, then a real change", "~CC^~CC+^XA^XZ", same},
		{"^CC^, then a real change", "^XA^CC^^CC+^XZ", same},

		// ^JUS would save an earlier format's ^LT to the printer
		{"^JU", "^XA^JUS^XZ", same},
		{"^ju after a format", "^XA^XZ^xa^jus^xz", same},
		{"^JU before a format", "^XA^JUS^XZ^XA^XZ", same},
		{"^JU outside a format", "^XA^XZ^JUS", same},

		// how Windows drivers start a file, without and with their usual ^JUS
		{"windows driver", "CT~~CD,~CC^~CT~\n^XA~TA000~JSN^LT0^MNW^MTT^PON^LH0,0^XZ\n^XA^MMT^PW812^LL1218^FDx^FS^XZ",
			"CT~~CD,~CC^~CT~\n^XA~TA000~JSN^LT0^MNW^MTT^PON^LH0,0^XZ\n^XA^LT-4^PON^MMT^PW812^LL1218^FDx^FS^XZ"},
		{"windows driver, ^JUS", "CT~~CD,~CC^~CT~\n^XA^LT0^PON^JUS^XZ\n^XA^MMT^PW812^FDx^FS^XZ", same},

		{"missing ^XZ", "^XA^POI^FDx", "^XA^LT-12^POI^FDx"},
		{"second missing ^XZ", "^XA^POI^XZ^XA^FDx", "^XA^LT-12^POI^XZ^XA^LT-12^POI^FDx"},
		{"bare ^XA", "^XA", "^XA^LT-4^PON"},
		{"no format", "~JC", same},
		{"empty", "", same},
		{"bytes that aren't UTF-8", "^XA^FO1,1^GFB,3,3,1,\xff\x00\xfe^FS^XZ", "^XA^LT-4^PON^FO1,1^GFB,3,3,1,\xff\x00\xfe^FS^XZ"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.want == same {
				c.want = c.in
			}
			in := []byte(c.in)
			if got := string((&zplLabelTop{Upright: -4, Inverted: -12}).apply(in)); got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
			if string(in) != c.in {
				t.Errorf("the input was modified: %q", in)
			}
		})
	}
}

// 0 is a setting, not "off": it undoes whatever ^LT the last job left.
func TestZPLLabelTopZeroAndPositive(t *testing.T) {
	t.Parallel()
	got := string((&zplLabelTop{Upright: 0, Inverted: 7}).apply([]byte("^XA^XZ^XA^POI^XZ")))
	if want := "^XA^LT0^PON^XZ^XA^LT7^POI^XZ"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestPrintZPLAppliesLabelTop(t *testing.T) {
	t.Parallel()
	fake, h := newTestServer(t, func(c *config) { c.ZPLLabelTop = &zplLabelTop{Upright: -4, Inverted: -12} })
	// each copy starts upright again, though the one before ended inverted
	rec, _ := post(t, h, "/api/print", "a.zpl", []byte("^XA^FDx^FS^XZ^XA^POI^XZ"), map[string]string{"copies": "2"})
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	jobs := fake.printJobs()
	if len(jobs) != 1 {
		t.Fatalf("%d Print-Jobs, want 1", len(jobs))
	}
	if want := strings.Repeat("^XA^LT-4^PON^FDx^FS^XZ^XA^LT-12^POI^XZ\n", 2); string(jobs[0].Data) != want {
		t.Errorf("sent %q, want %q", jobs[0].Data, want)
	}
}

// The preview shows the upload: the setting changes nothing in it.
func TestPreviewIgnoresLabelTop(t *testing.T) {
	t.Parallel()
	zpl := []byte("^XA^PW812^LL1624^FO50,50^BY3^BCN,200^FD>:" + fakeUPS + "^FS^XZ")
	_, off := newTestServer(t)
	_, on := newTestServer(t, func(c *config) { c.ZPLLabelTop = &zplLabelTop{Upright: 120, Inverted: 120} })
	want, _ := post(t, off, "/api/preview", "a.zpl", zpl, nil)
	got, out := post(t, on, "/api/preview", "a.zpl", zpl, nil)
	if got.Code != 200 || out["fitWarning"] == nil || out["tracking"] == nil || out["pages"] == nil {
		t.Fatalf("status %d, reply %v", got.Code, out)
	}
	if !bytes.Equal(got.Body.Bytes(), want.Body.Bytes()) {
		t.Error("the preview changed with the setting")
	}
}

func TestMaintenanceAppliesLabelTop(t *testing.T) {
	t.Parallel()
	testLabel, err := os.ReadFile("testdata/test-label-4x6.zpl")
	if err != nil {
		t.Fatal(err)
	}
	for action, want := range map[string]string{
		"feed":       "^XA^LT-4^PON^FO0,0^GB1,1,1^FS^XZ\n",
		"test-label": "^XA^LT-4^PON" + strings.TrimPrefix(string(testLabel), "^XA"),
	} {
		fake, h := newTestServer(t, func(c *config) { c.ZPLLabelTop = &zplLabelTop{Upright: -4, Inverted: -12} })
		rec, _ := postMaintenance(t, h, `{"action":"`+action+`"}`, "same-origin")
		if rec.Code != 200 {
			t.Fatalf("%s: status %d: %s", action, rec.Code, rec.Body)
		}
		jobs := fake.printJobs()
		if len(jobs) != 1 {
			t.Fatalf("%s: %d Print-Jobs, want 1", action, len(jobs))
		}
		if got := string(jobs[0].Data); got != want {
			t.Errorf("%s: sent %q, want %q", action, got, want)
		}
	}
}

// FuzzZPLLabelTop checks the rewrite of an untrusted upload only ever adds
// its own commands right after a ^XA: taking them out again gives the input.
//
//	go test -run '^$' -fuzz '^FuzzZPLLabelTop$' -fuzztime 60s .
func FuzzZPLLabelTop(f *testing.F) {
	sample, err := os.ReadFile("testdata/sample.zpl")
	if err != nil {
		f.Fatal(err)
	}
	f.Add(sample)
	for _, s := range append(zplFuzzSeeds(),
		"^XA^PON^XZ^XA^POI^XZ^XA^XZ", "^xa^poi^xz^xa", "^XA^LT5^POI^XZ^XA^XZ", "^XA^DFR:A.ZPL^FS^XZ^XA^XFR:A.ZPL^XZ",
		"^XA^JUS^XZ", "~DYR:A,B,G,4,1,^XA\x00", "^XA^CC+^XZ", "~CC^~CT~^XA^XZ", "^XA^XZ^XA^JUS^XZ", "^XA^XA^PO^XZ^XZ", "^XA^LT-4^PON^XZ^XA^PO\nI",
	) {
		f.Add([]byte(s))
	}
	lt := &zplLabelTop{Upright: -4, Inverted: 12}
	f.Fuzz(func(t *testing.T, data []byte) {
		in := bytes.Clone(data)
		out := lt.apply(data)
		if !bytes.Equal(data, in) {
			t.Fatal("the input was modified")
		}
		if got := stripLabelTop(t, in, out); !bytes.Equal(got, in) {
			t.Fatalf("without the inserted commands: %q\nwant %q", got, in)
		}
		// every format now has its ^LT, or is one to leave alone
		if again := lt.apply(out); !bytes.Equal(again, out) {
			t.Fatalf("a second pass changed %q\nto %q", out, again)
		}
	})
}

// stripLabelTop takes FuzzZPLLabelTop's inserted commands out of out. in says
// which are inserted: a format with its own ^LT or ^PO straight after ^XA
// never gets another.
func stripLabelTop(t *testing.T, in, out []byte) []byte {
	t.Helper()
	hasCmd := func(b []byte, cmd string) bool { return len(b) >= 3 && strings.EqualFold(string(b[:3]), cmd) }
	var got []byte
	for len(out) > 0 {
		if n := len(got); n >= 3 && n <= len(in) && hasCmd(got[n-3:], "^XA") && !hasCmd(in[n:], "^LT") {
			for top, po := range map[string]string{"^LT-4": "^PON", "^LT12": "^POI"} {
				rest, ok := bytes.CutPrefix(out, []byte(top))
				if !ok {
					continue
				}
				if !hasCmd(in[n:], "^PO") {
					rest = bytes.TrimPrefix(rest, []byte(po))
				}
				out = rest
				break
			}
			if len(out) == 0 {
				break
			}
		}
		got = append(got, out[0])
		out = out[1:]
	}
	return got
}
