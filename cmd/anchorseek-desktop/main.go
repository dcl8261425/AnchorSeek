// Copyright 2026 AnchorSeek Contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	communityanchors "github.com/anchorseek/anchorseek/community-anchors"
	"github.com/anchorseek/anchorseek/pkg/browserhist"
	"github.com/anchorseek/anchorseek/pkg/dualsoulpdf"
	"github.com/anchorseek/anchorseek/pkg/engine"
	"github.com/anchorseek/anchorseek/pkg/keyring"
	"github.com/anchorseek/anchorseek/pkg/lansync"
	"github.com/anchorseek/anchorseek/pkg/protocol"
	"github.com/anchorseek/anchorseek/pkg/sanitize"
	"github.com/anchorseek/anchorseek/pkg/store"
	"github.com/anchorseek/anchorseek/pkg/ulid"
	"github.com/anchorseek/anchorseek/pkg/websearch"
	"github.com/anchorseek/anchorseek/ui"
)

type DesktopServer struct {
	dataDir    string
	deviceID   string
	deviceName string
	st         store.Store
	vault      *keyring.Vault
	coord      *engine.Coordinator
	hubFetcher *websearch.HubFetcher

	syncMu      sync.Mutex
	syncSession *lansync.ActiveSession
}

func main() {
	var (
		flagAddr              = flag.String("addr", "127.0.0.1:0", "Local loopback bind address")
		flagDataDir           = flag.String("data-dir", "", "Custom local storage directory")
		flagNoGUI             = flag.Bool("headless", false, "Run local engine server without opening desktop window")
		flagAllowLocalHubTest = flag.Bool("allow-local-hub-test", false, "Allow loopback hub URLs strictly for automated E2E tests")
	)
	flag.Parse()

	dataDir := *flagDataDir
	if dataDir == "" {
		cfgRoot, err := os.UserConfigDir()
		if err != nil {
			cfgRoot = "."
		}
		dataDir = filepath.Join(cfgRoot, "AnchorSeek")
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "plugins"), 0o700); err != nil {
		log.Fatalf("mkdir data dir: %v", err)
	}

	st, err := store.OpenSQLite(filepath.Join(dataDir, "anchorseek_memory.db"))
	if err != nil {
		log.Fatalf("open sqlite memory db: %v", err)
	}
	defer st.Close()

	vault, err := keyring.OpenVault(dataDir)
	if err != nil {
		log.Fatalf("open key vault: %v", err)
	}

	// Auto-seed curated community showcase packs on brand-new database so first launch is instant!
	seedCuratedAnchorsIfEmpty(st)

	hostName, _ := os.Hostname()
	if hostName == "" {
		hostName = "AnchorSeek-" + runtime.GOOS
	}

	hf := websearch.NewHubFetcher()
	if *flagAllowLocalHubTest {
		hf = websearch.NewHubFetcherWithClient(&http.Client{Timeout: 15 * time.Second})
	}

	srv := &DesktopServer{
		dataDir:    dataDir,
		deviceID:   loadOrCreateDeviceID(dataDir),
		deviceName: hostName,
		st:         st,
		vault:      vault,
		coord:      engine.NewCoordinator(st, vault, filepath.Join(dataDir, "plugins")),
		hubFetcher: hf,
	}

	ln, err := net.Listen("tcp", *flagAddr)
	if err != nil {
		log.Fatalf("listen loopback: %v", err)
	}
	appURL := fmt.Sprintf("http://%s", ln.Addr().String())
	log.Printf("AnchorSeek v1.1.4 (%s) running locally at %s (data: %s)", protocol.ProtocolVersion, appURL, dataDir)

	mux := http.NewServeMux()
	srv.registerRoutes(mux)

	httpServer := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	if *flagNoGUI {
		log.Fatal(httpServer.Serve(ln))
		return
	}

	go func() {
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server error: %v", err)
		}
	}()

	// Launch native OS shell (Windows System Tray + Alt+Space Global Hotkey + Edge WebView2 App Window)
	runPlatformDesktopShell(appURL, func() {
		_ = httpServer.Shutdown(context.Background())
	})
}

func (s *DesktopServer) registerRoutes(mux *http.ServeMux) {
	webSub, _ := fs.Sub(ui.WebAssets, "web")
	fileServer := http.FileServer(http.FS(webSub))
	mux.Handle("/", fileServer)

	mux.HandleFunc("/api/tree", func(w http.ResponseWriter, r *http.Request) {
		tree, err := s.st.ListDomainTree()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]any{"tree": tree})
	})

	mux.HandleFunc("/api/providers", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			writeJSON(w, s.vault.List(true))
		case http.MethodPost:
			var updated []protocol.ProviderConfig
			if err := json.NewDecoder(r.Body).Decode(&updated); err != nil {
				writeErr(w, 400, err)
				return
			}
			if err := s.vault.SaveAll(updated); err != nil {
				writeErr(w, 500, err)
				return
			}
			writeJSON(w, map[string]bool{"ok": true})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/search", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req engine.SearchRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, 400, err)
			return
		}

		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		flusher, _ := w.(http.Flusher)

		var emitMu sync.Mutex
		emit := func(evt engine.SearchResultEvent) {
			emitMu.Lock()
			defer emitMu.Unlock()
			b, _ := json.Marshal(evt)
			_, _ = fmt.Fprintf(w, "data: %s\n\n", string(b))
			if flusher != nil {
				flusher.Flush()
			}
		}

		if err := s.coord.ExecuteSearch(r.Context(), req, emit); err != nil {
			emit(engine.SearchResultEvent{EventType: "error", Message: err.Error()})
		}
	})

	mux.HandleFunc("/api/node/check-steps", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			NodeID       string `json:"node_id"`
			CheckedSteps []int  `json:"checked_steps"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.UpdateStepCheckState(body.NodeID, body.CheckedSteps); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/node/delete", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			NodeID string `json:"node_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.SoftDeleteNode(body.NodeID); err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/node/rename", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			NodeID string `json:"node_id"`
			Title  string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.RenameNode(body.NodeID, body.Title); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/node/move", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			NodeID          string `json:"node_id"`
			TargetClusterID string `json:"target_cluster_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.MoveNodeToCluster(body.NodeID, body.TargetClusterID); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/node/split", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			NodeID      string `json:"node_id"`
			DomainGroup string `json:"domain_group"`
			Title       string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		created, err := s.st.SplitNodeToNewCluster(body.NodeID, body.DomainGroup, body.Title)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "cluster_id": created.ID})
	})

	mux.HandleFunc("/api/cluster/create", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			DomainGroup string `json:"domain_group"`
			Title       string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		created, err := s.st.CreateEmptyCluster(body.DomainGroup, body.Title)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "cluster_id": created.ID, "cluster": created})
	})

	mux.HandleFunc("/api/cluster/merge", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			SourceClusterID string `json:"source_cluster_id"`
			TargetClusterID string `json:"target_cluster_id"`
			NewDomainGroup  string `json:"new_domain_group"`
			NewTitle        string `json:"new_title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.MergeClusters(body.SourceClusterID, body.TargetClusterID); err != nil {
			writeErr(w, 400, err)
			return
		}
		if strings.TrimSpace(body.NewDomainGroup) != "" || strings.TrimSpace(body.NewTitle) != "" {
			if err := s.st.RenameCluster(body.TargetClusterID, body.NewDomainGroup, body.NewTitle); err != nil {
				writeErr(w, 400, err)
				return
			}
		}
		writeJSON(w, map[string]any{"ok": true, "cluster_id": body.TargetClusterID})
	})

	mux.HandleFunc("/api/cluster/rename", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			ClusterID   string `json:"cluster_id"`
			DomainGroup string `json:"domain_group"`
			Title       string `json:"title"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.RenameCluster(body.ClusterID, body.DomainGroup, body.Title); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/cluster/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			ClusterID string `json:"cluster_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.SoftDeleteCluster(body.ClusterID); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/domain-group/rename", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			OldGroup string `json:"old_group"`
			NewGroup string `json:"new_group"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.RenameDomainGroup(body.OldGroup, body.NewGroup); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	// Export or fetch clean GFM Markdown (.md) for a single node or an entire cluster
	mux.HandleFunc("/api/export/markdown", func(w http.ResponseWriter, r *http.Request) {
		nid := strings.TrimSpace(r.URL.Query().Get("node_id"))
		cid := strings.TrimSpace(r.URL.Query().Get("cluster_id"))
		asJSON := r.URL.Query().Get("format") == "json"

		var mdText, fname string
		if nid != "" {
			nd, err := s.st.GetNode(nid)
			if err != nil || nd == nil {
				writeErr(w, 404, fmt.Errorf("未找到指定条目"))
				return
			}
			var dom, clTitle string
			if nd.ClusterID != "" {
				if cw, cErr := s.st.GetCluster(nd.ClusterID); cErr == nil && cw != nil {
					dom = cw.Cluster.DomainGroup
					clTitle = cw.Cluster.Title
				}
			}
			mdText = store.FormatNodeMarkdown(dom, clTitle, *nd, true)
			base := nd.ChapterTitle
			if dom != "" {
				base = dom + "-" + nd.ChapterTitle
			}
			fname = sanitizeFilename(base) + ".md"
		} else if cid != "" {
			cw, err := s.st.GetCluster(cid)
			if err != nil || cw == nil {
				writeErr(w, 404, fmt.Errorf("未找到指定意图簇"))
				return
			}
			mdText = store.FormatClusterMarkdown(*cw)
			fname = sanitizeFilename(cw.Cluster.DomainGroup+"-"+cw.Cluster.Title) + ".md"
		} else {
			writeErr(w, 400, fmt.Errorf("请提供 node_id 或 cluster_id"))
			return
		}

		if asJSON {
			writeJSON(w, map[string]string{"markdown": mdText, "filename": fname})
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(fname)))
		_, _ = io.WriteString(w, mdText)
	})

	// Export sanitized .anchor.json
	mux.HandleFunc("/api/export/anchor-json", func(w http.ResponseWriter, r *http.Request) {
		cid := r.URL.Query().Get("cluster_id")
		pack, err := s.st.ExportShareableAnchorPack(cid)
		if err != nil {
			writeErr(w, 404, err)
			return
		}
		fname := sanitizeFilename(pack.DomainGroup+"-"+pack.ClusterTitle) + ".anchor.json"
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(fname)))
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(pack)
	})

	// Export Dual-Soul PDF (0-KB bundled font bloat via OS native vector PDF + lossless zlib AnchorPack trailer)
	mux.HandleFunc("/api/export/dualsoul-pdf", func(w http.ResponseWriter, r *http.Request) {
		cid := r.URL.Query().Get("cluster_id")
		pack, err := s.st.ExportShareableAnchorPack(cid)
		if err != nil {
			writeErr(w, 404, err)
			return
		}
		printableHTML := renderStandalonePrintBookHTML(pack)
		pdfShell, err := printHTMLToVectorPDF(r.Context(), printableHTML)
		var finalPDF []byte
		if err == nil && bytes.HasPrefix(pdfShell, []byte("%PDF-")) {
			finalPDF, err = dualsoulpdf.InjectAnchorPackIntoPDF(pdfShell, pack)
		} else {
			finalPDF, err = dualsoulpdf.BuildFallbackMinimalPDF(pack)
		}
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		fname := sanitizeFilename(pack.DomainGroup+"-"+pack.ClusterTitle) + ".pdf"
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(fname)))
		_, _ = w.Write(finalPDF)
	})

	// Export Private Full Backup
	mux.HandleFunc("/api/export/private-backup", func(w http.ResponseWriter, r *http.Request) {
		bk, err := s.st.ExportPrivateBackup()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Disposition", "attachment; filename=\"anchorseek-private.backup.json\"")
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(bk)
	})

	// Import Dual-Soul .pdf OR .anchor.json OR .backup.json
	mux.HandleFunc("/api/import/file", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			writeErr(w, 400, err)
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, 32<<20))
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		cluster, err := s.importRawBytes(raw)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		cid := ""
		if cluster != nil {
			cid = cluster.ID
		}
		writeJSON(w, map[string]any{"ok": true, "cluster_id": cid})
	})

	// Import from GitHub Gist Raw / Blog URL (protected by SSRF-safe HubFetcher)
	mux.HandleFunc("/api/import/url", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			URL string `json:"url"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		raw, err := s.hubFetcher.FetchRawBytes(r.Context(), strings.TrimSpace(body.URL), websearch.MaxHubPayloadBytes)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		cluster, err := s.importRawBytes(raw)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		cid := ""
		if cluster != nil {
			cid = cluster.ID
		}
		writeJSON(w, map[string]any{"ok": true, "cluster_id": cid})
	})

	// Decentralized Static Intent Hub Routes (`AnchorHub/1.0`, zero central server)
	mux.HandleFunc("/api/hubs", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			hubs, err := s.st.ListTrustedHubs()
			if err != nil {
				writeErr(w, 500, err)
				return
			}
			states, err := s.st.ListImportedPackStates()
			if err != nil {
				writeErr(w, 500, err)
				return
			}
			writeJSON(w, map[string]any{
				"hubs":        hubs,
				"pack_states": states,
			})
		case http.MethodPost:
			var body struct {
				IndexURL string `json:"index_url"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				writeErr(w, 400, err)
				return
			}
			idx, normalizedURL, err := s.hubFetcher.FetchHubIndex(r.Context(), body.IndexURL)
			if err != nil {
				writeErr(w, 400, err)
				return
			}
			now := time.Now().UnixMilli()
			rec := protocol.TrustedHubRecord{
				HubID:        idx.HubID,
				IndexURL:     normalizedURL,
				HubTitle:     idx.HubTitle,
				Maintainer:   idx.Maintainer,
				Description:  idx.Description,
				HomeURL:      idx.HomeURL,
				CachedIndex:  idx,
				LastSyncedMS: now,
				AddedAtMS:    now,
			}
			if err := s.st.UpsertTrustedHub(rec); err != nil {
				writeErr(w, 500, err)
				return
			}
			hubs, _ := s.st.ListTrustedHubs()
			states, _ := s.st.ListImportedPackStates()
			writeJSON(w, map[string]any{
				"ok":          true,
				"hub":         rec,
				"hubs":        hubs,
				"pack_states": states,
			})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/hubs/refresh", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			HubID string `json:"hub_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		targetID := strings.TrimSpace(body.HubID)

		hubs, err := s.st.ListTrustedHubs()
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		var warnings []string
		refreshed := 0
		for _, h := range hubs {
			if targetID != "" && h.HubID != targetID {
				continue
			}
			idx, normalizedURL, fetchErr := s.hubFetcher.FetchHubIndex(r.Context(), h.IndexURL)
			if fetchErr != nil {
				warnings = append(warnings, fmt.Sprintf("%s: %v", h.HubTitle, fetchErr))
				continue
			}
			h.HubID = idx.HubID
			h.IndexURL = normalizedURL
			h.HubTitle = idx.HubTitle
			h.Maintainer = idx.Maintainer
			h.Description = idx.Description
			h.HomeURL = idx.HomeURL
			h.CachedIndex = idx
			h.LastSyncedMS = time.Now().UnixMilli()
			if upErr := s.st.UpsertTrustedHub(h); upErr == nil {
				refreshed++
			}
		}
		if targetID != "" && refreshed == 0 && len(warnings) > 0 {
			writeErr(w, 502, fmt.Errorf("%s", strings.Join(warnings, "；")))
			return
		}
		latestHubs, _ := s.st.ListTrustedHubs()
		states, _ := s.st.ListImportedPackStates()
		writeJSON(w, map[string]any{
			"ok":          true,
			"refreshed":   refreshed,
			"warnings":    warnings,
			"hubs":        latestHubs,
			"pack_states": states,
		})
	})

	mux.HandleFunc("/api/hubs/delete", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			HubID string `json:"hub_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.DeleteTrustedHub(body.HubID); err != nil {
			writeErr(w, 500, err)
			return
		}
		hubs, _ := s.st.ListTrustedHubs()
		states, _ := s.st.ListImportedPackStates()
		writeJSON(w, map[string]any{
			"ok":          true,
			"hubs":        hubs,
			"pack_states": states,
		})
	})

	mux.HandleFunc("/api/hubs/pull-pack", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var body struct {
			HubID       string `json:"hub_id"`
			IndexURL    string `json:"index_url"`
			PackURL     string `json:"pack_url"`
			SHA256      string `json:"sha256"`
			UpdatedAtMS int64  `json:"updated_at_ms"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		idxURL := strings.TrimSpace(body.IndexURL)
		if idxURL == "" && strings.TrimSpace(body.HubID) != "" {
			if hubs, err := s.st.ListTrustedHubs(); err == nil {
				for _, h := range hubs {
					if h.HubID == strings.TrimSpace(body.HubID) {
						idxURL = h.IndexURL
						break
					}
				}
			}
		}
		if idxURL == "" {
			idxURL = strings.TrimSpace(body.PackURL)
		}
		pack, _, err := s.hubFetcher.FetchHubAnchorPack(r.Context(), idxURL, body.PackURL, body.SHA256)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		cluster, syncRes, err := s.st.SyncImportedAnchorPack(pack, body.UpdatedAtMS)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		states, _ := s.st.ListImportedPackStates()
		writeJSON(w, map[string]any{
			"ok":          true,
			"cluster_id":  cluster.ID,
			"sync":        syncRes,
			"pack_states": states,
		})
	})

	// Profile Glass-Box & Rollback
	mux.HandleFunc("/api/profile", func(w http.ResponseWriter, r *http.Request) {
		prof, _ := s.st.GetProfileState()
		snaps, _ := s.st.ListProfileSnapshots(8)
		writeJSON(w, map[string]any{"profile": prof, "snapshots": snaps})
	})

	mux.HandleFunc("/api/profile/rollback", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Version int64 `json:"version"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		if err := s.st.RollbackProfile(body.Version); err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	// Opt-in Browser 90-Day Search Keyword Cold-Start
	mux.HandleFunc("/api/browser-history/preview", func(w http.ResponseWriter, r *http.Request) {
		kws, err := browserhist.ScanLocalSearchKeywords("", 90, 80)
		if err != nil {
			writeErr(w, 500, err)
			return
		}
		writeJSON(w, map[string]any{"keywords": kws})
	})

	mux.HandleFunc("/api/browser-history/commit", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Keywords []string `json:"keywords"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		prof, _ := s.st.GetProfileState()
		for _, kw := range body.Keywords {
			kw = strings.TrimSpace(kw)
			if kw != "" {
				prof.PendingSeeds = append(prof.PendingSeeds, kw)
			}
		}
		if len(prof.PendingSeeds) > 20 {
			prof.PendingSeeds = prof.PendingSeeds[len(prof.PendingSeeds)-20:]
		}
		_ = s.st.SaveProfileState(prof)
		writeJSON(w, map[string]bool{"ok": true})
	})

	// On-Demand LAN Sync Routes
	mux.HandleFunc("/api/lan-sync/start", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Password string `json:"password"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		s.syncMu.Lock()
		defer s.syncMu.Unlock()
		if s.syncSession != nil {
			_ = s.syncSession.Close()
		}
		sess, err := lansync.StartOnDemandSession(context.Background(), s.deviceID, s.deviceName, runtime.GOOS, body.Password, s.st, s.vault, true)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		s.syncSession = sess
		writeJSON(w, map[string]any{
			"tcp_port":  sess.TCPPort(),
			"local_ips": lansync.LocalLANIPv4s(),
		})
	})

	mux.HandleFunc("/api/lan-sync/stop", func(w http.ResponseWriter, r *http.Request) {
		s.syncMu.Lock()
		defer s.syncMu.Unlock()
		if s.syncSession != nil {
			_ = s.syncSession.Close()
			s.syncSession = nil
		}
		writeJSON(w, map[string]bool{"ok": true})
	})

	mux.HandleFunc("/api/lan-sync/peers", func(w http.ResponseWriter, r *http.Request) {
		s.syncMu.Lock()
		sess := s.syncSession
		s.syncMu.Unlock()
		if sess == nil {
			writeJSON(w, map[string]any{"peers": []any{}, "fused": false})
			return
		}
		writeJSON(w, map[string]any{
			"peers": sess.DiscoveredPeers(),
			"fused": sess.IsFused(),
		})
	})

	mux.HandleFunc("/api/lan-sync/connect", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			TargetAddr string `json:"target_addr"`
			Password   string `json:"password"`
			ForceClone bool   `json:"force_clone"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, err)
			return
		}
		summary, err := lansync.SyncWithPeer(body.TargetAddr, body.Password, s.deviceID, s.deviceName, body.ForceClone, s.st, s.vault)
		if err != nil {
			writeErr(w, 400, err)
			return
		}
		writeJSON(w, summary)
	})
}

func (s *DesktopServer) importRawBytes(raw []byte) (*protocol.ClusterRecord, error) {
	if bytes.HasPrefix(raw, []byte("%PDF-")) {
		pack, err := dualsoulpdf.ExtractAnchorPackFromPDF(raw)
		if err != nil {
			return nil, err
		}
		cl, _, syncErr := s.st.SyncImportedAnchorPack(pack, pack.ExportedAtMS)
		return cl, syncErr
	}
	var probe struct {
		Schema string `json:"schema"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil {
		return nil, fmt.Errorf("无效的 JSON 或双魂 PDF 格式: %w", err)
	}
	if probe.Schema == protocol.BackupSchema {
		var bk protocol.PrivateFullBackup
		if err := json.Unmarshal(raw, &bk); err != nil {
			return nil, err
		}
		return nil, s.st.ImportPrivateBackup(bk)
	}
	var pack protocol.AnchorPack
	if err := json.Unmarshal(raw, &pack); err != nil {
		return nil, err
	}
	cl, _, err := s.st.SyncImportedAnchorPack(pack, pack.ExportedAtMS)
	return cl, err
}

func seedCuratedAnchorsIfEmpty(st store.Store) {
	tree, err := st.ListDomainTree()
	if err != nil || len(tree) > 0 {
		return
	}
	order := []string{
		"indie-store-craftastore-vs-shopify.anchor.json",
		"elden-ring-white-mask-varre.anchor.json",
		"home-recipes-sweet-sour-ribs.anchor.json",
	}
	for _, name := range order {
		raw, err := communityanchors.BuiltinPacks.ReadFile(name)
		if err != nil {
			continue
		}
		var pack protocol.AnchorPack
		if json.Unmarshal(raw, &pack) == nil {
			_, _ = st.ImportShareableAnchorPack(pack)
		}
	}
}

func loadOrCreateDeviceID(dataDir string) string {
	p := filepath.Join(dataDir, "device.id")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) > 0 {
		return strings.TrimSpace(string(b))
	}
	id := ulid.New()
	_ = os.WriteFile(p, []byte(id), 0o600)
	return id
}

func renderStandalonePrintBookHTML(pack protocol.AnchorPack) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="zh-CN"><head><meta charset="UTF-8"><style>
@page{size:A4;margin:18mm 16mm 20mm;background:#FFFFFF;}
*,*::before,*::after{box-sizing:border-box;}
html,body{margin:0;padding:0;background:transparent;}
body{font-family:"Inter",-apple-system,"Microsoft YaHei","PingFang SC","Noto Sans CJK SC",sans-serif;font-size:11pt;color:#0F172A;line-height:1.62;}
main.document-flow{width:100%;margin:0;padding:0;}
h1{font-size:20pt;font-weight:800;margin:0 0 6px 0;color:#0F172A;}
.meta{color:#475569;font-size:10pt;margin-bottom:20px;border-bottom:2px solid #E2E8F0;padding-bottom:10px;}
.ch{margin-bottom:22px;break-inside:auto;}
.ch-head{font-size:13.5pt;font-weight:700;color:#1E293B;margin-bottom:10px;padding:7px 12px;background:#F1F5F9;border-left:4px solid #4F46E5;break-after:avoid;}
.card{border:1px solid #E2E8F0;border-radius:8px;padding:12px 14px;margin-bottom:12px;font-size:10.5pt;break-inside:avoid;}
table{width:100%;border-collapse:collapse;font-size:10pt;margin-top:8px;break-inside:auto;}
th,td{border:1px solid #CBD5E1;padding:8px 10px;text-align:left;vertical-align:top;font-size:10pt;overflow-wrap:break-word;}
th{background:#F1F5F9;font-weight:700;color:#0F172A;}
tr{break-inside:avoid;}
.diff{color:#B91C1C;font-weight:700;background:#FEF2F2;padding:2px 6px;border-radius:4px;font-size:10pt;}
.fatal{background:#FEF2F2;border:1px solid #FECACA;padding:9px 12px;border-radius:6px;margin-top:8px;font-size:10pt;break-inside:avoid;}
.foot{margin-top:24px;font-size:9.5pt;color:#475569;border-top:1px solid #E2E8F0;padding-top:8px;break-inside:avoid;}
</style></head><body><main class="document-flow">`)
	fmt.Fprintf(&b, "<h1>%s · %s</h1>", html.EscapeString(pack.DomainGroup), html.EscapeString(pack.ClusterTitle))
	fmt.Fprintf(&b, "<div class=\"meta\">由开源零广告意图簇引擎 AnchorSeek 生成 · 双魂章节 PDF（内嵌无损 AnchorPack/1.0 数据流，拖入客户端可直接复活意图树继续追问）</div>")

	for idx, nd := range pack.Nodes {
		prefix := fmt.Sprintf("第 %d 章", idx+1)
		if nd.Role == protocol.RoleBranch {
			prefix = "↳ 排障分支"
		}
		b.WriteString(`<div class="ch">`)
		fmt.Fprintf(&b, `<div class="ch-head">%s：%s</div>`, prefix, html.EscapeString(nd.ChapterTitle))
		for _, blk := range nd.Blocks {
			switch blk.Block {
			case protocol.BlockQuickVerdict:
				fmt.Fprintf(&b, `<div class="card"><strong>%s：</strong>%s</div>`, html.EscapeString(blk.Title), html.EscapeString(blk.Summary))
			case protocol.BlockComparisonMatrix:
				b.WriteString(`<div class="card"><strong>` + html.EscapeString(blk.Title) + `</strong><table><thead><tr>`)
				for _, col := range blk.Cols {
					fmt.Fprintf(&b, `<th>%s</th>`, html.EscapeString(col))
				}
				b.WriteString(`</tr></thead><tbody>`)
				for _, row := range blk.Rows {
					b.WriteString(`<tr>`)
					for cIdx, col := range blk.Cols {
						cell := row.Cells[col]
						if cIdx == 0 {
							if len(cell.Diff) > 0 {
								var parts []string
								for _, d := range cell.Diff {
									parts = append(parts, d.Model+": "+d.Val)
								}
								fmt.Fprintf(&b, `<td><strong>%s</strong></td>`, html.EscapeString(strings.Join(parts, " / ")))
							} else if strings.TrimSpace(cell.Val) != "" {
								fmt.Fprintf(&b, `<td><strong>%s</strong></td>`, html.EscapeString(cell.Val))
							} else {
								fmt.Fprintf(&b, `<td><strong>%s</strong></td>`, html.EscapeString(row.Entity))
							}
						} else if col == "官网" || strings.EqualFold(col, "url") {
							rawU := strings.TrimSpace(row.URL)
							if rawU == "" {
								rawU = strings.TrimSpace(cell.Val)
							}
							if cu := sanitize.CleanURL(rawU); cu != "" {
								fmt.Fprintf(&b, `<td><a href="%s">%s</a></td>`, html.EscapeString(cu), html.EscapeString(cu))
							} else {
								fmt.Fprintf(&b, `<td>%s</td>`, html.EscapeString(rawU))
							}
						} else {
							if len(cell.Diff) > 0 {
								var parts []string
								for _, d := range cell.Diff {
									parts = append(parts, d.Model+": "+d.Val)
								}
								fmt.Fprintf(&b, `<td><span class="diff">分歧 · %s</span></td>`, html.EscapeString(strings.Join(parts, " vs ")))
							} else if trimmedV := strings.TrimSpace(cell.Val); (strings.HasPrefix(strings.ToLower(trimmedV), "http://") || strings.HasPrefix(strings.ToLower(trimmedV), "https://")) && sanitize.CleanURL(trimmedV) != "" {
								cu := sanitize.CleanURL(trimmedV)
								fmt.Fprintf(&b, `<td><a href="%s">%s</a></td>`, html.EscapeString(cu), html.EscapeString(cu))
							} else {
								fmt.Fprintf(&b, `<td>%s</td>`, html.EscapeString(cell.Val))
							}
						}
					}
					b.WriteString(`</tr>`)
				}
				b.WriteString(`</tbody></table></div>`)
			case protocol.BlockStepPlaybook:
				b.WriteString(`<div class="card">`)
				for _, st := range blk.Steps {
					fmt.Fprintf(&b, `<div><strong>%d. %s</strong> — %s</div>`, st.No, html.EscapeString(st.Name), html.EscapeString(st.Action))
				}
				for _, pf := range blk.Pitfalls {
					lvlLabel := "实用贴士"
					switch strings.ToUpper(strings.TrimSpace(pf.Level)) {
					case "FATAL":
						lvlLabel = "必避大坑"
					case "DESYNC":
						lvlLabel = "常见翻车"
					}
					fmt.Fprintf(&b, `<div class="fatal"><strong>[%s] %s</strong><br/>%s</div>`, html.EscapeString(lvlLabel), html.EscapeString(pf.Question), html.EscapeString(pf.Answer))
				}
				b.WriteString(`</div>`)
			}
		}
		b.WriteString(`</div>`)
	}
	b.WriteString(`<div class="foot">AnchorSeek (Apache-2.0) · 零广告净水引擎 · 本 PDF 尾部包含无损 AnchorPack/1.0 数据流</div></main></body></html>`)
	return b.String()
}

func sanitizeFilename(s string) string {
	repl := strings.NewReplacer("/", "-", "\\", "-", ":", "-", "*", "", "?", "", "\"", "", "<", "", ">", "", "|", "-", " ", "_")
	out := strings.TrimSpace(repl.Replace(s))
	if out == "" {
		return "AnchorSeek-Playbook"
	}
	return out
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}
