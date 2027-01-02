package build

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/LukasLow/go-alela/pkg/routes"
)

var exportSegment = regexp.MustCompile(`^[A-Za-z0-9._~-]+$`)

type exportPage struct {
	path, file string
	status     int
}

func exportBase(base string) (string, error) {
	if base == "" || base == "/" {
		return "/", nil
	}
	if !strings.HasPrefix(base, "/") || strings.HasPrefix(base, "//") {
		return "", fmt.Errorf("base must be a root-relative directory path")
	}
	for _, p := range strings.Split(strings.Trim(base, "/"), "/") {
		if p == "." || p == ".." || !exportSegment.MatchString(p) {
			return "", fmt.Errorf("invalid export base segment %q", p)
		}
	}
	return "/" + strings.Trim(base, "/") + "/", nil
}

// Export prerenders one trusted, single-site application into a new directory.
// It uses the actual Alela generator but never starts the application's main
// or a network listener. Server routes, loaders and request middleware are
// deliberately unsupported: no account/session-dependent page is published.
func Export(ctx context.Context, root, output, base string) error {
	var err error
	if output == "" {
		return fmt.Errorf("export requires -o NEW_DIR")
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return err
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(output); err == nil {
		return fmt.Errorf("export output already exists: %s", output)
	} else if !os.IsNotExist(err) {
		return err
	}
	base, err = exportBase(base)
	if err != nil {
		return err
	}
	// Never place export output inside the authored route tree.
	for _, name := range []string{"alela", "routes", "sites", "components", "static", "server", "wasm", "pkg", "internal"} {
		rel, e := filepath.Rel(filepath.Join(root, name), output)
		if e == nil && (rel == "." || (!strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != "..")) {
			return fmt.Errorf("export output must be outside application inputs")
		}
	}
	work, err := os.MkdirTemp("", "alela-export-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	stage := filepath.Join(work, "dist")
	if err = os.Mkdir(stage, 0755); err != nil {
		return err
	}
	project := false
	if info, e := os.Lstat(filepath.Join(root, "alela", "routes")); e == nil {
		if !info.IsDir() {
			return fmt.Errorf("alela/routes must be a directory")
		}
		project = true
	} else if !os.IsNotExist(e) {
		return e
	}
	compile := func(source string, ids []string) error {
		sites, e := routes.Scan(source)
		if e != nil {
			return e
		}
		if len(sites) != 1 {
			return fmt.Errorf("static export requires exactly one site; export each site separately")
		}
		if len(ids) > 0 {
			sites[0].ID = ids[0]
		}
		site := sites[0]
		pages, e := staticPages(site)
		if e != nil {
			return e
		}
		if e = validateSites(sites); e != nil {
			return e
		}
		moduleDir := filepath.Join(work, "render")
		if e = os.Mkdir(moduleDir, 0755); e != nil {
			return e
		}
		runtimeDir, module, e := stageModule(ctx, root, moduleDir)
		if e != nil {
			return e
		}
		if e = writeRuntime(runtimeDir); e != nil {
			return e
		}
		g := generator{root: source, dir: filepath.Join(moduleDir, "generated", "site0"), pkg: "site0", site: site, layouts: map[string]string{}, components: map[string]string{}}
		if project {
			g.libs = newLibraries(ctx, root, site.Dir, nil)
		}
		if e = g.generate(); e != nil {
			return e
		}
		public := filepath.Join(moduleDir, "public", "site0")
		if len(g.external) > 0 {
			if !project {
				return fmt.Errorf("external modules require an alela project")
			}
			if e = externalAssets(ctx, filepath.Join(root, "alela"), filepath.Join(public, "runtime", "external"), g.external, map[string]bool{}); e != nil {
				return e
			}
		}
		if e = assets(ctx, site.Dir, public); e != nil {
			return e
		}
		router, e := routerSource(sites, []string{module + "/generated/site0"}, false)
		if e != nil {
			return e
		}
		if e = write(filepath.Join(moduleDir, "alela_generated.go"), router); e != nil {
			return e
		}
		host := "static.invalid"
		if len(site.Hosts) > 0 && site.Hosts[0] != "*" {
			host = site.Hosts[0]
		}
		var helper strings.Builder
		helper.WriteString(`package main
import("fmt";"net/http/httptest";"os";"path/filepath";"strings")
func main(){
 app:=newRouter()
 for _,page:=range []struct{url,file string;status int}{
`)
		for _, p := range pages {
			fmt.Fprintf(&helper, "{%q,%q,%d},\n", "https://"+host+p.path, p.file, p.status)
		}
		helper.WriteString(`}{
 r:=httptest.NewRequest("GET",page.url,nil);w:=httptest.NewRecorder();app.ServeHTTP(w,r)
 if w.Code!=page.status||!strings.HasPrefix(w.Header().Get("Content-Type"),"text/html"){fmt.Fprintf(os.Stderr,"render %s: expected HTML HTTP %d, received %d\n",page.url,page.status,w.Code);os.Exit(1)}
 if w.Header().Get("Set-Cookie")!=""{fmt.Fprintln(os.Stderr,"static export refuses session cookies");os.Exit(1)}
 dst:=filepath.Join(os.Args[1],page.file);if err:=os.MkdirAll(filepath.Dir(dst),0755);err!=nil{panic(err)};if err:=os.WriteFile(dst,w.Body.Bytes(),0644);err!=nil{panic(err)}
 }
}
`)
		if e = write(filepath.Join(moduleDir, "main.go"), []byte(helper.String())); e != nil {
			return e
		}
		if e = command(ctx, moduleDir, []string{"GOWORK=off", "GOTOOLCHAIN=local"}, "run", ".", stage); e != nil {
			return e
		}
		for _, p := range pages {
			target := filepath.Join(stage, p.file)
			data, e := os.ReadFile(target)
			if e != nil {
				return e
			}
			rebased, e := rebaseStaticHTML(string(data), base)
			if e != nil {
				return fmt.Errorf("%s: %w", p.path, e)
			}
			if e = write(target, []byte(rebased)); e != nil {
				return e
			}
		}
		if e = copyExportAssets(filepath.Join(public, "static"), filepath.Join(stage, "static"), false, base); e != nil {
			return e
		}
		if e = copyExportAssets(filepath.Join(public, "runtime"), filepath.Join(stage, "_alela"), true, base); e != nil {
			return e
		}
		// Pages uses Jekyll by default for branch-based deployment; this is pure output.
		return write(filepath.Join(stage, ".nojekyll"), nil)
	}
	if project {
		err = withRouteInputs(ctx, root, func(dir, _ string, ids []string) error { return compile(dir, ids) })
	} else {
		err = compile(root, nil)
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(output), 0755); err != nil {
		return err
	}
	// Exclusive directory creation prevents clobbering even concurrent exports.
	if err = os.Mkdir(output, 0755); err != nil {
		return err
	}
	if err = os.CopyFS(output, os.DirFS(stage)); err != nil {
		return fmt.Errorf("publish export: %w (remove incomplete output before retrying)", err)
	}
	return nil
}

func staticPages(site routes.Site) ([]exportPage, error) {
	var pages []exportPage
	seen := map[string]bool{}
	for _, r := range site.Routes {
		if r.Kind == "fallback" {
			pages = append(pages, exportPage{"/_alela-static-missing", "404.html", 404})
			continue
		}
		if r.Kind != "page" || r.Method != "GET" {
			return nil, fmt.Errorf("static export does not support API/server route %s", r.Path)
		}
		path := r.Path
		if path == "/{$}" {
			path = "/"
		}
		if strings.ContainsAny(path, "{}") {
			return nil, fmt.Errorf("static export cannot enumerate dynamic route %s", r.Path)
		}
		name, e := url.PathUnescape(strings.TrimPrefix(path, "/"))
		if e != nil {
			return nil, e
		}
		if name != "" {
			for _, part := range strings.Split(name, "/") {
				if part == "." || part == ".." || !exportSegment.MatchString(part) {
					return nil, fmt.Errorf("unsupported static path %q", path)
				}
			}
		}
		if site.Config != nil && len(site.Config.Public) > 0 {
			if _, ok := site.Config.Public[path]; !ok {
				return nil, fmt.Errorf("static export refuses unlisted page %s", path)
			}
		}
		file := filepath.Join(name, "index.html")
		if seen[file] {
			return nil, fmt.Errorf("static output collision: %s", file)
		}
		seen[file] = true
		pages = append(pages, exportPage{path, file, 200})
	}
	if seen[filepath.Join("_alela-static-missing", "index.html")] {
		return nil, fmt.Errorf("reserved static fallback path")
	}
	if len(seen) == 0 {
		return nil, fmt.Errorf("no literal static pages")
	}
	// Any loader or loose Go route/server file could depend on an HTTP request.
	for _, dir := range []string{"routes", "server"} {
		if e := walk(filepath.Join(site.Dir, dir), ".go", func(file string) error {
			if !strings.HasSuffix(file, "_test.go") {
				return fmt.Errorf("static export does not support request code %s", file)
			}
			return nil
		}); e != nil {
			return nil, e
		}
	}
	return pages, nil
}
func copyExportAssets(from, to string, runtime bool, base string) error {
	return walk(from, "", func(file string) error {
		rel, e := filepath.Rel(from, file)
		if e != nil {
			return e
		}
		if runtime && rel == "live.js" {
			return nil
		}
		data, e := os.ReadFile(file)
		if e != nil {
			return e
		}
		if runtime && strings.HasSuffix(rel, ".wasm.gz") {
			f, e := os.Open(file)
			if e != nil {
				return e
			}
			defer f.Close()
			reader, e := gzip.NewReader(f)
			if e != nil {
				return e
			}
			defer reader.Close()
			data, e = io.ReadAll(reader)
			if e != nil {
				return e
			}
			rel = strings.TrimSuffix(rel, ".gz")
		}
		if runtime && rel == "wasm.js" && base != "/" {
			data = []byte(strings.ReplaceAll(string(data), "'/_alela/", "'"+base+"_alela/"))
		}
		return write(filepath.Join(to, rel), data)
	})
}
