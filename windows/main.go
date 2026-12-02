// M Clipboard — Windows companion (LAN-only clipboard sync)
// Developed by Mohamed Ibrahim © 2026
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	Version      = "1.4.1"
	ClipPort     = 47831
	DiscPort     = 47832
	IPCPort      = 47830
	Magic        = "mclip1"
	UpdateRepo   = "pcpulse-app/m-clipboard"
	MaxHistory   = 100
	MaxClipBytes = 512 * 1024
)

// ---------- config ----------

type Config struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Trusted map[string]string `json:"trusted"`
	History []Clip            `json:"history"`
}

type Clip struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	From string `json:"from"`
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

	lastSetText string
	lastSetAt   time.Time

	quitAll = false
	showCh  = make(chan bool, 4)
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
	return windows.UTF16ToString(buf)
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
		return true
	}
	err, _, _ := pGetLastError.Call()
	return err != 183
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
	for !quitAll {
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
	for !quitAll {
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
	for !quitAll {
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
		senderName = "Device"
	}
	lastSetText = text
	lastSetAt = time.Now()
	setClipboardText(text)
	addHistory(Clip{ID: clipID, Text: text, From: senderName, TS: time.Now().UnixMilli()})
	w.WriteHeader(200)
}

// ---------- update check ----------

var updateState struct {
	sync.Mutex
	Checking bool
	Latest   string
	AssetURL string
	Done     bool
	Applying bool
	Err      string
}

func verNewer(a, b string) bool { // a newer than b
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscanf(pa[i], "%d", &x)
		}
		if i < len(pb) {
			fmt.Sscanf(pb[i], "%d", &y)
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func updateAvailable() bool {
	updateState.Lock()
	defer updateState.Unlock()
	return updateState.Latest != "" && updateState.AssetURL != "" && verNewer(updateState.Latest, Version)
}

func checkUpdateAsync() {
	updateState.Lock()
	if updateState.Checking {
		updateState.Unlock()
		return
	}
	updateState.Checking = true
	updateState.Done = false
	updateState.Unlock()
	go func() {
		tag, asset := "", ""
		cli := &http.Client{Timeout: 10 * time.Second}
		resp, err := cli.Get("https://api.github.com/repos/" + UpdateRepo + "/releases/latest")
		if err == nil {
			defer resp.Body.Close()
			var d struct {
				TagName string `json:"tag_name"`
				Assets  []struct {
					Name string `json:"name"`
					URL  string `json:"browser_download_url"`
				} `json:"assets"`
			}
			if json.NewDecoder(resp.Body).Decode(&d) == nil {
				tag = strings.TrimPrefix(d.TagName, "v")
				for _, a := range d.Assets {
					if strings.HasSuffix(strings.ToLower(a.Name), "windows.zip") {
						asset = a.URL
					}
				}
			}
		}
		updateState.Lock()
		updateState.Checking = false
		updateState.Latest = tag
		updateState.AssetURL = asset
		updateState.Done = true
		updateState.Unlock()
	}()
}

func applyUpdateAsync() {
	updateState.Lock()
	if updateState.Applying || updateState.AssetURL == "" {
		updateState.Unlock()
		return
	}
	updateState.Applying = true
	updateState.Err = ""
	url := updateState.AssetURL
	updateState.Unlock()
	go func() {
		fail := func(s string) {
			logf("update: %s", s)
			updateState.Lock()
			updateState.Applying = false
			updateState.Err = s
			updateState.Unlock()
		}
		cli := &http.Client{Timeout: 3 * time.Minute}
		resp, err := cli.Get(url)
		if err != nil || resp.StatusCode != 200 {
			fail("Could not download the update")
			return
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			fail("Download interrupted")
			return
		}
		zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			fail("Update file is corrupt")
			return
		}
		var exeData []byte
		for _, f := range zr.File {
			if strings.HasSuffix(strings.ToLower(f.Name), "mclipboard.exe") {
				rc, err := f.Open()
				if err == nil {
					exeData, _ = io.ReadAll(rc)
					rc.Close()
				}
			}
		}
		if len(exeData) < 1000000 {
			fail("Update file is incomplete")
			return
		}
		exe, err := os.Executable()
		if err != nil {
			fail("Could not locate the program")
			return
		}
		newPath := exe + ".new"
		oldPath := exe + ".old"
		if err := os.WriteFile(newPath, exeData, 0755); err != nil {
			fail("Could not write to the program folder")
			return
		}
		os.Remove(oldPath)
		if err := os.Rename(exe, oldPath); err != nil {
			os.Remove(newPath)
			fail("Could not replace the program")
			return
		}
		if err := os.Rename(newPath, exe); err != nil {
			os.Rename(oldPath, exe)
			fail("Could not replace the program")
			return
		}
		cmd := exec.Command(exe, "--after-update")
		if err := cmd.Start(); err != nil {
			os.Remove(exe)
			os.Rename(oldPath, exe)
			fail("Could not start the new version")
			return
		}
		os.Exit(0)
	}()
}

// ---------- IPC (reopen window) ----------

func ipcListener() {
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", IPCPort))
	if err != nil {
		logf("ipc listen: %v", err)
		return
	}
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		c.Close()
		select {
		case showCh <- true:
		default:
		}
	}
}

// ---------- main ----------

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--after-update" {
		time.Sleep(1500 * time.Millisecond)
		if exe, err := os.Executable(); err == nil {
			go func() {
				for i := 0; i < 20; i++ {
					if os.Remove(exe+".old") == nil || !fileExists(exe+".old") {
						return
					}
					time.Sleep(time.Second)
				}
			}()
		}
	}
	if !singleInstance() {
		conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", IPCPort), 800*time.Millisecond)
		if err == nil {
			conn.Write([]byte("SHOW\n"))
			conn.Close()
		}
		return
	}
	loadConfig()
	logf("M Clipboard %s starting as %s (%s)", Version, cfg.Name, cfg.ID)

	go announceLoop()
	go listenDiscovery()
	go pruneLoop()
	go clipPollLoop()
	go ipcListener()

	lmux := http.NewServeMux()
	lmux.HandleFunc("/clip", clipHandler)
	lan := &http.Server{Addr: fmt.Sprintf(":%d", ClipPort), Handler: lmux}
	go lan.ListenAndServe()

	runUI() // blocks; keeps process alive headless when the window is closed
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
