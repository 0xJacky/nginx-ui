package nginx

import (
	"fmt"
	"strings"
	"testing"

	"github.com/0xJacky/Nginx-UI/internal/ngxconf/ast"
	"github.com/0xJacky/Nginx-UI/internal/ngxconf/parser"
)

func TestNgxConfParse(t *testing.T) {
	n, err := parser.ParseFile("conf/nextcloud_ngx.conf")
	if err != nil {
		fmt.Println(err)
		return
	}

	fn(n.Block, 0)

	c, err := ParseNgxConfig("conf/nextcloud_ngx.conf")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(c)
	c, err = ParseNgxConfig("conf/test.conf")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(c)
}

func fn(block *ast.Block, deep int) {
	if block == nil {
		return
	}
	for _, v := range block.Directives {
		for _, c := range v.LeadingComments {
			fmt.Println(strings.Repeat("\t", deep), c.Raw)
		}

		// Convert directive parameters to their source strings.
		params := v.ParamRaws()
		fmt.Printf("%s%s %s\n", strings.Repeat("\t", deep), v.SourceName(), strings.Join(params, " "))
		fn(v.Block, deep+1)
	}
}
