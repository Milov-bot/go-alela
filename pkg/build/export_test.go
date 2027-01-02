package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStaticExportProject(t *testing.T) {
	root := t.TempDir()
	writeComponentFixtures(t, root, map[string]string{
		"go.mod":                             "module example.test/static\n\ngo 1.27.4\n",
		"alela/routes/www/+layout.alela":     `<!doctype html><html><head><link rel="stylesheet" href="/static/style.css"></head><body><slot/></body></html>`,
		"alela/routes/www/+page.alela":       `<main><a href="/about?x=1#hi">About</a><script>const text = '<a href="/never">';</script></main>`,
		"alela/routes/www/about/+page.alela": `<h1>About</h1><a href="/">Home</a>`,
		"alela/static/www/style.css":         "body{color:red}",
	})
	out := filepath.Join(t.TempDir(), "dist")
	if err := Export(t.Context(), root, out, "/demo/"); err != nil {
		t.Fatal(err)
	}
	for file, contains := range map[string]string{"index.html": `href="/demo/about?x=1#hi"`, "about/index.html": `href="/demo/"`, "static/style.css": "body{color:red}"} {
		data, err := os.ReadFile(filepath.Join(out, file))
		if err != nil || !strings.Contains(string(data), contains) {
			t.Fatalf("%s %s %v", file, data, err)
		}
	}
	html, _ := os.ReadFile(filepath.Join(out, "index.html"))
	if !strings.Contains(string(html), `href="/demo/static/style.css"`) || !strings.Contains(string(html), `href="/never"`) {
		t.Fatal(string(html))
	}
	if _, err := os.Stat(filepath.Join(root, "alela", "zz_output")); !os.IsNotExist(err) {
		t.Fatal("export modified project")
	}
	if err := Export(t.Context(), root, out, "/demo/"); err == nil {
		t.Fatal("existing output accepted")
	}
}
func TestStaticExportRefusesRuntimeRoutes(t *testing.T) {
	for _, file := range []string{"routes/[slug]/+page.alela", "routes/+load.go", "routes/+get.go", "server/middleware.go"} {
		t.Run(file, func(t *testing.T) {
			root := t.TempDir()
			writeComponentFixtures(t, root, map[string]string{"routes/+page.alela": "<p>Static</p>", file: "<p>Unsupported</p>"})
			out := filepath.Join(t.TempDir(), "dist")
			if err := Export(t.Context(), root, out, "/"); err == nil {
				t.Fatal("runtime route accepted")
			}
			if _, err := os.Stat(out); !os.IsNotExist(err) {
				t.Fatal("failed export published files")
			}
		})
	}
}
func TestRebaseStaticHTML(t *testing.T) {
	source := `<!-- <a href="/keep"> --> <a href='/a?x=1&amp;y=2'>A</a><img src="/static/b.png"><a href="//example.test/x">External</a><script>const s = '<a href="/ignore">';</script><style>.x{background:url('/keep')}</style><a href=/#top>Top</a>`
	got, err := rebaseStaticHTML(source, "/project/")
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{`<!-- <a href="/keep"> -->`, `href='/project/a?x=1&amp;y=2'`, `src="/project/static/b.png"`, `href="//example.test/x"`, `href="/ignore"`, `url('/keep')`, `href=/project/#top`} {
		if !strings.Contains(got, part) {
			t.Fatalf("%q missing from %s", part, got)
		}
	}
	if _, err := rebaseStaticHTML(`<script src="/_alela/live.js"></script>`, "/project/"); err == nil {
		t.Fatal("live script accepted")
	}
}
