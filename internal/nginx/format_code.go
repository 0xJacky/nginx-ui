package nginx

import (
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/dumper"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

func (c *NgxConfig) FmtCode() (fmtContent string) {
	fmtContent = dumper.DumpConfig(c.c, dumper.IndentedStyle)
	return
}

func FmtCode(content string) (fmtContent string, err error) {
	c, err := parser.ParseString(content)
	if err != nil {
		return
	}
	fmtContent = dumper.DumpConfig(c, dumper.IndentedStyle)
	return
}
