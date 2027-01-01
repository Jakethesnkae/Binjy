//go:build !js

package main

import (
	"net"
	"net/http"
	"time"
)

func transport(dialer *net.Dialer) http.RoundTripper {
	return &http.Transport{DialContext: dialer.DialContext, ResponseHeaderTimeout: 60 * time.Second, MaxIdleConnsPerHost: 32, IdleConnTimeout: 30 * time.Second}
}
