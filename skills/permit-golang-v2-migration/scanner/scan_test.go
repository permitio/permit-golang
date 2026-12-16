package main

import (
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestIsV1Path(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]bool{
		"github.com/permitio/permit-golang":                   true,
		"github.com/permitio/permit-golang/pkg/permit":        true,
		"github.com/permitio/permit-golang/pkg/models":        true,
		"github.com/permitio/permit-golang/pkg/openapi":       true,
		"github.com/permitio/permit-golang/v2":                false,
		"github.com/permitio/permit-golang/v2/models":         false,
		"github.com/permitio/permit-golang/v3/models":         false,
		"github.com/permitio/permit-golang/v10":               false,
		"github.com/permitio/permit-golang/vendor":            true,
		"github.com/permitio/permit-golang-extras/pkg/permit": false,
		"github.com/permitio/permit-golangx":                  false,
		"example.com/github.com/permitio/permit-golang":       false,
		"": false,
	} {
		if got := isV1Path(path); got != want {
			t.Errorf("isV1Path(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestScanFiles(t *testing.T) {
	t.Parallel()
	const v1File = "package p\n\nimport \"github.com/permitio/permit-golang/pkg/permit\"\n\n" +
		"var _ *permit.Client\n"
	fsys := fstest.MapFS{
		"b.go": {Data: []byte(v1File)},
		"a.go": {Data: []byte(v1File)},
		"a_test.go": {
			Data: []byte(strings.Replace(v1File, "package p", "package p_test", 1)),
		},
		"gen/x.go":          {Data: []byte(v1File)},
		"notes.txt":         {Data: []byte(v1File)},
		"vendor/v/x.go":     {Data: []byte(v1File)},
		"gen/vendor/v/x.go": {Data: []byte(v1File)},
		"testdata/x.go":     {Data: []byte(v1File)},
		".hidden/x.go":      {Data: []byte(v1File)},
		"_skipped/x.go":     {Data: []byte(v1File)},
		"gen/.x.go":         {Data: []byte(v1File)},
		"gen/_x.go":         {Data: []byte(v1File)},
		"dir.go/x.go":       {Data: []byte(v1File)},
		"nested/go.mod":     {Data: []byte("module example.com/nested\n")},
		"nested/y.go":       {Data: []byte(v1File)},
		"two/one.go":        {Data: []byte(v1File)},
		"two/other.go": {
			Data: []byte(strings.Replace(v1File, "package p", "package q", 1)),
		},
		"two/zz_generated_mock.go": {Data: []byte(v1File)},
	}
	uses, err := scan(fsys, v1Packages(t))
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	got := useLines(uses)
	var want []string
	for _, file := range []string{
		"a.go", "a_test.go", "b.go", "dir.go/x.go", "gen/x.go", "nested/y.go", "two/one.go",
		"two/other.go", "two/zz_generated_mock.go",
	} {
		want = append(want, file+":3 github.com/permitio/permit-golang/pkg/permit",
			file+":5 permit.Client")
	}
	if !slices.Equal(got, want) {
		t.Errorf("scan =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// failingFS is a file system whose Open fails for the name bad. It has no other method, so that
// fs.ReadDir and fs.ReadFile open each file through it.
type failingFS struct {
	files fstest.MapFS
	bad   string
}

func (f failingFS) Open(name string) (fs.File, error) {
	if name == f.bad {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}
	return f.files.Open(name)
}

func TestScanRejects(t *testing.T) {
	t.Parallel()
	good := &fstest.MapFile{Data: []byte("package p\n")}
	for name, test := range map[string]struct {
		fsys fs.FS
		want string
	}{
		"a file that does not parse": {
			fsys: fstest.MapFS{"a.go": good, "dir/b.go": {Data: []byte("package p\n\nfunc {\n")}},
			want: "parse dir/b.go: dir/b.go:3:6: expected 'IDENT', found '{'",
		},
		"a file that cannot be read": {
			fsys: failingFS{files: fstest.MapFS{"a.go": good, "dir/b.go": good}, bad: "dir/b.go"},
			want: "read dir/b.go: open dir/b.go: permission denied",
		},
		"a directory that cannot be read": {
			fsys: failingFS{files: fstest.MapFS{"a.go": good, "dir/b.go": good}, bad: "dir"},
			want: "read the directory dir: open dir: permission denied",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, err := scan(test.fsys, v1Packages(t))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("scan = %v, want an error with %q", err, test.want)
			}
		})
	}
}
