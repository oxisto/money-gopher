package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWithGzip(t *testing.T) {
	body := strings.Repeat(`{"amount":100,"currency":"EUR"},`, 200)
	h := withGzip(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "999")
		_, _ = io.WriteString(w, body)
	}))

	t.Run("compresses for a client that accepts gzip", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/graphql", nil)
		req.Header.Set("Accept-Encoding", "br, gzip, deflate")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if rec.Header().Get("Content-Length") != "" {
			t.Errorf("the uncompressed Content-Length must not be sent")
		}
		zr, err := gzip.NewReader(rec.Body)
		if err != nil {
			t.Fatalf("gzip.NewReader() error = %v", err)
		}
		got, _ := io.ReadAll(zr)
		if string(got) != body {
			t.Errorf("decompressed body differs from what the handler wrote")
		}
		if rec.Body.Len() >= len(body) {
			t.Errorf("compressed %d bytes, not smaller than %d", rec.Body.Len(), len(body))
		}
	})

	t.Run("leaves other clients alone", func(t *testing.T) {
		for _, enc := range []string{"", "br", "gzip;q=0"} {
			req := httptest.NewRequest(http.MethodPost, "/graphql", nil)
			req.Header.Set("Accept-Encoding", enc)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Header().Get("Content-Encoding") != "" || rec.Body.String() != body {
				t.Errorf("Accept-Encoding %q: got a compressed or altered body", enc)
			}
		}
	})
}
