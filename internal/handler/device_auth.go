package handler

import (
	"crypto/subtle"
	"log"
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

func RequireDevice(c *gin.Context) {
	host, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
	ip := net.ParseIP(host)
	key := os.Getenv("DEVICE_API_KEY")
	cidrs := os.Getenv("DEVICE_ALLOWED_CIDRS")

	deny := func(code int, why string) {
		log.Printf("[Device] denied (%s): %s %s from %s", why, c.Request.Method, c.Request.URL.Path, host)
		c.AbortWithStatusJSON(code, gin.H{"error": "forbidden"})
	}

	if key == "" && cidrs == "" {
		// Development default: only the same machine may call device routes.
		if ip == nil || !ip.IsLoopback() {
			deny(http.StatusForbidden, "not local")
			return
		}
		c.Next()
		return
	}
	if cidrs != "" && (ip == nil || !ipInCIDRs(ip, cidrs)) {
		deny(http.StatusForbidden, "network not allowed")
		return
	}
	if key != "" && subtle.ConstantTimeCompare([]byte(c.GetHeader("X-Device-Key")), []byte(key)) != 1 {
		deny(http.StatusUnauthorized, "bad or missing key")
		return
	}
	c.Next()
}

func ipInCIDRs(ip net.IP, cidrs string) bool {
	for _, s := range strings.Split(cidrs, ",") {
		if _, n, err := net.ParseCIDR(strings.TrimSpace(s)); err == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}
