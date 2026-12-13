package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/tsingchan/skilldock/internal/watch"
)

func runWeb(controller *watch.Controller, interval time.Duration, port int, open bool, assets fs.FS) error {
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return err
	}
	defer listener.Close()
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return err
	}
	token := hex.EncodeToString(secret[:])
	origin := "http://" + listener.Addr().String()
	go controller.RunArchiveCleanup()
	controller.StartLaunchCheck()
	done := make(chan struct{})
	defer close(done)
	go func() {
		tick, stop := checkTicker(interval)
		defer stop()
		for {
			select {
			case <-tick:
				controller.StartScheduledCheck()
			case <-done:
				return
			}
		}
	}()
	fmt.Printf("SkillDock %s  %s\nCtrl+C to exit.\n", version, origin)
	if open {
		if err := openBrowser(origin); err != nil {
			log.Printf("Open %s (%v).", origin, err)
		}
	}
	server := &http.Server{Handler: webRoutes(controller, assets, origin, token), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 6 * time.Minute, IdleTimeout: 45 * time.Second}
	if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func openBrowser(url string) error {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		return exec.Command("open", url).Start()
	default:
		return exec.Command("xdg-open", url).Start()
	}
}

func webRoutes(controller *watch.Controller, assets fs.FS, origin, token string) http.Handler {
	mux := http.NewServeMux()
	page, _ := fs.ReadFile(assets, "index.html")
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, strings.Replace(string(page), "SKILLDOCK_WEB_TOKEN", token, 1))
	})
	mux.Handle("GET /assets/", http.FileServerFS(assets))
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, controller.Snapshot())
	})
	mux.HandleFunc("GET /api/history", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, controller.History())
	})
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, AppInfo{Version: version, Platform: runtime.GOOS})
	})
	mux.HandleFunc("POST /api/check", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, controller.StartCheck())
	})
	mux.HandleFunc("GET /api/diff", func(w http.ResponseWriter, r *http.Request) {
		result, err := controller.Preview(r.Context(), r.URL.Query().Get("id"))
		if err != nil {
			writeJSON(w, 422, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, result)
	})
	mux.HandleFunc("GET /api/latest", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, controller.Latest(r.URL.Query().Get("id")))
	})
	mux.HandleFunc("POST /api/repair/{action}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID, Token string
			Undo      bool
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req) != nil {
			writeJSON(w, 400, map[string]string{"error": "无效请求。"})
			return
		}
		switch r.PathValue("action") {
		case "preview":
			p, err := controller.PreviewRepair(req.ID, req.Undo)
			if err != nil {
				writeJSON(w, 422, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, 200, p)
		case "confirm":
			writeJSON(w, 200, controller.ConfirmRepair(req.ID, req.Token, req.Undo))
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /api/removed", func(w http.ResponseWriter, r *http.Request) {
		items, err := controller.RemovedSkills()
		if err != nil {
			writeJSON(w, 422, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, items)
	})
	mux.HandleFunc("POST /api/removal/{action}", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID, Token, Retention string
			IDs                  []string
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req) != nil {
			writeJSON(w, 400, map[string]string{"error": "请求无效。"})
			return
		}
		var result any
		var err error
		switch r.PathValue("action") {
		case "preview":
			result, err = controller.PreviewRemoval(req.ID)
		case "permanent-preview":
			result, err = controller.PreparePermanentRemoval(req.ID, req.Token)
		case "confirm":
			err = controller.ConfirmRemoval(req.ID, req.Token, req.Retention)
		case "keep":
			err = controller.KeepRemoved(req.ID)
		case "restore":
			err = controller.RestoreRemoved(req.ID)
		case "purge-preview":
			result, err = controller.PreviewPurge(req.IDs)
		case "purge-confirm":
			err = controller.ConfirmPurge(req.Token)
		default:
			http.NotFound(w, r)
			return
		}
		if err != nil {
			writeJSON(w, 422, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, result)
	})
	mux.HandleFunc("POST /api/update", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID        string   `json:"id"`
			Protected []string `json:"protected"`
			UpdateKey string   `json:"updateKey"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request) != nil {
			writeJSON(w, 400, map[string]string{"error": "无效的更新请求。"})
			return
		}
		writeJSON(w, 200, controller.UpdateConfirmed(request.ID, request.Protected, request.UpdateKey))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if "http://"+r.Host != origin ||
			strings.HasPrefix(r.URL.Path, "/api/") && r.Header.Get("X-SkillDock") != token ||
			r.Method == "POST" && r.Header.Get("Origin") != origin {
			http.Error(w, "invalid request origin or token", 403)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, response any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(response)
}
