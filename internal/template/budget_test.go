package template

import (
	"runtime"
	"strings"
	"testing"
	"text/template"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// allocated is the memory fn allocates, in megabytes.
func allocated(fn func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	fn()
	runtime.ReadMemStats(&after)
	return (after.TotalAlloc - before.TotalAlloc) >> 20
}

// growthSteps doublings of 16 bytes pass the budget several times over, and
// still fit in memory when the budget is not enforced, so that a regression
// fails these tests instead of exhausting the machine.
const growthSteps = 21

// A template may come straight from a request, so a short one must not be
// able to keep a processor busy or allocate without bound.
func TestRenderIsBounded(t *testing.T) {
	double := `{{$a := print "0123456789abcdef"}}` + strings.Repeat(`{{$a = print $a $a}}`, growthSteps) + "{{len $a}}\n"
	tenfold := `{{$a := printf "%4096d" 1}}` +
		strings.Repeat(`{{$a = printf "%s%s%s%s%s%s%s%s%s%s" $a $a $a $a $a $a $a $a $a $a}}`, 4) + "{{len $a}}\n"

	cases := map[string]struct {
		content string
		message string
	}{
		"loop over a large number":  {"{{range $i := 30000000}}{{end}}\n", "loop iterations"},
		"nested loops":              {"{{range $i := 1000}}{{range $j := 1000}}{{end}}{{end}}\n", "loop iterations"},
		"loop over the data":        {"{{range .list}}{{range $.list}}{{range $.list}}{{end}}{{end}}{{end}}\n", "loop iterations"},
		"recursive template":        {`{{define "a"}}{{template "a"}}{{template "a"}}{{end}}{{template "a"}}` + "\n", "loop iterations"},
		"print doubling a variable": {double, "bytes of text"},
		"printf growing a variable": {tenfold, "bytes of text"},
		"printf with a huge width":  {`{{printf "%1000000d" 1}}` + "\n", "width and precision"},
		"printf width from a value": {`{{printf "%*d" 1000000 1}}` + "\n", "width and precision"},
		"printf precision":          {`{{printf "%.1000000f" 1.5}}` + "\n", "width and precision"},
		"println doubling":          {`{{$a := println "0123456789abcdef"}}` + strings.Repeat(`{{$a = println $a $a}}`, growthSteps) + "\n", "bytes of text"},
		"escaping doubling":         {`{{$a := html "0123456789abcdef"}}` + strings.Repeat(`{{$a = html $a $a}}`, growthSteps) + "\n", "bytes of text"},
		"output":                    {"{{range $i := 90000}}# padding padding padding padding\n{{end}}", "renders to more than"},
	}
	list := make([]any, 100)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			var err error
			start := time.Now()
			used := allocated(func() {
				_, err = RenderText("t", tc.content, map[string]Variable{"list": {Value: list}})
			})
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.message)
			assert.Less(t, used, uint64(96), "megabytes allocated")
			assert.Less(t, time.Since(start), 10*time.Second)
		})
	}

	// The functions a plugin template may call are bounded the same way.
	for _, content := range []string{double, cases["escaping doubling"].content} {
		var err error
		used := allocated(func() { _, err = RenderPluginText("t", content, nil) })
		require.Error(t, err)
		assert.Contains(t, err.Error(), "bytes of text")
		assert.Less(t, used, uint64(96), "megabytes allocated")
	}
}

// The bounded functions print what the ones of text/template print.
func TestRenderWithinTheBudgetIsUnchanged(t *testing.T) {
	content := strings.Join([]string{
		`{{range $i, $v := .list}}allow {{printf "10.0.%d.%03d" $i 7}}; # {{print "n" $i}} {{printf "%-6s|%5.2f|%q" $v 1.5 "a b"}}`,
		`{{end}}{{define "tail"}}deny {{.}};{{end}}{{template "tail" "all"}}`,
		`# {{html "<a>" 1 2}} {{js "it's"}} {{urlquery "a b" "&"}} {{println "x" 1}}# {{print 1 2 "a" "b" 3}} {{print .list}}`,
		"",
	}, "\n")
	data := map[string]Variable{"list": {Value: []any{"one", "two"}}}

	plain, err := template.New("t").Parse(TrimActionLines(content))
	require.NoError(t, err)
	var want strings.Builder
	require.NoError(t, plain.Execute(&want, templateData(data)))

	rendered, err := RenderText("t", content, data)
	require.NoError(t, err)
	assert.Equal(t, want.String(), rendered)
	assert.Contains(t, rendered, `allow 10.0.1.007; # n1 two   | 1.50|"a b"`)
	assert.Contains(t, rendered, "deny all;")
	assert.Contains(t, rendered, `# &lt;a&gt;1 2 it\'s a+b%26 x 1`)

	rendered, err = RenderText("t", "{{range $i := 5000}}deny 10.0.0.1;\n{{end}}", nil)
	require.NoError(t, err)
	assert.Equal(t, 5000, strings.Count(rendered, "deny 10.0.0.1;"))
}

func TestFormatPadding(t *testing.T) {
	for format, want := range map[string]int{
		"plain":            0,
		"%d %s %v %%":      0,
		"%5d|%-8s|%08.3f":  5 + 8 + 8 + 3,
		"%[2]d %[1]4096s":  4096,
		"%+.2e % x %#04x":  2 + 4,
		"100%":             0,
		"%6.2f%%, %3d of ": 6 + 2 + 3,
	} {
		got, ok := formatPadding(format)
		assert.True(t, ok, format)
		assert.Equal(t, want, got, format)
	}
	for _, format := range []string{"%4097d", "%.4097f", "%*d", "%.*f", "%[1]*d", "%99999999999999999999d"} {
		_, ok := formatPadding(format)
		assert.False(t, ok, format)
	}
}
