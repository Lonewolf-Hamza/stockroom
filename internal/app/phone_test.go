package app

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPhoneApp(t *testing.T) {
	s, base, admin, _ := setup(t)
	urls := func(host string) []any {
		req, _ := http.NewRequest("GET", base+"/api/phone", nil)
		if host != "" {
			req.Host = host
		}
		for _, c := range admin.hc.Jar.Cookies(req.URL) { // the jar skips them when Host is changed
			req.AddCookie(c)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil || res.StatusCode != 200 {
			t.Fatalf("GET /api/phone (host %q): %v %v", host, err, res.Status)
		}
		defer res.Body.Close()
		var out struct {
			URLs []any
			APK  string
		}
		json.NewDecoder(res.Body).Decode(&out)
		if !strings.HasSuffix(out.APK, "/Stockroom-android.apk") {
			t.Fatalf("apk link: %q", out.APK)
		}
		return out.URLs
	}

	// Opened on the Stockroom computer itself (localhost): its network addresses, or none.
	if got := urls(""); len(got) != 0 {
		t.Fatalf("no network addresses expected: %v", got)
	}
	s.PhoneURLs = func() []string { return []string{"http://192.168.1.20:8080/"} }
	if got := urls("localhost:8080"); len(got) != 1 || got[0] != "http://192.168.1.20:8080/" {
		t.Fatalf("localhost: %v", got)
	}
	// Opened from another computer: the address that person already uses.
	if got := urls("stockroom.company.local:8080"); len(got) != 1 || got[0] != "http://stockroom.company.local:8080/" {
		t.Fatalf("by name: %v", got)
	}

	// QR codes are pictures, for people who are signed in.
	res, err := admin.hc.Get(base + "/api/qr?text=" + "http%3A%2F%2F192.168.1.20%3A8080%2Fandroid")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/svg+xml" || !strings.Contains(string(b), "<path") {
		t.Fatalf("qr: %d %s", res.StatusCode, b[:min(len(b), 80)])
	}
	newClient(t, base).must("GET", "/api/qr?text=x", nil, 401)
	newClient(t, base).must("GET", "/api/phone", nil, 401)
	admin.must("GET", "/api/qr?text=", nil, 400)
}
