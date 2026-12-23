// SPDX-License-Identifier: AGPL-3.0-or-later
// Copyright (C) 2026 Qjrxy contributors
// Copyright (C) 2026 Qinghe contributors

package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPWAStaticAssets(t *testing.T) {
	handler, err := Handler()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		path        string
		contentType string
		header      string
		headerValue string
		bodyPart    string
	}{
		{"/manifest.webmanifest", "application/manifest+json", "", "", `"short_name": "青禾"`},
		{"/sw.js", "text/javascript", "Service-Worker-Allowed", "/", "qinghe-pwa-v1"},
		{"/icons/icon-192.png", "image/png", "", "", "\x89PNG\r\n\x1a\n"},
		{"/icons/icon-512.png", "image/png", "", "", "\x89PNG\r\n\x1a\n"},
		{"/icons/icon-maskable-512.png", "image/png", "", "", "\x89PNG\r\n\x1a\n"},
		{"/apple-touch-icon.png", "image/png", "", "", "\x89PNG\r\n\x1a\n"},
	}
	for _, tc := range cases {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			result := rec.Result()
			defer result.Body.Close()
			if result.StatusCode != http.StatusOK {
				t.Fatalf("status = %d, want 200", result.StatusCode)
			}
			if got := result.Header.Get("Content-Type"); !strings.Contains(strings.ToLower(got), tc.contentType) {
				t.Fatalf("Content-Type = %q, want contain %q", got, tc.contentType)
			}
			if tc.header != "" && result.Header.Get(tc.header) != tc.headerValue {
				t.Fatalf("%s = %q, want %q", tc.header, result.Header.Get(tc.header), tc.headerValue)
			}
			body, err := io.ReadAll(io.LimitReader(result.Body, 64<<10))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(body), tc.bodyPart) {
				t.Fatalf("response body does not contain expected fingerprint")
			}
		})
	}
}
