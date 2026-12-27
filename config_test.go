package main

import (
	"strings"
	"testing"
)

func TestConfigRequiresLPrintURI(t *testing.T) {
	t.Setenv("LPRINT_URI", "")
	if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "LPRINT_URI is required") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigDefaults(t *testing.T) {
	t.Setenv("LPRINT_URI", "ipp://192.0.2.10:8000/ipp/print/q")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.UserHeader != "" {
		t.Errorf("USER_HEADER should be opt-in, got %q", c.UserHeader)
	}
	if c.MaxUpload != 20<<20 || c.DPI != 203 || c.DefaultMedia != "na_index-4x6_4x6in" {
		t.Errorf("defaults = %+v", c)
	}
}

func TestConfigRejectsBadNumbers(t *testing.T) {
	t.Setenv("LPRINT_URI", "ipp://192.0.2.10/ipp/print/q")
	t.Setenv("MAX_UPLOAD_MB", "0")
	t.Setenv("RENDER_DPI", "lots")
	_, err := loadConfig()
	if err == nil || !strings.Contains(err.Error(), "MAX_UPLOAD_MB") || !strings.Contains(err.Error(), "RENDER_DPI") {
		t.Fatalf("err = %v", err)
	}
}

func TestConfigZPLLabelTop(t *testing.T) {
	t.Setenv("LPRINT_URI", "ipp://192.0.2.10/ipp/print/q")
	if c, err := loadConfig(); err != nil || c.ZPLLabelTop != nil {
		t.Errorf("unset: %+v, %v; want it off", c.ZPLLabelTop, err)
	}
	for v, want := range map[string]*zplLabelTop{
		"":         nil,
		"-4,-12":   {-4, -12},
		" -4, 12 ": {-4, 12},
		"0,0":      {0, 0}, // on: sends ^LT0
		"-120,120": {-120, 120},
	} {
		t.Setenv("ZPL_LABEL_TOP", v)
		c, err := loadConfig()
		if err != nil {
			t.Errorf("%q: %v", v, err)
			continue
		}
		if got := c.ZPLLabelTop; (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%q: got %+v, want %+v", v, got, want)
		}
	}
	for _, v := range []string{"-4", ",", "-4,", ",-12", "-4,-12,0", "a,b", "-4,1.5", "-4;-12", "-121,0", "0,121",
		"99999999999999999999,0"} {
		t.Setenv("ZPL_LABEL_TOP", v)
		if _, err := loadConfig(); err == nil || !strings.Contains(err.Error(), "ZPL_LABEL_TOP") {
			t.Errorf("%q: err = %v, want one naming ZPL_LABEL_TOP", v, err)
		}
	}
}
