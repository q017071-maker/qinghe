package service

import "testing"

func TestPhotoMode(t *testing.T) {
	for raw, want := range map[string]string{`{"isPhoto":0}`: "location", `{"isPhoto":"0"}`: "location", `{"isPhoto":1}`: "photo", `{"isPhoto":"1"}`: "photo", `{}`: "unknown", `{"isPhoto":null}`: "unknown", `{"isPhoto":2}`: "unknown"} {
		if got := photoMode([]byte(raw)); got != want {
			t.Errorf("%s: %s", raw, got)
		}
	}
}
