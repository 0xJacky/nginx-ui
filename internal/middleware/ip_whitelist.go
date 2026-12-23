package middleware

import (
	"net/http"
	"net/netip"
	"strings"

	"github.com/0xJacky/Nginx-UI/settings"
	"github.com/gin-gonic/gin"
)

// IPWhiteList rejects clients whose address no entry of the configured list
// covers. An empty list allows everyone, and loopback is always allowed.
func IPWhiteList() gin.HandlerFunc {
	return func(c *gin.Context) {
		clientIP := c.ClientIP()
		if len(settings.AuthSettings.IPWhiteList) == 0 || clientIP == "127.0.0.1" || clientIP == "::1" {
			c.Next()
			return
		}

		if !ipListed(settings.AuthSettings.IPWhiteList, clientIP) {
			c.AbortWithStatus(http.StatusForbidden)
			return
		}

		c.Next()
	}
}

// ipListed reports whether an entry, an address or a CIDR network, covers
// clientIP. An entry that is neither matches nothing.
func ipListed(entries []string, clientIP string) bool {
	client, err := netip.ParseAddr(clientIP)
	if err != nil {
		return false
	}
	client = client.Unmap().WithZone("")

	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if strings.Contains(entry, "/") {
			if network, err := netip.ParsePrefix(entry); err == nil && network.Contains(client) {
				return true
			}
			continue
		}
		if addr, err := netip.ParseAddr(entry); err == nil && addr.Unmap() == client {
			return true
		}
	}
	return false
}
