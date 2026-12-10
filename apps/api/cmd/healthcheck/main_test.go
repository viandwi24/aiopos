package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbe(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	defer ok.Close()
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	defer bad.Close()

	if err := probe(ok.URL); err != nil {
		t.Fatalf("200 should pass: %v", err)
	}
	if err := probe(bad.URL); err == nil {
		t.Fatal("503 should fail")
	}
	if err := probe("http://127.0.0.1:1/health"); err == nil {
		t.Fatal("closed port should fail")
	}
}
