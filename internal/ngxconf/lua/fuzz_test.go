package lua

import (
	"strings"
	"testing"
)

func FuzzScanBlock(f *testing.F) {
	seeds := []string{
		`ngx.say("ok") }`,
		`local t = { a = { 1, 2 } } }`,
		`-- } comment` + "\n" + `ngx.say("#") }`,
		`--[[ } ]] [==[ } ]==] }`,
		`"unclosed } ` + "\n" + `}`,
		`"unclosed \` + "\n" + `}`,
		`local s = [=[ ]]=] } ]=] }`,
		`}`,
		``,
	}
	for _, s := range seeds {
		f.Add(s, 0)
		f.Add("{"+s, 1)
	}

	f.Fuzz(func(t *testing.T, src string, pos int) {
		bodyEnd, nextPos, ok := ScanBlock(src, pos)
		if bodyEnd < 0 || bodyEnd > len(src) {
			t.Fatalf("bodyEnd out of range: %d (len=%d)", bodyEnd, len(src))
		}
		if nextPos < 0 || nextPos > len(src) {
			t.Fatalf("nextPos out of range: %d (len=%d)", nextPos, len(src))
		}
		if ok {
			if bodyEnd >= len(src) || src[bodyEnd] != '}' {
				t.Fatalf("ok=true but src[bodyEnd] != '}' (bodyEnd=%d, len=%d)", bodyEnd, len(src))
			}
			if nextPos != bodyEnd+1 {
				t.Fatalf("ok=true but nextPos=%d != bodyEnd+1=%d", nextPos, bodyEnd+1)
			}
		} else {
			if bodyEnd != len(src) || nextPos != len(src) {
				t.Fatalf("ok=false but bodyEnd=%d, nextPos=%d, len=%d", bodyEnd, nextPos, len(src))
			}
		}
	})
}

func FuzzFormat(f *testing.F) {
	seeds := []string{
		`auto_ssl:ssl_certificate()`,
		"if #list > 0 then\nreturn -1\nend",
		"local t = { a = 1, [k] = 2 }\nngx.timer.at(0, function(p)\nngx.say(p)\nend)",
		"local s = [[\nhello\n  world\n]]\nreturn s",
		"repeat\nx = x + 1\nuntil x > 10",
		"::label::\ngoto label",
		"local n = 0xffULL + 1.5e-3 + 12i",
		"if a then x = 1 -- comment\nend",
		"local bad = \"unclosed",
		"!\r\r",
		"local t = { [ [[a]] ] = - -1 }",
		strings.Repeat("do\n", DefaultMaxDepth+2) + "ngx.say(1)\n" + strings.Repeat("end\n", DefaultMaxDepth+2),
		"",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	opts := Options{StartIndent: "    ", Indent: "    "}
	f.Fuzz(func(t *testing.T, code string) {
		out, err := Format(code, opts)
		if err != nil {
			// Error fallback must equal Reindent and remain idempotent.
			want := Reindent(code, opts.StartIndent, "")
			if out != want {
				t.Fatalf("Format error fallback mismatch: got %q, want %q", out, want)
			}
			out2, err2 := Format(out, opts)
			if err2 == nil {
				t.Fatalf("Format unexpectedly succeeded on error fallback:\ninput: %q\nout1: %q\nout2: %q", code, out, out2)
			}
			if out2 != out {
				t.Fatalf("Format error fallback not idempotent:\ninput: %q\nout1: %q\nout2: %q", code, out, out2)
			}
			return
		}
		// Valid formatted output must be idempotent.
		out2, err2 := Format(out, opts)
		if err2 != nil {
			t.Fatalf("Format failed on its own output:\ninput: %q\nout1: %q\nerr2: %v", code, out, err2)
		}
		if out2 != out {
			t.Fatalf("Format not idempotent:\ninput: %q\nout1: %q\nout2: %q", code, out, out2)
		}
	})
}

func FuzzReindent(f *testing.F) {
	f.Add("    local x = 1\n    local s = [[\nraw\n]]\n", "\t", "\t")
	f.Add("", "", "")
	f.Add("  --[=[\nfoo\n]=]\n  bar", "    ", "")

	f.Fuzz(func(t *testing.T, code, startIndent, indentUnit string) {
		_ = Reindent(code, startIndent, indentUnit)
	})
}
