// M Clipboard — Windows companion (LAN-only clipboard sync)
// Developed by Mohamed Ibrahim © 2026
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	Version      = "1.0.0"
	ClipPort     = 47831
	DiscPort     = 47832
	UIPort       = 47830
	Magic        = "mclip1"
	UpdateRepo   = "pcpulse-app/m-clipboard"
	MaxHistory   = 100
	MaxClipBytes = 512 * 1024
)

//go:embed icon.png
var iconPNG []byte

// ---------- config ----------

type Config struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Trusted map[string]string `json:"trusted"` // peer id -> name
	History []Clip            `json:"history"`
}

type Clip struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	From string `json:"from"` // sender device name
	TS   int64  `json:"ts"`
}

type Peer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Addr     string `json:"addr"`
	Port     int    `json:"port"`
	Trusted  bool   `json:"trusted"`
	Online   bool   `json:"online"`
	LastSeen int64  `json:"lastSeen"`
}

var (
	cfg     Config
	cfgPath string
	peers   = map[string]*Peer{}
	mu      sync.Mutex

	// suppress echo of clips we set ourselves
	lastSetText string
	lastSetAt   time.Time
)

func configDir() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if err2 := os.WriteFile(filepath.Join(dir, ".wtest"), []byte("x"), 0600); err2 == nil {
			os.Remove(filepath.Join(dir, ".wtest"))
			return dir
		}
	}
	ad := os.Getenv("APPDATA")
	d := filepath.Join(ad, "MClipboard")
	os.MkdirAll(d, 0755)
	return d
}

func loadConfig() {
	cfgPath = filepath.Join(configDir(), "mclipboard.json")
	cfg = Config{Trusted: map[string]string{}, History: []Clip{}}
	b, err := os.ReadFile(cfgPath)
	if err == nil {
		json.Unmarshal(b, &cfg)
	}
	if cfg.Trusted == nil {
		cfg.Trusted = map[string]string{}
	}
	if cfg.ID == "" {
		cfg.ID = fmt.Sprintf("pc-%d", time.Now().UnixNano())
	}
	if cfg.Name == "" {
		h, _ := os.Hostname()
		cfg.Name = h
	}
	saveConfig()
}

func saveConfig() {
	mu.Lock()
	defer mu.Unlock()
	b, _ := json.MarshalIndent(cfg, "", "  ")
	os.WriteFile(cfgPath, b, 0600)
}

func logf(format string, a ...any) {
	f, err := os.OpenFile(filepath.Join(configDir(), "mclipboard.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, time.Now().Format("2006-01-02 15:04:05 ")+format+"\n", a...)
}

// ---------- windows clipboard ----------

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	kernel32        = windows.NewLazySystemDLL("kernel32.dll")
	pOpenClipboard  = user32.NewProc("OpenClipboard")
	pCloseClipboard = user32.NewProc("CloseClipboard")
	pEmptyClipboard = user32.NewProc("EmptyClipboard")
	pGetCBData      = user32.NewProc("GetClipboardData")
	pSetCBData      = user32.NewProc("SetClipboardData")
	pGetCBSeq       = user32.NewProc("GetClipboardSequenceNumber")
	pRtlMoveMemory  = kernel32.NewProc("RtlMoveMemory")
	pCreateMutex    = kernel32.NewProc("CreateMutexW")
	pGetLastError   = kernel32.NewProc("GetLastError")
	pGlobalAlloc    = kernel32.NewProc("GlobalAlloc")
	pGlobalLock     = kernel32.NewProc("GlobalLock")
	pGlobalUnlock   = kernel32.NewProc("GlobalUnlock")
	pGlobalSize     = kernel32.NewProc("GlobalSize")
)

const cfUnicodeText = 13
const gmemMoveable = 0x0002

func clipboardSeq() uint32 {
	r, _, _ := pGetCBSeq.Call()
	return uint32(r)
}

func getClipboardText() string {
	var out string
	for i := 0; i < 5; i++ {
		r, _, _ := pOpenClipboard.Call(0)
		if r != 0 {
			break
		}
		time.Sleep(60 * time.Millisecond)
		if i == 4 {
			return ""
		}
	}
	defer pCloseClipboard.Call()
	h, _, _ := pGetCBData.Call(cfUnicodeText)
	if h == 0 {
		return ""
	}
	size, _, _ := pGlobalSize.Call(h)
	if size == 0 {
		return ""
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return ""
	}
	defer pGlobalUnlock.Call(h)
	n := int(size) / 2
	buf := make([]uint16, n)
	for i := 0; i < n; i++ {
		c := *(*uint16)(unsafe.Pointer(uintptr(p) + uintptr(2*i)))
		if c == 0 {
			buf = buf[:i]
			break
		}
		buf[i] = c
	}
	out = windows.UTF16ToString(buf)
	return out
}

func setClipboardText(s string) bool {
	var opened bool
	for i := 0; i < 5; i++ {
		r, _, _ := pOpenClipboard.Call(0)
		if r != 0 {
			opened = true
			break
		}
		time.Sleep(60 * time.Millisecond)
	}
	if !opened {
		return false
	}
	defer pCloseClipboard.Call()
	pEmptyClipboard.Call()
	u, err := windows.UTF16FromString(s)
	if err != nil {
		return false
	}
	n := len(u) * 2
	h, _, _ := pGlobalAlloc.Call(gmemMoveable, uintptr(n))
	if h == 0 {
		return false
	}
	p, _, _ := pGlobalLock.Call(h)
	if p == 0 {
		return false
	}
	pRtlMoveMemory.Call(p, uintptr(unsafe.Pointer(&u[0])), uintptr(n))
	pGlobalUnlock.Call(h)
	r, _, _ := pSetCBData.Call(cfUnicodeText, h)
	return r != 0
}

func singleInstance() bool {
	name, _ := windows.UTF16PtrFromString("Global\\MClipboardMutex")
	r, _, _ := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if r == 0 {
		return true // couldn't check; let it run
	}
	err, _, _ := pGetLastError.Call()
	return err != 183 // ERROR_ALREADY_EXISTS
}

// ---------- discovery ----------

func announceLoop() {
	addr := &net.UDPAddr{IP: net.IPv4bcast, Port: DiscPort}
	conn, err := net.DialUDP("udp4", nil, addr)
	if err != nil {
		logf("announce dial: %v", err)
		return
	}
	defer conn.Close()
	for {
		mu.Lock()
		msg := map[string]any{"magic": Magic, "id": cfg.ID, "name": cfg.Name, "kind": "pc", "port": ClipPort}
		mu.Unlock()
		b, _ := json.Marshal(msg)
		conn.Write(b)
		time.Sleep(4 * time.Second)
	}
}

func listenDiscovery() {
	conn, err := net.ListenPacket("udp4", fmt.Sprintf(":%d", DiscPort))
	if err != nil {
		logf("discovery listen: %v", err)
		return
	}
	defer conn.Close()
	buf := make([]byte, 4096)
	for {
		n, src, err := conn.ReadFrom(buf)
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		var m map[string]any
		if json.Unmarshal(buf[:n], &m) != nil {
			continue
		}
		if m["magic"] != Magic {
			continue
		}
		id, _ := m["id"].(string)
		if id == "" || id == cfg.ID {
			continue
		}
		name, _ := m["name"].(string)
		kind, _ := m["kind"].(string)
		port := 47831
		if pf, ok := m["port"].(float64); ok {
			port = int(pf)
		}
		host, _, _ := net.SplitHostPort(src.String())
		mu.Lock()
		p := peers[id]
		if p == nil {
			p = &Peer{ID: id}
			peers[id] = p
		}
		p.Name = name
		p.Kind = kind
		p.Addr = host
		p.Port = port
		p.LastSeen = time.Now().Unix()
		_, p.Trusted = cfg.Trusted[id]
		p.Online = true
		mu.Unlock()
	}
}

func pruneLoop() {
	for {
		time.Sleep(10 * time.Second)
		mu.Lock()
		for _, p := range peers {
			if time.Now().Unix()-p.LastSeen > 25 {
				p.Online = false
			}
		}
		mu.Unlock()
	}
}

// ---------- sync ----------

func addHistory(c Clip) {
	mu.Lock()
	defer mu.Unlock()
	for _, h := range cfg.History {
		if h.ID == c.ID {
			return
		}
	}
	cfg.History = append([]Clip{c}, cfg.History...)
	if len(cfg.History) > MaxHistory {
		cfg.History = cfg.History[:MaxHistory]
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	os.WriteFile(cfgPath, b, 0600)
}

func broadcastClip(text string) {
	c := Clip{ID: fmt.Sprintf("%d-%d", time.Now().UnixNano(), os.Getpid()), Text: text, From: cfg.Name, TS: time.Now().UnixMilli()}
	addHistory(c)
	mu.Lock()
	targets := []*Peer{}
	for _, p := range peers {
		if p.Online && p.Trusted {
			targets = append(targets, p)
		}
	}
	mu.Unlock()
	body, _ := json.Marshal(map[string]any{"magic": Magic, "id": cfg.ID, "clip": c.ID, "text": text, "ts": c.TS})
	for _, p := range targets {
		go func(p *Peer) {
			url := fmt.Sprintf("http://%s:%d/clip", p.Addr, p.Port)
			cli := &http.Client{Timeout: 5 * time.Second}
			resp, err := cli.Post(url, "application/json", bytes.NewReader(body))
			if err == nil {
				resp.Body.Close()
			}
		}(p)
	}
}

func clipPollLoop() {
	last := clipboardSeq()
	for {
		time.Sleep(700 * time.Millisecond)
		seq := clipboardSeq()
		if seq == last {
			continue
		}
		last = seq
		txt := getClipboardText()
		if txt == "" || len(txt) > MaxClipBytes {
			continue
		}
		// echo suppression
		if time.Since(lastSetAt) < 3*time.Second && txt == lastSetText {
			continue
		}
		broadcastClip(txt)
	}
}

func clipHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, MaxClipBytes+4096))
	if err != nil {
		w.WriteHeader(400)
		return
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil || m["magic"] != Magic {
		w.WriteHeader(400)
		return
	}
	sender, _ := m["id"].(string)
	text, _ := m["text"].(string)
	clipID, _ := m["clip"].(string)
	if sender == "" || text == "" || clipID == "" {
		w.WriteHeader(400)
		return
	}
	mu.Lock()
	senderName, ok := cfg.Trusted[sender]
	p := peers[sender]
	if p != nil && senderName == "" {
		senderName = p.Name
	}
	mu.Unlock()
	if !ok {
		logf("rejected clip from untrusted %s", sender)
		w.WriteHeader(403)
		return
	}
	if len(text) > MaxClipBytes {
		w.WriteHeader(413)
		return
	}
	if senderName == "" {
		senderName = "جهاز"
	}
	lastSetText = text
	lastSetAt = time.Now()
	setClipboardText(text)
	addHistory(Clip{ID: clipID, Text: text, From: senderName, TS: time.Now().UnixMilli()})
	w.WriteHeader(200)
}

// ---------- update check ----------

func latestRelease() (tag, url string) {
	cli := &http.Client{Timeout: 8 * time.Second}
	resp, err := cli.Get("https://api.github.com/repos/" + UpdateRepo + "/releases/latest")
	if err != nil {
		return "", ""
	}
	defer resp.Body.Close()
	var d struct {
		TagName string `json:"tag_name"`
		HTMLURL string `json:"html_url"`
	}
	if json.NewDecoder(resp.Body).Decode(&d) != nil {
		return "", ""
	}
	return strings.TrimPrefix(d.TagName, "v"), d.HTMLURL
}

// ---------- autostart ----------

func autostartGet() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue("MClipboard")
	return err == nil
}

func autostartSet(on bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if on {
		exe, _ := os.Executable()
		k.SetStringValue("MClipboard", exe)
	} else {
		k.DeleteValue("MClipboard")
	}
}

// ---------- web UI ----------

func apiState(w http.ResponseWriter, r *http.Request) {
	mu.Lock()
	ps := make([]*Peer, 0, len(peers))
	for _, p := range peers {
		ps = append(ps, p)
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	h := make([]Clip, len(cfg.History))
	copy(h, cfg.History)
	name := cfg.Name
	mu.Unlock()
	out := map[string]any{
		"version":   Version,
		"name":      name,
		"peers":     ps,
		"history":   h,
		"autostart": autostartGet(),
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

func apiPost(w http.ResponseWriter, r *http.Request, fn func(map[string]any) (int, any)) {
	b, _ := io.ReadAll(io.LimitReader(r.Body, MaxClipBytes+4096))
	var m map[string]any
	json.Unmarshal(b, &m)
	code, out := fn(m)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(out)
}

func uiMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(pageHTML))
	})
	mux.HandleFunc("/icon.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		w.Write(iconPNG)
	})
	mux.HandleFunc("/api/state", apiState)
	mux.HandleFunc("/api/trust", func(w http.ResponseWriter, r *http.Request) {
		apiPost(w, r, func(m map[string]any) (int, any) {
			id, _ := m["id"].(string)
			mu.Lock()
			name := ""
			if p := peers[id]; p != nil {
				name = p.Name
				p.Trusted = true
			}
			if name == "" {
				name = "جهاز"
			}
			cfg.Trusted[id] = name
			mu.Unlock()
			saveConfig()
			return 200, map[string]any{"ok": true}
		})
	})
	mux.HandleFunc("/api/untrust", func(w http.ResponseWriter, r *http.Request) {
		apiPost(w, r, func(m map[string]any) (int, any) {
			id, _ := m["id"].(string)
			mu.Lock()
			delete(cfg.Trusted, id)
			if p := peers[id]; p != nil {
				p.Trusted = false
			}
			mu.Unlock()
			saveConfig()
			return 200, map[string]any{"ok": true}
		})
	})
	mux.HandleFunc("/api/copy", func(w http.ResponseWriter, r *http.Request) {
		apiPost(w, r, func(m map[string]any) (int, any) {
			t, _ := m["text"].(string)
			lastSetText = t
			lastSetAt = time.Now()
			ok := setClipboardText(t)
			return 200, map[string]any{"ok": ok}
		})
	})
	mux.HandleFunc("/api/send", func(w http.ResponseWriter, r *http.Request) {
		apiPost(w, r, func(m map[string]any) (int, any) {
			t, _ := m["text"].(string)
			if t == "" {
				return 400, map[string]any{"ok": false}
			}
			lastSetText = t
			lastSetAt = time.Now()
			setClipboardText(t)
			broadcastClip(t)
			return 200, map[string]any{"ok": true}
		})
	})
	mux.HandleFunc("/api/name", func(w http.ResponseWriter, r *http.Request) {
		apiPost(w, r, func(m map[string]any) (int, any) {
			n, _ := m["name"].(string)
			n = strings.TrimSpace(n)
			if n != "" {
				mu.Lock()
				cfg.Name = n
				mu.Unlock()
				saveConfig()
			}
			return 200, map[string]any{"ok": true}
		})
	})
	mux.HandleFunc("/api/autostart", func(w http.ResponseWriter, r *http.Request) {
		apiPost(w, r, func(m map[string]any) (int, any) {
			on, _ := m["on"].(bool)
			autostartSet(on)
			return 200, map[string]any{"ok": true}
		})
	})
	mux.HandleFunc("/api/clear", func(w http.ResponseWriter, r *http.Request) {
		apiPost(w, r, func(m map[string]any) (int, any) {
			mu.Lock()
			cfg.History = []Clip{}
			mu.Unlock()
			saveConfig()
			return 200, map[string]any{"ok": true}
		})
	})
	mux.HandleFunc("/api/update", func(w http.ResponseWriter, r *http.Request) {
		tag, url := latestRelease()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"latest": tag, "url": url, "current": Version})
	})
	mux.HandleFunc("/api/quit", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("bye"))
		go func() {
			time.Sleep(300 * time.Millisecond)
			os.Exit(0)
		}()
	})
	return mux
}

//go:embed page.html
var pageHTML string

func openBrowser(url string) {
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func main() {
	if !singleInstance() {
		openBrowser(fmt.Sprintf("http://127.0.0.1:%d/", UIPort))
		return
	}
	loadConfig()
	logf("M Clipboard %s starting as %s (%s)", Version, cfg.Name, cfg.ID)

	go announceLoop()
	go listenDiscovery()
	go pruneLoop()
	go clipPollLoop()

	lan := &http.Server{Addr: fmt.Sprintf(":%d", ClipPort)}
	lmux := http.NewServeMux()
	lmux.HandleFunc("/clip", clipHandler)
	go lan.ListenAndServe()

	ui := &http.Server{Addr: fmt.Sprintf("127.0.0.1:%d", UIPort), Handler: uiMux()}
	go func() {
		time.Sleep(500 * time.Millisecond)
		openBrowser(fmt.Sprintf("http://127.0.0.1:%d/", UIPort))
	}()
	if err := ui.ListenAndServe(); err != nil {
		logf("ui server: %v", err)
	}
}
