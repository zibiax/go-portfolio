package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// Assets are linked as /static/...?v=<hash of their contents>, so a deploy
// changes every URL whose file changed. Without it, Cloudflare (and browsers)
// keep serving the previous deploy's CSS and JS under the old URL.
var (
	assetMu       sync.Mutex
	assetVersions = map[string]string{}
	templateFuncs = template.FuncMap{"asset": assetURL}
)

func assetURL(path string) string {
	assetMu.Lock()
	defer assetMu.Unlock()
	if url, ok := assetVersions[path]; ok {
		return url
	}

	url := path
	data, err := os.ReadFile(filepath.Join(".", filepath.FromSlash(path)))
	if err != nil {
		log.Printf("asset %s: %v", path, err)
	} else {
		sum := sha256.Sum256(data)
		url = path + "?v=" + hex.EncodeToString(sum[:])[:10]
	}
	// Files under static/ ship in the image and don't change while the
	// server runs, so the first answer is kept.
	assetVersions[path] = url
	return url
}

// templates holds every page in templates/, parsed once at startup so a
// broken template stops the server instead of breaking a page for a visitor.
var templates = map[string]*template.Template{}

func loadTemplates() error {
	files, err := filepath.Glob("templates/*.html")
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no templates found in templates/")
	}
	for _, file := range files {
		name := filepath.Base(file)
		tmpl, err := template.New(name).Funcs(templateFuncs).ParseFiles(file)
		if err != nil {
			return err
		}
		templates[name] = tmpl
	}
	return nil
}

// renderTemplate executes templates/<name> with data.
func renderTemplate(w http.ResponseWriter, name string, data any) {
	tmpl, ok := templates[name]
	if !ok {
		log.Printf("template %s: not loaded", name)
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}
	if err := tmpl.Execute(w, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}
