package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/imranbru99/bangla-meeting-notes-app-source-code/internal/platform"
	"github.com/imranbru99/bangla-meeting-notes-app-source-code/web"
)

var argument = regexp.MustCompile(`%\[\d\]s`)

var verb = regexp.MustCompile(`%[0-9]*[sdvq]`)

// sentence turns an expression into the key of the dictionary: "Done: "+title becomes "Done: %s".
func sentence(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			s, _ := strconv.Unquote(x.Value)
			return s, true
		}
	case *ast.BinaryExpr:
		l, a := sentence(x.X)
		r, b := sentence(x.Y)
		return l + r, a || b
	case *ast.CallExpr:
		if f, ok := x.Fun.(*ast.SelectorExpr); ok && f.Sel.Name == "Sprintf" {
			s, ok := sentence(x.Args[0])
			return verb.ReplaceAllString(s, "%s"), ok
		}
	}
	return "%s", false
}

// sources collects every text that the interface shows, from templates, code and the product description.
func sources(t *testing.T) map[string]string {
	out := map[string]string{}
	add := func(k, where string) {
		if strings.ContainsAny(k, "abcdefghijklmnopqrstuvwxyz") && k != "%s" {
			out[k] = where
		}
	}
	call := regexp.MustCompile(`(?:\{\{|\(|\s)(t|tn)\s((?:\([^()]*\)|[^\s"()}]+)\s)?"((?:[^"\\]|\\.)*)"(?:\s"((?:[^"\\]|\\.)*)")?`)
	_ = fs.WalkDir(web.FS, "templates", func(p string, d fs.DirEntry, _ error) error {
		if d.IsDir() {
			return nil
		}
		b, err := fs.ReadFile(web.FS, p)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			if m[1] == "t" && m[2] != "" {
				continue
			}
			add(m[3], p)
			if m[1] == "tn" {
				add(m[4], p)
			}
		}
		return nil
	})
	// position of the text in the arguments of these calls
	at := map[string]int{"UserError": 0, "Go": 1, "Fail": 1, "Notify": 1}
	files, _ := filepath.Glob("*.go")
	more, _ := filepath.Glob("../platform/*.go")
	for _, f := range append(files, more...) {
		if strings.HasSuffix(f, "_test.go") || strings.HasSuffix(f, "seed.go") {
			continue
		}
		tree, err := parser.ParseFile(token.NewFileSet(), f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		take := func(e ast.Expr) {
			if s, ok := sentence(e); ok {
				add(s, f)
			}
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				name := ""
				if s, ok := x.Fun.(*ast.SelectorExpr); ok {
					name = s.Sel.Name
				} else if i, ok := x.Fun.(*ast.Ident); ok {
					name = i.Name
				}
				i, known := at[name]
				if name == "T" {
					i, known = 0, true
					if s, ok := x.Fun.(*ast.SelectorExpr); ok {
						if d, ok := s.X.(*ast.SelectorExpr); ok && d.Sel.Name == "Dict" {
							i = 1
						}
					}
				}
				if known && len(x.Args) > i {
					take(x.Args[i])
				}
			case *ast.KeyValueExpr:
				if k, ok := x.Key.(*ast.BasicLit); ok && slices.Contains([]string{`"Title"`, `"Text"`, `"Problem"`}, k.Value) {
					take(x.Value)
				}
			case *ast.ReturnStmt: // messages of the minutes actions
				if strings.HasSuffix(f, "minutes.go") && len(x.Results) == 2 {
					take(x.Results[0])
				}
			}
			return true
		})
	}
	b := Brand
	add(b.Name, "brand")
	add(b.Tagline, "brand")
	add(b.Description, "brand")
	add(b.DocsIntro, "brand")
	for _, f := range b.Features {
		add(f.Title, "brand")
		add(f.Text, "brand")
	}
	for _, q := range slices.Concat(b.FAQ, b.RoleInfo, b.Privacy) {
		add(q.Q, "brand")
		add(q.A, "brand")
	}
	for _, p := range b.Plans {
		for _, x := range append([]string{p.Name, p.Blurb}, p.Perks...) {
			add(x, "brand")
		}
	}
	for _, n := range b.Nav {
		add(n.Label, "brand")
	}
	for _, x := range b.About {
		add(x, "brand")
	}
	for _, x := range []string{b.Post.Title, b.Post.Summary, b.Post.Body} {
		add(x, "brand")
	}
	for _, x := range b.Metrics {
		add(x, "brand")
	}
	for _, x := range b.Roles {
		add(x, "brand")
	}
	for _, r := range (&service{}).modules() {
		for _, x := range []string{r.Title, r.Desc, "New " + r.Singular, "Edit " + r.Singular} {
			add(x, "modules")
		}
		for _, f := range r.Fields {
			add(f.Label, "modules")
			add(f.Help, "modules")
		}
	}
	// words that are stored and shown with "title"
	for _, w := range strings.Split("Open,Doing,Done,Dropped,Planned,Live,Cancelled,Approved,Draft,Present,Late,Absent,Weekly,Fortnightly,Monthly,High,Normal,Low,Decision,Question,Action,Note,never,just now,%s min ago,in %s min,%s h ago,in %s h,%s d ago,in %s d,Pending,Paid,Void,Active,Suspended,Closed,Answered,Admin,Support,User,Reading,Failed,Sent,Queued,Configured,Running,Text,Yes,No,Maybe", ",") {
		add(w, "stored words")
	}
	add("Your tasks: %s late, %s due soon", "look.go")
	return out
}

func TestDictionary(t *testing.T) {
	b, err := fs.ReadFile(web.FS, "i18n/bn.json")
	if err != nil {
		t.Fatal(err)
	}
	d, err := platform.ParseDict(b)
	if err != nil {
		t.Fatal(err)
	}
	words, missing := d.Keys(), []string{}
	for k, where := range sources(t) {
		if words[k] == "" {
			missing = append(missing, where+"\t"+k)
		}
	}
	slices.Sort(missing)
	if f := os.Getenv("MISSING"); f != "" {
		_ = os.WriteFile(f, []byte(strings.Join(missing, "\x00")), 0o600)
	}
	if len(missing) > 0 {
		t.Errorf("%d texts have no Bangla:\n%s", len(missing), strings.Join(missing[:min(20, len(missing))], "\n"))
	}
	for k, v := range words {
		if strings.Count(k, "%s") != strings.Count(v, "%s")+strings.Count(v, "%[") {
			t.Errorf("different number of values: %q, %q", k, v)
		}
		if strings.ContainsAny(argument.ReplaceAllString(v, ""), "0123456789") && !strings.ContainsAny(k, "0123456789") {
			t.Errorf("a number is only in the Bangla text: %q", v)
		}
	}
}
