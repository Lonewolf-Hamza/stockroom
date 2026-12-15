package app

// The Android app: the address phones should use, and QR codes to scan from the screen.

import (
	"fmt"
	"net"
	"net/http"
	"strings"

	"rsc.io/qr"
)

// AndroidAppURL always downloads the newest Android app.
const AndroidAppURL = "https://github.com/Lonewolf-Hamza/stockroom/releases/latest/download/Stockroom-android.apk"

// handlePhone tells the Phone app page which address a phone on the network can use.
func (s *Server) handlePhone(w http.ResponseWriter, r *http.Request, u *User) error {
	var urls []string
	host := r.Host
	if h, _, err := net.SplitHostPort(r.Host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if ip := net.ParseIP(host); host != "" && host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		scheme := "http"
		if s.isHTTPS(r) {
			scheme = "https"
		}
		urls = []string{scheme + "://" + r.Host + "/"} // the address this person already uses
	} else if s.PhoneURLs != nil {
		urls = s.PhoneURLs() // opened on the Stockroom computer itself: its network addresses
	}
	if urls == nil {
		urls = []string{}
	}
	writeJSON(w, 200, map[string]any{"urls": urls, "apk": AndroidAppURL})
	return nil
}

// handleQR draws a QR code of the text as an SVG picture.
func (s *Server) handleQR(w http.ResponseWriter, r *http.Request, u *User) error {
	text := r.URL.Query().Get("text")
	if text == "" || len(text) > 500 {
		return bad("Nothing to draw.")
	}
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return bad("That's too long for a QR code.")
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.Write([]byte(qrSVG(code)))
	return nil
}

func qrSVG(c *qr.Code) string {
	const quiet = 4
	n := c.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n, n, n)
	for y := 0; y < c.Size; y++ {
		for x := 0; x < c.Size; x++ {
			if c.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String()
}
