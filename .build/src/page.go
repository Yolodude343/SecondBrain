package main

import (
	"embed"
	"io/fs"
	"net/http"
)

// page.html is the shell. The screen code lives in web\, split by job.
//
//go:embed page.html web/*
var files embed.FS

func (a *app) handlePage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	b, err := files.ReadFile("page.html")
	if err != nil {
		http.Error(w, "the page is missing from this build", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

func uiHandler() http.Handler {
	sub, err := fs.Sub(files, "web")
	if err != nil {
		panic(err)
	}
	return http.StripPrefix("/ui/", http.FileServer(http.FS(sub)))
}
