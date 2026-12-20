package nginx

import (
	"github.com/tufanbarisyildirim/gonginx/dumper"
)

func (c *NgxConfig) FmtCode() (fmtContent string) {
	fmtContent = dumper.DumpConfig(c.c, dumper.IndentedStyle)
	return
}

func FmtCode(content string) (fmtContent string, err error) {
	c, err := parseContent(content)
	if err != nil {
		return
	}
	fmtContent = dumper.DumpConfig(c, dumper.IndentedStyle)
	return
}
