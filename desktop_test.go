package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNormalizeServer(t *testing.T) {
	for in, want := range map[string]string{
		"192.168.1.20:8080":              "http://192.168.1.20:8080/",
		" stockroom.company.local ":          "http://stockroom.company.local/",
		"https://stock.example.com/p/1/": "https://stock.example.com/",
	} {
		if got, err := normalizeServer(in); err != nil || got != want {
			t.Errorf("%q: got %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "ftp://x", "http://"} {
		if _, err := normalizeServer(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

func TestCheckServer(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"version": "x", "needs_setup": false})
	}))
	defer ok.Close()
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>")) }))
	defer other.Close()
	if _, err := checkServer(ok.URL + "/"); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServer(other.URL + "/"); err == nil {
		t.Fatal("a non-Stockroom site should be refused")
	}
}
