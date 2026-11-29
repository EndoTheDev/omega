package api

// the served bundle's own build stamp: the shell echoes it as /health.bundle so a page can
// compare the bundle it RUNS against the one the server serves. The comparison is the
// statusbar's; here we pin the reader's promises - a bundle that names no build says so by
// saying nothing.

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestReadBundleStamp(t *testing.T) {
	tests := []struct {
		name  string
		files fstest.MapFS
		want  string
	}{
		{
			name:  "the build's stamp is read verbatim",
			files: fstest.MapFS{"build.json": {Data: []byte(`{"build":"aa524346"}`)}},
			want:  "aa524346",
		},
		{
			name:  "surrounding space never rides the stamp",
			files: fstest.MapFS{"build.json": {Data: []byte(`{"build":"  aa524346\n"}`)}},
			want:  "aa524346",
		},
		{
			name:  "a bundle with no build.json names no build (an older lane)",
			files: fstest.MapFS{"index.html": {Data: []byte("<html></html>")}},
			want:  "",
		},
		{
			name:  "malformed json is no claim, never a mismatch",
			files: fstest.MapFS{"build.json": {Data: []byte("not json")}},
			want:  "",
		},
		{
			name:  "an empty field names no build",
			files: fstest.MapFS{"build.json": {Data: []byte(`{"build":""}`)}},
			want:  "",
		},
		{
			name:  "an oversized field is clamped away, never echoed",
			files: fstest.MapFS{"build.json": {Data: []byte(`{"build":"` + strings.Repeat("a", bundleStampCap+1) + `"}`)}},
			want:  "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := readBundleStamp(tt.files); got != tt.want {
				t.Fatalf("readBundleStamp = %q, want %q", got, tt.want)
			}
		})
	}
}
