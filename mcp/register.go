package mcp

import (
	"github.com/0xJacky/Nginx-UI/mcp/certificate"
	"github.com/0xJacky/Nginx-UI/mcp/config"
	"github.com/0xJacky/Nginx-UI/mcp/nginx"
)

func init() {
	certificate.Init()
	config.Init()
	nginx.Init()
}
