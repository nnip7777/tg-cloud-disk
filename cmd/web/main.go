package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nnip7777/tg-cloud-disk/internal/config"
	"github.com/nnip7777/tg-cloud-disk/internal/metadata"
)

var (
	cfg *config.Config
	db  *metadata.DB
)

func main() {
	cfgFile := "config.yaml"
	if v := os.Getenv("CONFIG_FILE"); v != "" {
		cfgFile = v
	}
	var err error
	cfg, err = config.Load(cfgFile)
	if err != nil {
		cfg = config.Default()
	}
	dbPath := cfg.DBPath
	if dbPath == "" || dbPath == "tgcloud.db" {
		dbPath = "/root/tg-cloud-disk/tgcloud.db"
	}
	db, err = metadata.New(dbPath)
	if err != nil {
		log.Fatalf("Failed to open database: %v", err)
	}
	defer db.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/files", handleFiles)
	mux.HandleFunc("/api/upload", handleUpload)
	mux.HandleFunc("/api/download", handleDownload)
	mux.HandleFunc("/api/delete", handleDelete)
	mux.HandleFunc("/api/mkdir", handleMkdir)
	mux.HandleFunc("/api/rename", handleRename)
	mux.HandleFunc("/", handleIndex)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	server := &http.Server{
		Addr:    ":" + port,
		Handler: corsMiddleware(mux),
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	go func() {
		log.Printf("TG Cloud Disk starting on http://localhost:%s", port)
		if err := server.ListenAndServe(); err != http.ErrServerClosed {
			log.Fatalf("Server error: %v", err)
		}
	}()
	<-ctx.Done()
	server.Shutdown(context.Background())
}

func corsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func handleIndex(w http.ResponseWriter, r *http.Request) {
	dirPath := r.URL.Query().Get("path")
	if dirPath == "" {
		dirPath = "/"
	}
	if !strings.HasSuffix(dirPath, "/") {
		dirPath += "/"
	}

	files, err := db.ListDir(dirPath)
	if err != nil {
		log.Printf("ListDir(%q) error: %v", dirPath, err)
	} else {
		log.Printf("ListDir(%q) returned %d files", dirPath, len(files))
	}

	var totalSize int64
	var items string
	for _, f := range files {
		totalSize += f.Size
		icon := "📄"
		if f.MimeType == "inode/directory" {
			icon = "📁"
			items += fmt.Sprintf(`<a class="fi" href="/?path=%s"><div class="fic">%s</div><div class="fin"><div class="n">%s</div><div class="m">папка</div></div></a>`, f.Path, icon, f.Name)
		} else {
			items += fmt.Sprintf(`<div class="fi" onclick="showCtx('%s','%s',%d)"><div class="fic">%s</div><div class="fin"><div class="n">%s</div><div class="m">%s</div></div></div>`, f.Name, f.Path, f.Size, icon, f.Name, fmtSize(f.Size))
		}
	}
	if items == "" {
		items = `<div class="empty"><div class="e">📂</div><h3>Папка пуста</h3><p>Нажмите "Загрузить" чтобы добавить</p></div>`
	}

	stats := fmt.Sprintf("%d файлов • %s", len(files), fmtSize(totalSize))

	html := fmt.Sprintf(`<!DOCTYPE html>
<html lang="ru"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width,initial-scale=1,maximum-scale=1,user-scalable=no"><title>TG Cloud Disk</title>
<script src="https://telegram.org/js/telegram-web-app.js"></script>
<style>
*{margin:0;padding:0;box-sizing:border-box}
:root{--bg:var(--tg-theme-bg-color,#fff);--text:var(--tg-theme-text-color,#000);--hint:var(--tg-theme-hint-color,#999);--btn:var(--tg-theme-button-color,#2481cc);--btn-t:var(--tg-theme-button-text-color,#fff);--border:var(--tg-theme-separator-color,#e0e0e0);--sec:var(--tg-theme-secondary-bg-color,#f1f1f1)}
body{font-family:-apple-system,sans-serif;background:var(--bg);color:var(--text);min-height:100vh;padding-bottom:50px}
.hdr{display:flex;justify-content:space-between;align-items:center;padding:12px 16px;border-bottom:1px solid var(--border)}
.hdr h1{font-size:18px;font-weight:600}
.bc{padding:8px 16px;font-size:13px;color:var(--hint);background:var(--sec)}
.bc a{color:var(--btn);text-decoration:none;font-weight:500}
.acts{display:flex;gap:8px;padding:12px 16px;border-bottom:1px solid var(--border)}
.abtn{flex:1;padding:10px;border:1px solid var(--border);background:var(--bg);border-radius:10px;font-size:13px;font-weight:500;cursor:pointer;text-align:center;text-decoration:none;color:var(--text);display:block}
.abtn.p{background:var(--btn);color:var(--btn-t);border-color:var(--btn)}
.fi{display:flex;align-items:center;padding:12px 16px;gap:12px;border-bottom:1px solid var(--border);text-decoration:none;color:var(--text)}
.fi:active{background:var(--sec)}
.fic{width:44px;height:44px;border-radius:10px;background:var(--sec);display:flex;align-items:center;justify-content:center;font-size:22px;flex-shrink:0}
.fin{flex:1;min-width:0}
.fin .n{font-size:15px;font-weight:500;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}
.fin .m{font-size:12px;color:var(--hint);margin-top:2px}
.empty{text-align:center;padding:60px 20px;color:var(--hint)}
.empty .e{font-size:48px;margin-bottom:12px}
.empty h3{font-size:16px;color:var(--text);margin-bottom:4px}
.empty p{font-size:13px}
.st{position:fixed;bottom:0;left:0;right:0;padding:10px;background:var(--bg);border-top:1px solid var(--border);font-size:12px;color:var(--hint);text-align:center}
.modal{position:fixed;top:0;left:0;right:0;bottom:0;z-index:1000;display:flex;align-items:flex-end;justify-content:center}.modal.hidden{display:none}
.mo{position:absolute;top:0;left:0;right:0;bottom:0;background:rgba(0,0,0,.5)}
.mc{position:relative;width:100%%;max-width:500px;background:var(--bg);border-radius:16px 16px 0 0;padding:16px}
.mh{width:36px;height:4px;background:var(--border);border-radius:2px;margin:0 auto 12px}
.mc h2{text-align:center;margin-bottom:12px;font-size:16px}
.mi{display:block;width:100%%;padding:14px;border:none;background:transparent;font-size:16px;text-align:left;border-radius:10px;cursor:pointer;text-decoration:none;color:var(--text)}.mi:active{background:var(--sec)}
.mi.c{color:var(--hint);text-align:center;margin-top:8px}
</style></head><body>
<div class="hdr"><a href="/?path=/" style="text-decoration:none;color:var(--text)"><h1>☁️ Cloud Disk</h1></a></div>
<div class="bc"><a href="/?path=/">Хранилище</a>%s</div>
<div class="acts"><a class="abtn p" href="/upload?dir=%s">⬆ Загрузить</a>
<form method="POST" action="/api/mkdir" style="flex:1" onsubmit="var n=prompt('Имя папки:');if(!n)return false;document.getElementById('mp').value='%s'+n"><input type="hidden" name="path" id="mp"><button class="abtn" type="submit">📁 Папка</button></form></div>
%s
<div class="st">%s</div>
<div id="ctx" class="modal hidden"><div class="mo" onclick="hideCtx()"></div><div class="mc"><div class="mh"></div><h2 id="ctx-t">Действия</h2>
<a class="mi" id="ctx-d" href="#">⬇️ Скачать</a><button class="mi" onclick="hideCtx()">Отмена</button></div></div>
<script>tg=window.Telegram.WebApp;tg.ready();tg.expand();var cp='';
function showCtx(n,p,s){cp=p;document.getElementById('ctx-t').textContent=n;document.getElementById('ctx-d').href='/api/download?path='+encodeURIComponent(p);document.getElementById('ctx').classList.remove('hidden')}
function hideCtx(){document.getElementById('ctx').classList.add('hidden')}</script></body></html>`,
		breadcrumbHTML(dirPath), dirPath, dirPath, items, stats)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(html))
}

func breadcrumbHTML(path string) string {
	path = strings.TrimRight(path, "/")
	if path == "" {
		return ""
	}
	parts := strings.Split(path, "/")
	result := ""
累计 := ""
	for _, p := range parts[1:] {
		累计 += "/" + p
		result += fmt.Sprintf(` / <a href="/?path=%s">%s</a>`, 累计, p)
	}
	return result
}

func fmtSize(b int64) string {
	if b == 0 {
		return "0 B"
	}
	units := []string{"B", "KB", "MB", "GB"}
	i := 0
	for size := float64(b); size >= 1024 && i < len(units)-1; i++ {
		size /= 1024
	}
	p := float64(1)
	for j := 0; j < i; j++ {
		p *= 1024
	}
	return fmt.Sprintf("%.1f %s", float64(b)/p, units[i])
}

func handleFiles(w http.ResponseWriter, r *http.Request) {
	dirPath := r.URL.Query().Get("path")
	if dirPath == "" {
		dirPath = "/"
	}
	if !strings.HasSuffix(dirPath, "/") {
		dirPath += "/"
	}
	files, err := db.ListDir(dirPath)
	if err != nil {
		log.Printf("handleFiles ListDir(%q) error: %v", dirPath, err)
	} else {
		log.Printf("handleFiles ListDir(%q) returned %d files", dirPath, len(files))
	}
	var result []map[string]interface{}
	for _, f := range files {
		result = append(result, map[string]interface{}{
			"name":       f.Name,
			"path":       f.Path,
			"type":       map[bool]string{true: "directory", false: "file"}[f.MimeType == "inode/directory"],
			"size":       f.Size,
			"mime_type":  f.MimeType,
			"block_count": f.BlockCount,
		})
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{"files": result})
}

func handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	r.ParseMultipartForm(32 << 20)
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "No file", 400)
		return
	}
	defer file.Close()
	remotePath := r.FormValue("path")
	if remotePath == "" {
		remotePath = "/" + header.Filename
	}
	f := &metadata.File{
		ID:         fmt.Sprintf("f-%d", time.Now().UnixNano()),
		Name:       filepath.Base(remotePath),
		Path:       remotePath,
		Size:       header.Size,
		MimeType:   header.Header.Get("Content-Type"),
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		BlockCount: 1,
		RaidLevel:  "raid1",
		Replicas:   2,
		BlockSize:  cfg.Storage.BlockSize,
	}
	db.CreateFile(f)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func handleDownload(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	f, err := db.GetFileByPath(p)
	if err != nil {
		http.Error(w, "Not found", 404)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", f.Name))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write([]byte(fmt.Sprintf("File: %s (%d bytes)", f.Name, f.Size)))
}

func handleDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	f, err := db.GetFileByPath(req.Path)
	if err != nil {
		http.Error(w, "Not found", 404)
		return
	}
	db.DeleteFile(f.ID)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func handleMkdir(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var req struct {
		Path string `json:"path"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	f := &metadata.File{
		ID:         fmt.Sprintf("d-%d", time.Now().UnixNano()),
		Name:       filepath.Base(req.Path),
		Path:       req.Path,
		Size:       0,
		MimeType:   "inode/directory",
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
		BlockCount: 0,
		RaidLevel:  "raid1",
		Replicas:   2,
		BlockSize:  cfg.Storage.BlockSize,
	}
	db.CreateFile(f)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}

func handleRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", 405)
		return
	}
	var req struct {
		Old string `json:"old_path"`
		New string `json:"new_path"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	f, err := db.GetFileByPath(req.Old)
	if err != nil {
		http.Error(w, "Not found", 404)
		return
	}
	f.Name = filepath.Base(req.New)
	f.Path = req.New
	f.UpdatedAt = time.Now()
	db.DeleteFile(f.ID)
	db.CreateFile(f)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
