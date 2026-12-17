package scripts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// tarGz returns a tar.gz archive that holds one file. The file's mode is 0644, so a test can
// tell that fetch-tool.sh made the binary executable.
func tarGz(t *testing.T, name, content string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	header := &tar.Header{Name: name, Mode: 0o644, Size: int64(len(content)), Typeflag: tar.TypeReg}
	if err := tw.WriteHeader(header); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// sumLines returns the sha256 lines of an entry of tools/binaries.lock: sum for this machine's
// platform, and a different one for each other platform that every entry needs.
func sumLines(sum string) string {
	var lines strings.Builder
	for platform := range strings.FieldsSeq("darwin/arm64 darwin/amd64 linux/amd64 linux/arm64") {
		if platform == runtime.GOOS+"/"+runtime.GOARCH {
			fmt.Fprintf(&lines, "sha256.%s = %s\n", platform, sum)
		} else {
			fmt.Fprintf(&lines, "sha256.%s = %s\n", platform, sha256Hex([]byte(platform)))
		}
	}
	return lines.String()
}

// startArchiveServer starts a TLS server of release archives that stops when the test ends. It
// serves archives, a map from a URL path to an archive, and redirects each path in redirects to
// its URL. It returns the server's URL and the settings with which fetch-tool.sh reaches it.
func startArchiveServer(t *testing.T, archives map[string][]byte, redirects map[string]string,
) (url string, settings map[string]string) {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if target, ok := redirects[r.URL.Path]; ok {
			http.Redirect(w, r, target, http.StatusFound)
		} else if archive, ok := archives[r.URL.Path]; ok {
			_, _ = w.Write(archive)
		} else {
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"ca.pem": string(pem.EncodeToMemory(
		&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}))})
	return server.URL, map[string]string{
		"CURL_CA_BUNDLE": filepath.Join(dir, "ca.pem"),
		"NO_PROXY":       "127.0.0.1", "no_proxy": "127.0.0.1",
	}
}

func TestFetchTool(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Fatalf("fetch-tool.sh supports darwin and linux; this test runs on %s", runtime.GOOS)
	}
	const content = "#!/bin/sh\necho fake-tool 1.2.3\n"
	// names are the os.* and arch.* lines of the entry. They give every Go OS and architecture a
	// release name that differs from its Go name and from the other release names.
	const names = "os.darwin = release-darwin\nos.linux = release-linux\n" +
		"arch.amd64 = release-amd64\narch.arm64 = release-arm64\n"
	release := "1.2.3-release-" + runtime.GOOS + "-release-" + runtime.GOARCH
	goRelease := "1.2.3-" + runtime.GOOS + "-" + runtime.GOARCH
	archive := tarGz(t, "fake-tool-"+release+"/fake-tool", content)
	goArchive := tarGz(t, "fake-tool-"+goRelease+"/fake-tool", content)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	t.Cleanup(plain.Close)
	file := "/v1.2.3/" + release + ".tar.gz"
	url, settings := startArchiveServer(t, map[string][]byte{
		file:                              archive,
		"/moved/" + goRelease + ".tar.gz": goArchive,
		"/tampered/" + release + ".tar.gz": bytes.Replace(
			archive,
			archive[20:24],
			[]byte("zzzz"),
			1,
		),
	}, map[string]string{
		"/v1.2.3/" + goRelease + ".tar.gz": "/moved/" + goRelease + ".tar.gz",
		"/http/" + release + ".tar.gz":     plain.URL,
	})
	good := sha256Hex(archive)
	lock := "[fake-tool]\nversion = 1.2.3\n" +
		"url = " + url + "/v{version}/{version}-{os}-{arch}.tar.gz\narchive = tar.gz\n" +
		"binary = fake-tool-{version}-{os}-{arch}/fake-tool\n" + names + sumLines(good)
	for _, tt := range []struct {
		name string
		// lock is tools/binaries.lock, and the one above when it is empty; in that one, replaced
		// takes the place of replace.
		lock, replace, replaced string
		// files are in the repository before the script runs.
		files map[string]string
		// arg is the script's argument, and fake-tool when it is empty.
		arg string
		// want is the error that the script ends with, and empty when it installs the tool.
		want string
	}{
		{
			name: "other entries, comments and spaces, over another installed version",
			lock: "  # comment\n \t\n[other-tool]\nversion = 9\nunknown = ignored here\n\n" +
				strings.Replace(lock, "version = 1.2.3\n", "version=1.2.3 \t\n", 1) +
				"\n[last-tool]\nversion = 1\n",
			files: map[string]string{"bin/fake-tool": "#!/bin/sh\necho fake-tool 1.2.2\n"},
		},
		{
			name: "the Go names for the OS and architecture, a last line without a newline, and " +
				"a download that redirects",
			lock: strings.TrimSuffix(strings.NewReplacer(names, "", good, sha256Hex(goArchive)).
				Replace(lock), "\n"),
		},
		{
			name: "a download that redirects to http", replace: "/v{version}/", replaced: "/http/",
			want: "downloading " + url + "/http/" + release + ".tar.gz failed",
		},
		{
			name: "a tampered download", replace: "/v{version}/", replaced: "/tampered/",
			want: "sha256 mismatch for " + url + "/tampered/" + release + ".tar.gz: got ",
		},
		{
			name: "a download that fails", replace: "/v{version}/", replaced: "/missing/",
			want: "downloading " + url + "/missing/" + release + ".tar.gz failed",
		},
		{
			name: "a URL that is not https", replace: "https://", replaced: "http://",
			want: "/v1.2.3/" + release + ".tar.gz is not an https URL",
		},
		{
			name: "an unknown placeholder in the URL", replace: ".tar.gz\n", replaced: ".{ext}\n",
			want: "[fake-tool] url " + url + "/v1.2.3/" + release + ".{ext} has an unknown " +
				"placeholder",
		},
		{
			name: "an unknown placeholder in the binary path", replace: "/fake-tool\n",
			replaced: "/{tag}\n",
			want: "[fake-tool] binary fake-tool-" + release + "/{tag} has an unknown " +
				"placeholder",
		},
		{
			name: "a binary path the archive does not have", replace: "/fake-tool\n",
			replaced: "/tool\n", want: "extracting fake-tool-" + release + "/tool from ",
		},
		{
			name: "a binary path that names a directory", replace: "/fake-tool\n", replaced: "\n",
			want: " failed: not a regular file",
		},
		{
			name:  "a bin/fake-tool that is a directory",
			files: map[string]string{"bin/fake-tool/README": ""},
			want:  "bin/fake-tool exists and is not a regular file",
		},
		{name: "no lock", lock: "none", want: "tools/binaries.lock is missing or not readable"},
		{
			name: "an unknown name", arg: "other-tool",
			want: "tools/binaries.lock has no [other-tool] entry",
		},
		{
			name: "a name that is a path", arg: "../fake-tool",
			want: `"../fake-tool" is not a tool name`,
		},
		{
			name: "an entry without a version", replace: "version = 1.2.3\n",
			want: "[fake-tool] has no version",
		},
		{
			name: "no sha256 for a platform", replace: "sha256.linux/arm64 = ",
			replaced: "# ", want: "[fake-tool] has no sha256.linux/arm64",
		},
		{
			name: "a sha256 that is not 64 lowercase hex digits", replace: good,
			replaced: strings.ToUpper(good), want: "is not 64 lowercase hex digits",
		},
		{
			name: "an archive type the script does not unpack", replace: "= tar.gz",
			replaced: "= zip", want: "[fake-tool] archive zip is not supported; want tar.gz",
		},
		{
			name: "an unknown key", replace: "archive = tar.gz\n",
			replaced: "sha256.windows/amd64 = 1\n",
			want:     "tools/binaries.lock:4: unknown key sha256.windows/amd64 in [fake-tool]",
		},
		{
			name: "a key set twice", replace: "archive = tar.gz\n", replaced: "version = 1.2.4\n",
			want: "tools/binaries.lock:4: version is set twice in [fake-tool]",
		},
		{
			name: "an entry named twice", replace: "archive = tar.gz\n", replaced: "[fake-tool]\n",
			want: "tools/binaries.lock:4: [fake-tool] appears twice",
		},
		{
			name: "a key outside an entry", replace: "[fake-tool]\n",
			want: "tools/binaries.lock:1: version = 1.2.3 is outside an entry",
		},
		{
			name: "a line that is not an entry or a key", replace: "archive = tar.gz\n",
			replaced: "not a key\n", want: "tools/binaries.lock:4: want [name] or key = value",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root, tmp, arg := t.TempDir(), t.TempDir(), tt.arg
			linkScripts(t, root, "fetch-tool.sh")
			if arg == "" {
				arg = "fake-tool"
			}
			switch tt.lock {
			case "none":
			case "":
				writeFiles(t, root, map[string]string{
					"tools/binaries.lock": strings.Replace(lock, tt.replace, tt.replaced, 1),
				})
			default:
				writeFiles(t, root, map[string]string{"tools/binaries.lock": tt.lock})
			}
			writeFiles(t, root, tt.files)

			result := runLinked(t, root, environ(settings, map[string]string{"TMPDIR": tmp}),
				"fetch-tool.sh", arg)

			if left, err := os.ReadDir(tmp); err != nil || len(left) > 0 {
				t.Errorf("fetch-tool.sh left %v in TMPDIR (%v)", left, err)
			}
			installed := filepath.Join(root, "bin", "fake-tool")
			if tt.want != "" {
				result.check(t, 2, "fetch-tool: ", tt.want)
				if info, err := os.Stat(installed); err == nil && info.Mode().IsRegular() ||
					result.stdout != "" {
					t.Errorf("installed a binary, or printed %q on stdout", result.stdout)
				}
				return
			}
			result.check(t, 0, "fetch-tool: installed fake-tool 1.2.3 for "+runtime.GOOS+"/"+
				runtime.GOARCH+" as bin/fake-tool\n")
			if result.stdout != installed+"\n" {
				t.Errorf("stdout = %q, want %q", result.stdout, installed+"\n")
			}
			if got := readFile(t, installed); got != content {
				t.Errorf("bin/fake-tool holds %q, want %q", got, content)
			}
			info, err := os.Stat(installed)
			if err != nil || info.Mode().Perm()&0o111 != 0o111 {
				t.Errorf("bin/fake-tool is not executable: %v (%v)", info, err)
			}
			if entries, err := fs.Glob(os.DirFS(root), "bin/*"); err != nil || len(entries) != 1 {
				t.Errorf("bin/ holds %v (%v), want only the installed binary", entries, err)
			}
		})
	}
	t.Run("no name", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		linkScripts(t, root, "fetch-tool.sh")
		runLinked(t, root, nil, "fetch-tool.sh").check(t, 2, "usage: fetch-tool.sh <name>\n")
	})
}
