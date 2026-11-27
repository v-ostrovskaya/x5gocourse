package docs

import (
	_ "embed"
	"net/http"

	swaggerFiles "github.com/swaggo/files/v2"
)

//go:embed swagger.json
var specification []byte

//go:embed index.html
var index []byte

func ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/swagger/doc.json", "/swagger/swagger.json":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(specification)
	case "/swagger/", "/swagger/index.html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	case "/swagger/swagger-ui.css", "/swagger/swagger-ui-bundle.js":
		http.StripPrefix("/swagger/", http.FileServer(http.FS(swaggerFiles.FS))).ServeHTTP(w, r)
	default:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"route not found","code":"NOT_FOUND"}`))
	}
}
