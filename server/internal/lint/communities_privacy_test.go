package lint

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// communityPackageDirs are every package behind задача 53 ("сообщества по
// интересам"): docs/architecture/communities.md promises the catalog never
// reads personal memory for its recommendations — Find only ever takes the
// explicit topic+city a person asked for. This test enforces that promise
// at the only point it can be checked mechanically: internal/memory must
// not appear in any of these packages' imports at all, so there is no way
// for a future edit to quietly start consulting it without this failing.
var communityPackageDirs = []string{
	"internal/communities",
	"internal/agent", // community_create/_find/_report live in internal/agent/communities.go
	"internal/app",   // communityManager lives in internal/app/communities.go
}

func TestCommunitiesNeverImportMemory(t *testing.T) {
	root := moduleRoot(t)
	for _, dir := range communityPackageDirs {
		files, err := filepath.Glob(filepath.Join(root, dir, "communities*.go"))
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatalf("no communities*.go files found under %s — did the package move?", dir)
		}
		for _, path := range files {
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				t.Fatal(err)
			}
			for _, imp := range f.Imports {
				value, err := strconv.Unquote(imp.Path.Value)
				if err != nil {
					t.Fatal(err)
				}
				if value == "github.com/rauan/ziz/internal/memory" || strings.HasPrefix(value, "github.com/rauan/ziz/internal/memory/") {
					rel, _ := filepath.Rel(root, path)
					t.Fatalf("%s imports internal/memory — the communities catalog must never read personal memory for recommendations (docs/architecture/communities.md)", rel)
				}
			}
		}
	}
}
