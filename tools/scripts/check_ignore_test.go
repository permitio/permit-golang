package scripts

import (
	"strings"
	"testing"
)

func TestCheckIgnore(t *testing.T) {
	t.Parallel()
	gitignore := readFile(t, repositoryFile(".gitignore"))
	// without returns the repository's .gitignore without the line pattern.
	without := func(pattern string) string {
		before, after, found := strings.Cut(gitignore, "\n"+pattern+"\n")
		if !found {
			t.Fatalf(".gitignore has no line %q", pattern)
		}
		return before + "\n" + after
	}
	const checked = "check-ignore: checked 17 ignored and 3 committable paths\n"
	for _, tt := range []struct {
		name string
		// gitignore is the content of .gitignore at the root, which noGitignore leaves out.
		gitignore    string
		noGitignore  bool
		noRepository bool
		// stubGit, when it is not empty, is a program that the script finds as git on PATH.
		stubGit string
		args    []string
		exit    int
		want    []string
	}{
		{name: "the repository's .gitignore", gitignore: gitignore, want: []string{checked}},
		{
			name:      "a pattern that only the global excludes file has",
			gitignore: without("*.pem"), exit: 1,
			want: []string{
				"check-ignore: git does not ignore a.pem; add a pattern for it to .gitignore\n",
				"check-ignore: git does not ignore sub/b.pem;", checked,
			},
		},
		{
			name:      "patterns that ignore too much",
			gitignore: without("!.env.example") + "bin/\n", exit: 1,
			want: []string{
				"check-ignore: git ignores .env.example because of .gitignore:",
				":.env*; it must stay committable\n",
				"check-ignore: git ignores sub/.env.example because of .gitignore:",
				"check-ignore: git ignores sub/bin/tool because of .gitignore:",
			},
		},
		{
			name: "an empty .gitignore", exit: 1,
			want: []string{"check-ignore: git does not ignore .env;"},
		},
		{
			name: "no .gitignore", noGitignore: true, exit: 2,
			want: []string{"check-ignore: the repository root has no .gitignore\n"},
		},
		{
			name: "not a git repository", gitignore: gitignore, noRepository: true, exit: 2,
			want: []string{"check-ignore: git check-ignore failed with exit code 128\n"},
		},
		{
			name:      "a git check-ignore that answers for fewer paths than it was given",
			gitignore: gitignore, exit: 2,
			stubGit: "#!/bin/sh\ncat >/dev/null\nprintf '.gitignore:1:.env\\t.env\\n'\n",
			want:    []string{"check-ignore: git check-ignore answered for 1 of 20 paths\n"},
		},
		{
			name: "arguments", gitignore: gitignore, args: []string{".env"}, exit: 2,
			want: []string{"check-ignore: usage: check-ignore.sh (it takes no arguments)\n"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			linkScripts(t, root, "check-ignore.sh")
			if !tt.noGitignore {
				writeFiles(t, root, map[string]string{".gitignore": tt.gitignore})
			}
			if !tt.noRepository {
				gitInit(t, root)
				// git tracks .env, which must not hide that .gitignore has no pattern for it.
				writeFiles(t, root, map[string]string{".env": "x\n"})
				runGit(t, root, "add", "--force", ".env")
			}
			home := t.TempDir()
			writeFiles(t, home, map[string]string{
				"excludes":  "*.pem\n",
				"gitconfig": "[core]\n\texcludesFile = " + home + "/excludes\n",
			})
			env := append(gitEnv(root), "GIT_CONFIG_GLOBAL="+home+"/gitconfig")
			if tt.stubGit != "" {
				bin := t.TempDir()
				writeExecutable(t, bin, "git", tt.stubGit)
				env = append(env, "PATH="+pathWith(bin))
			}

			result := runLinked(t, root, env, "check-ignore.sh", tt.args...)

			result.check(t, tt.exit, tt.want...)
		})
	}
}
