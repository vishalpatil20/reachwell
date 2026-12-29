package web

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vishalpatil20/reachwell/internal/capture"
	"github.com/vishalpatil20/reachwell/internal/clip"
	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/enrich"
	"github.com/vishalpatil20/reachwell/internal/scraper"
	"github.com/vishalpatil20/reachwell/internal/send"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/track"
	"github.com/vishalpatil20/reachwell/internal/verify"
	"github.com/vishalpatil20/reachwell/internal/write"
)

//go:embed static/index.html
var indexHTML []byte

// Server serves the local-only Reachwell web studio over HTTP.
type Server struct {
	cfg *config.Config
	st  *store.Store
	mux *http.ServeMux
	mu  sync.Mutex
}

// NewServer constructs a Server wired to cfg and st.
func NewServer(cfg *config.Config, st *store.Store) *Server {
	s := &Server{
		cfg: cfg,
		st:  st,
		mux: http.NewServeMux(),
	}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /", s.handleIndex)
	s.mux.HandleFunc("GET /api/status", s.handleStatus)
	s.mux.HandleFunc("GET /api/prospects", s.handleListProspects)
	s.mux.HandleFunc("GET /api/prospects/{id}", s.handleGetProspect)
	s.mux.HandleFunc("GET /api/screenshots", s.handleScreenshots)
	s.mux.HandleFunc("POST /api/upload-shot", s.handleUploadShot)
	s.mux.HandleFunc("POST /api/find", s.handleFind)
	s.mux.HandleFunc("POST /api/enrich", s.handleEnrich)
	s.mux.HandleFunc("POST /api/verify", s.handleVerify)
	s.mux.HandleFunc("POST /api/track", s.handleTrack)
	s.mux.HandleFunc("POST /api/suppress", s.handleSuppress)
	s.mux.HandleFunc("POST /api/prospects/{id}/evidence", s.handleSaveEvidence)
	s.mux.HandleFunc("POST /api/prospects/{id}/clip", s.handleRenderClip)
	s.mux.HandleFunc("POST /api/prospects/{id}/write", s.handleWriteDraft)
	s.mux.HandleFunc("POST /api/prospects/{id}/draft", s.handleEditDraft)
	s.mux.HandleFunc("POST /api/prospects/{id}/decide", s.handleDecideDraft)
	s.mux.HandleFunc("POST /api/prospects/{id}/send", s.handleSend)
	s.mux.HandleFunc("GET /media/clip/{id}/{kind}", s.handleClipMedia)
	s.mux.HandleFunc("GET /media/shot", s.handleShotMedia)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write(indexHTML)
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	counts, err := s.st.CountProspectsByState()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	draftsByG, _ := s.st.CountDraftsByGrounding()
	clipsByS, _ := s.st.CountClipsByState()
	today := s.st.FormatDate(time.Now())
	schemaVer, _ := s.st.SchemaVersion()

	type profSummary struct {
		Name         string `json:"name"`
		FromAddress  string `json:"from_address"`
		ReplyTo      string `json:"reply_to"`
		DailyCap     int    `json:"daily_cap"`
		PerDomainCap int    `json:"per_domain_cap"`
		SentToday    int    `json:"sent_today"`
	}
	var profiles []profSummary
	for _, p := range s.cfg.Profiles {
		n, _ := s.st.CountSendsOnDateForProfile(p.Name, today)
		profiles = append(profiles, profSummary{
			Name:         p.Name,
			FromAddress:  p.FromAddress,
			ReplyTo:      p.ReplyTo,
			DailyCap:     p.DailyCap,
			PerDomainCap: p.PerDomainCap,
			SentToday:    n,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"app_name":             config.DisplayName(),
		"active_profile":       s.cfg.ActiveProfile,
		"profiles":             profiles,
		"prospects":            counts,
		"drafts":               draftsByG,
		"clips":                clipsByS,
		"dry_run":              s.cfg.DryRun,
		"writer_mode":          s.cfg.WriterMode,
		"llm_model":            s.cfg.LLMModel,
		"clip_public_base_url": s.cfg.ClipPublicBaseURL,
		"db_path":              s.cfg.DBPath,
		"schema":               schemaVer,
	})
}

type prospectDetail struct {
	Prospect store.Prospect  `json:"prospect"`
	Business store.Business  `json:"business"`
	Contacts []store.Contact `json:"contacts"`
	Primary  *store.Contact  `json:"primary"`
	Evidence *store.Evidence `json:"evidence"`
	Draft    *store.Draft    `json:"draft"`
	Clip     *store.Clip     `json:"clip"`
}

func (s *Server) buildDetail(pw store.ProspectWithBusiness) (prospectDetail, error) {
	contacts, err := s.st.ListContactsByProspect(pw.Prospect.ID)
	if err != nil {
		return prospectDetail{}, err
	}
	prim, _ := s.st.GetPrimaryContact(pw.Prospect.ID)
	ev, _ := s.st.GetEvidenceByProspect(pw.Prospect.ID)
	dr, _ := s.st.GetLatestDraft(pw.Prospect.ID)
	cl, _ := s.st.GetLatestClip(pw.Prospect.ID)
	if contacts == nil {
		contacts = []store.Contact{}
	}
	return prospectDetail{
		Prospect: pw.Prospect,
		Business: pw.Business,
		Contacts: contacts,
		Primary:  prim,
		Evidence: ev,
		Draft:    dr,
		Clip:     cl,
	}, nil
}

func (s *Server) handleListProspects(w http.ResponseWriter, r *http.Request) {
	pws, err := s.st.ListAllProspects(300)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	items := make([]prospectDetail, 0, len(pws))
	for _, pw := range pws {
		d, err := s.buildDetail(pw)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		items = append(items, d)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *Server) handleGetProspect(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid prospect id"))
		return
	}
	pw, err := s.st.GetProspectWithBusiness(id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if pw == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("prospect %d not found", id))
		return
	}
	d, err := s.buildDetail(*pw)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) handleScreenshots(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	dirs := capture.SearchDirs(home, os.Getenv("XDG_PICTURES_DIR"), s.cfg.ScreenshotDir, nil)
	found, readDirs := capture.Discover(dirs, 16)
	type shotDTO struct {
		Path    string `json:"path"`
		Name    string `json:"name"`
		Dir     string `json:"dir"`
		Size    string `json:"size"`
		Bytes   int64  `json:"bytes"`
		ModTime string `json:"mod_time"`
		Dims    string `json:"dims"`
		Width   int    `json:"width"`
		Height  int    `json:"height"`
	}
	out := make([]shotDTO, 0, len(found))
	for _, c := range found {
		wPx, hPx, _ := clip.ProbeImageDimensions(r.Context(), s.cfg.FFmpegPath, c.Path)
		c.Width, c.Height = wPx, hPx
		out = append(out, shotDTO{
			Path:    c.Path,
			Name:    c.Name,
			Dir:     c.Dir,
			Size:    capture.FormatSize(c.Bytes),
			Bytes:   c.Bytes,
			ModTime: c.ModTime.Format("15:04"),
			Dims:    c.Dims(),
			Width:   c.Width,
			Height:  c.Height,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dirs":  readDirs,
		"items": out,
	})
}

func (s *Server) handleUploadShot(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid multipart upload: %w", err))
		return
	}
	prospectID, _ := strconv.ParseInt(r.FormValue("prospect_id"), 10, 64)
	kind := strings.TrimSpace(r.FormValue("kind"))
	if prospectID <= 0 || (kind != capture.KindAI && kind != capture.KindPage) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("prospect_id and kind (ai|page) are required"))
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("file is required: %w", err))
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(hdr.Filename))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp":
	default:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("unsupported image extension %q; use .png, .jpg, .jpeg or .webp", ext))
		return
	}
	if err := os.MkdirAll(s.cfg.ScreenshotDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	today := s.st.FormatDate(time.Now())
	dest := filepath.Join(s.cfg.ScreenshotDir, capture.DestName(prospectID, kind, today, "upload"+ext))
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	n, err := io.Copy(out, io.LimitReader(file, 20<<20))
	_ = out.Close()
	if err != nil {
		_ = os.Remove(dest)
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if n < 20*1024 {
		_ = os.Remove(dest)
		writeErr(w, http.StatusBadRequest, fmt.Errorf("image is %d bytes; minimum is 20 KiB", n))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path": dest,
		"size": capture.FormatSize(n),
	})
}

func (s *Server) handleFind(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Category string `json:"category"`
		Area     string `json:"area"`
		Limit    int    `json:"limit"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	req.Category = strings.TrimSpace(req.Category)
	req.Area = strings.TrimSpace(req.Area)
	if req.Category == "" || req.Area == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("category and area are required"))
		return
	}
	if req.Limit <= 0 {
		req.Limit = 20
	}
	if req.Limit > 200 {
		req.Limit = 200
	}
	if strings.TrimSpace(s.cfg.ScraperPath) == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("scraper_path is not configured"))
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	runID, err := s.st.StartRun("find", fmt.Sprintf("--category %q --area %q --limit %d", req.Category, req.Area, req.Limit))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	runDir := filepath.Join(s.cfg.RunsDir(), strconv.FormatInt(runID, 10))
	queriesPath := filepath.Join(runDir, "queries.txt")
	resultsPath := filepath.Join(runDir, "results.jsonl")
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if err := os.WriteFile(queriesPath, []byte(fmt.Sprintf("%s in %s\n", req.Category, req.Area)), 0o644); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	rc := scraper.RunConfig{
		BinaryPath:  s.cfg.ScraperPath,
		RunDir:      runDir,
		QueriesPath: queriesPath,
		ResultsPath: resultsPath,
		Depth:       s.cfg.ScraperDepth,
		Concurrency: s.cfg.ScraperConcurrency,
	}
	if err := scraper.Run(r.Context(), rc, nil); err != nil {
		_ = s.st.FinishRun(runID, "error: "+err.Error())
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	f, err := os.Open(resultsPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	defer f.Close()
	entries, badLines, err := scraper.ParseJSONL(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	total, newBiz, created, noWeb := 0, 0, 0, 0
	for _, e := range entries {
		total++
		if e.Website == "" {
			noWeb++
		}
		cat := e.Category
		if strings.TrimSpace(cat) == "" {
			cat = req.Category
		}
		up, err := s.st.UpsertBusinessAndProspect(store.Business{
			PlaceID:     e.PlaceID,
			DataID:      e.DataID,
			CID:         e.CID,
			Name:        e.Name,
			Category:    cat,
			Area:        req.Area,
			Address:     e.Address,
			Phone:       e.Phone,
			Website:     e.Website,
			WebsiteHost: e.WebsiteHost,
			Rating:      e.Rating,
			ReviewCount: e.ReviewCount,
			Latitude:    e.Latitude,
			Longitude:   e.Longitude,
			RunID:       &runID,
		}, created < req.Limit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		if up.BusinessCreated {
			newBiz++
		}
		if up.ProspectCreated {
			created++
		}
	}
	summary := fmt.Sprintf("businesses %d, new %d, prospects %d, no_website %d, bad_lines %d",
		total, newBiz, created, noWeb, badLines)
	_ = s.st.FinishRun(runID, summary)
	writeJSON(w, http.StatusOK, map[string]any{"summary": "find: " + summary})
}

func (s *Server) handleEnrich(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Limit int `json:"limit"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Limit <= 0 || req.Limit > 100 {
		req.Limit = 25
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	runID, _ := s.st.StartRun("enrich", fmt.Sprintf("--limit %d", req.Limit))
	cutoff := s.st.FormatTime(time.Now().Add(-7 * 24 * time.Hour))
	prospects, err := s.st.ListEnrichableProspects(cutoff, req.Limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	fetcher := enrich.NewFetcher(s.cfg.UnsubscribeAddress)
	sites, found, patterns, failed, addrs := 0, 0, 0, 0, 0
	for _, pw := range prospects {
		sites++
		res := fetcher.FetchSite(r.Context(), pw.Business.Website)
		if len(res.Addresses) > 0 {
			primIdx := enrich.SelectPrimaryIndex(res.Addresses, pw.Business.WebsiteHost)
			for i, a := range res.Addresses {
				if _, ins, err := s.st.InsertContact(store.Contact{
					ProspectID: pw.Prospect.ID,
					Email:      a.Email,
					Source:     a.Source,
					PageURL:    a.PageURL,
					IsPrimary:  i == primIdx,
				}); err == nil && ins {
					addrs++
				}
			}
			_ = s.st.UpdateProspectState(pw.Prospect.ID, "enriched", "")
			found++
			continue
		}
		if !res.FetchedAny {
			note := res.LastErrNote
			if note == "" {
				note = "site_unreachable"
			}
			_ = s.st.UpdateProspectState(pw.Prospect.ID, "enrich_failed", note)
			failed++
			continue
		}
		pats := enrich.GeneratePatterns(pw.Business.WebsiteHost)
		if len(pats) == 0 {
			_ = s.st.UpdateProspectState(pw.Prospect.ID, "enrich_failed", "no_address_found")
			failed++
			continue
		}
		for _, p := range pats {
			if _, ins, err := s.st.InsertContact(store.Contact{
				ProspectID: pw.Prospect.ID,
				Email:      p.Email,
				Source:     "pattern",
				Pattern:    p.Pattern,
			}); err == nil && ins {
				addrs++
			}
		}
		_ = s.st.UpdateProspectState(pw.Prospect.ID, "enriched", "")
		patterns++
	}
	summary := fmt.Sprintf("sites %d, found %d, patterns %d, failed %d, addresses %d", sites, found, patterns, failed, addrs)
	_ = s.st.FinishRun(runID, summary)
	writeJSON(w, http.StatusOK, map[string]any{"summary": "enrich: " + summary})
}

func (s *Server) handleVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Limit int `json:"limit"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Limit <= 0 || req.Limit > 100 {
		req.Limit = 25
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	probeFrom := ""
	if p := s.cfg.Active(); p != nil {
		probeFrom = p.FromAddress
	}
	runID, _ := s.st.StartRun("verify", fmt.Sprintf("--limit %d", req.Limit))
	contacts, err := s.st.ListUnverifiedContacts(req.Limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	protectedSet := map[string]bool{}
	for _, d := range s.cfg.ProtectedDomains {
		protectedSet[strings.ToLower(strings.TrimSpace(d))] = true
	}
	mxCache := verify.NewMXCache(nil)
	checked, valid, risky, invalid, unknown, blocked := 0, 0, 0, 0, 0, 0
	consecBlocked := 0
	port25Blocked := false
	affected := map[int64]bool{}
	record := func(c store.Contact, stStr, note, mxHost string) {
		_ = s.st.UpdateContactVerification(c.ID, stStr, note, mxHost)
		affected[c.ProspectID] = true
		checked++
		switch stStr {
		case "valid":
			valid++
		case "risky":
			risky++
		case "invalid":
			invalid++
		case "unknown":
			unknown++
		case "blocked":
			blocked++
		}
	}
	for _, c := range contacts {
		if sup, _ := s.st.IsSuppressed(c.Email); sup {
			_ = s.st.UpdateProspectState(c.ProspectID, "suppressed", "contact on suppression list")
			record(c, "blocked", "suppressed", "")
			continue
		}
		_, dom, ok := verify.CheckSyntax(c.Email)
		if !ok {
			record(c, "invalid", "syntax", "")
			continue
		}
		if protectedSet[dom] {
			record(c, "blocked", "protected_domain", "")
			continue
		}
		mx := mxCache.Lookup(r.Context(), dom)
		if mx.Status == "invalid" {
			record(c, "invalid", mx.Note, "")
			continue
		}
		if port25Blocked {
			record(c, "risky", "mx_only_port25_blocked", mx.Host)
			continue
		}
		pr := verify.ProbeSMTP(r.Context(), net.JoinHostPort(mx.Host, "25"), nil, probeFrom, c.Email)
		if pr.Status == "blocked" {
			consecBlocked++
			if consecBlocked >= 3 {
				port25Blocked = true
			}
		} else {
			consecBlocked = 0
		}
		record(c, pr.Status, pr.Note, mx.Host)
	}
	for pid := range affected {
		_ = s.st.RefreshProspectAfterVerification(pid)
	}
	summary := fmt.Sprintf("checked %d, valid %d, risky %d, invalid %d, unknown %d, blocked %d",
		checked, valid, risky, invalid, unknown, blocked)
	_ = s.st.FinishRun(runID, summary)
	warn := ""
	if port25Blocked {
		warn = "port 25 is blocked on this network; addresses are marked risky, not valid, until a probe succeeds"
	}
	writeJSON(w, http.StatusOK, map[string]any{"summary": "verify: " + summary, "warning": warn})
}

func (s *Server) handleTrack(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DryRun  bool   `json:"dry_run"`
		Profile string `json:"profile"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	var profiles []config.Profile
	if req.Profile != "" {
		p, err := s.cfg.ProfileByName(req.Profile)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		profiles = []config.Profile{*p}
	} else {
		for _, p := range s.cfg.Profiles {
			if strings.TrimSpace(p.IMAPHost) != "" && p.IMAPPassword() != "" {
				profiles = append(profiles, p)
			}
		}
	}
	if len(profiles) == 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("no profile has IMAP host and password env configured"))
		return
	}
	since := time.Now().In(s.cfg.Location()).AddDate(0, 0, -7)
	unseen, matched, unsub := 0, 0, 0
	for _, p := range profiles {
		u, msgs, err := track.FetchUnseen(p.IMAPHost, p.IMAPPort, p.SMTPUsername, p.IMAPPassword(), p.IMAPMailbox, since, req.DryRun)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		unseen += u
		if req.DryRun {
			continue
		}
		for _, m := range msgs {
			var pid int64
			var sendID *int64
			for _, scope := range []string{p.Name, ""} {
				if m.InReplyTo != "" {
					if snd, _ := s.st.FindSendByMessageID(m.InReplyTo, scope); snd != nil {
						id := snd.ID
						pid, sendID = snd.ProspectID, &id
						break
					}
				}
			}
			if pid == 0 && m.FromAddress != "" {
				pid, _ = s.st.FindProspectByContactEmail(m.FromAddress)
			}
			if pid == 0 {
				continue
			}
			cls := track.Classify(m)
			recAt := m.ReceivedAt
			if recAt.IsZero() {
				recAt = time.Now()
			}
			if ins, _ := s.st.InsertReplyAndStop(store.Reply{
				ProspectID:  pid,
				SendID:      sendID,
				MessageID:   m.MessageID,
				InReplyTo:   m.InReplyTo,
				FromAddress: m.FromAddress,
				Subject:     m.Subject,
				ReceivedAt:  s.st.FormatTime(recAt),
				Snippet:     track.Snippet(m.Body, 240),
				IsAuto:      cls.IsAuto,
				Kind:        cls.Kind,
			}); ins {
				matched++
				if cls.Kind == "unsubscribe" {
					unsub++
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"summary": fmt.Sprintf("track: unseen %d, matched %d, unsubscribed %d", unseen, matched, unsub),
	})
}

func (s *Server) handleSuppress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email  string `json:"email"`
		Reason string `json:"reason"`
		Note   string `json:"note"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	if email == "" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("email is required"))
		return
	}
	added, err := s.st.AddSuppression(email, req.Reason, req.Note)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"email": email, "added": added})
}

func (s *Server) handleSaveEvidence(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid prospect id"))
		return
	}
	var req struct {
		Query        string `json:"query"`
		Assistants   string `json:"assistants"`
		Seen         bool   `json:"seen"`
		Rivals       string `json:"rivals"`
		PageURL      string `json:"page_url"`
		Why          string `json:"why"`
		AIShotPath   string `json:"ai_shot_path"`
		PageShotPath string `json:"page_shot_path"`
		RenderClip   bool   `json:"render_clip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	pw, err := s.st.GetProspectWithBusiness(id)
	if err != nil || pw == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("prospect %d not found", id))
		return
	}

	today := s.st.FormatDate(time.Now())
	aiPath := strings.TrimSpace(req.AIShotPath)
	pagePath := strings.TrimSpace(req.PageShotPath)
	if !req.Seen {
		if aiPath != "" && filepath.Dir(aiPath) != s.cfg.ScreenshotDir {
			if copied, err := capture.CopyShot(aiPath, s.cfg.ScreenshotDir, id, capture.KindAI, today); err == nil {
				aiPath = copied
			}
		}
		if pagePath != "" && filepath.Dir(pagePath) != s.cfg.ScreenshotDir {
			if copied, err := capture.CopyShot(pagePath, s.cfg.ScreenshotDir, id, capture.KindPage, today); err == nil {
				pagePath = copied
			}
		}
	}

	ev := store.Evidence{
		ProspectID:   id,
		Query:        strings.TrimSpace(req.Query),
		Assistants:   strings.TrimSpace(req.Assistants),
		Seen:         req.Seen,
		Rivals:       strings.TrimSpace(req.Rivals),
		PageURL:      strings.TrimSpace(req.PageURL),
		Why:          strings.TrimSpace(req.Why),
		AIShotPath:   aiPath,
		PageShotPath: pagePath,
	}
	if err := write.ValidateEvidence(&ev, pw.Business.WebsiteHost); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if _, err := s.st.UpsertEvidence(ev); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	clipMsg := ""
	if req.RenderClip && !req.Seen {
		msg, err := s.renderClipFor(r.Context(), id)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		clipMsg = msg
	}

	detail, _ := s.buildDetail(*pw)
	writeJSON(w, http.StatusOK, map[string]any{
		"detail":  detail,
		"summary": clipMsg,
	})
}

func (s *Server) handleRenderClip(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid prospect id"))
		return
	}
	summary, err := s.renderClipFor(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	pw, _ := s.st.GetProspectWithBusiness(id)
	detail, _ := s.buildDetail(*pw)
	writeJSON(w, http.StatusOK, map[string]any{
		"detail":  detail,
		"summary": summary,
	})
}

func (s *Server) renderClipFor(ctx context.Context, prospectID int64) (string, error) {
	pw, err := s.st.GetProspectWithBusiness(prospectID)
	if err != nil || pw == nil {
		return "", fmt.Errorf("prospect %d not found", prospectID)
	}
	ev, err := s.st.GetEvidenceByProspect(prospectID)
	if err != nil {
		return "", err
	}
	fromName := ""
	if p := s.cfg.Active(); p != nil {
		fromName = p.FromName
	}
	plan, err := clip.BuildPlan(clip.PlanInput{
		ProspectID:    prospectID,
		Business:      pw.Business,
		Evidence:      ev,
		FromName:      fromName,
		AgencyName:    s.cfg.AgencyName(),
		AgencyContact: s.cfg.AgencyContact(),
		OutDir:        s.cfg.ClipOutDir,
		PublicBaseURL: s.cfg.ClipPublicBaseURL,
	})
	if err != nil {
		return "", err
	}
	res, err := clip.Render(ctx, clip.RenderInput{
		Plan:       plan,
		FFmpegPath: s.cfg.FFmpegPath,
		FontPath:   s.cfg.ClipFontPath,
		OutDir:     s.cfg.ClipOutDir,
	})
	if err != nil {
		_, _ = s.st.InsertClip(store.Clip{
			ProspectID: prospectID,
			EvidenceID: ev.ID,
			MP4Path:    plan.MP4Path,
			State:      "failed",
			Error:      err.Error(),
		})
		return "", err
	}
	if _, err := s.st.InsertClip(store.Clip{
		ProspectID:    prospectID,
		EvidenceID:    ev.ID,
		MP4Path:       res.MP4Path,
		GIFPath:       res.GIFPath,
		PosterPath:    res.PosterPath,
		MP4URL:        plan.MP4URL,
		GIFURL:        plan.GIFURL,
		PosterURL:     plan.PosterURL,
		GIFBytes:      res.GIFBytes,
		State:         "rendered",
		DurationMS:    res.DurationMS,
		Width:         res.Width,
		Height:        res.Height,
		FFmpegVersion: res.FFmpegVersion,
		RenderedAt:    s.st.Now(),
	}); err != nil {
		return "", err
	}
	return fmt.Sprintf("clip: mp4 %.1fs %dx%d, gif %d KB", float64(res.DurationMS)/1000.0, res.Width, res.Height, (res.GIFBytes+1023)/1024), nil
}

func (s *Server) handleWriteDraft(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid prospect id"))
		return
	}
	var req struct {
		Mode string `json:"mode"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	if mode == "" {
		mode = strings.ToLower(s.cfg.WriterMode)
	}
	if mode != "llm" && mode != "template" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("mode must be llm or template"))
		return
	}

	pw, err := s.st.GetProspectWithBusiness(id)
	if err != nil || pw == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("prospect %d not found", id))
		return
	}
	contact, _ := s.st.GetPrimaryContact(id)
	if contact == nil {
		writeErr(w, http.StatusBadRequest, &config.RefusedError{Reason: fmt.Sprintf("prospect %d has no contact email yet; run enrich first", id)})
		return
	}
	ev, _ := s.st.GetEvidenceByProspect(id)
	if ev == nil {
		writeErr(w, http.StatusBadRequest, &config.RefusedError{Reason: fmt.Sprintf("prospect %d has no evidence row; save evidence first", id)})
		return
	}
	if ev.Seen {
		writeErr(w, http.StatusBadRequest, &config.RefusedError{Reason: fmt.Sprintf("prospect %d already appears in that answer; the pitch would be false", id)})
		return
	}

	fromName := ""
	if p := s.cfg.Active(); p != nil {
		fromName = p.FromName
	}
	rec := write.BuildRecord(pw.Business, *ev, fromName, s.cfg.AgencyName(), s.cfg.AgencyContact())

	var raw string
	modelUsed := ""
	if mode == "template" {
		tmplPath := s.cfg.TemplatePath()
		if _, err := os.Stat(tmplPath); err != nil {
			tmplPath = ""
		}
		tmpl, err := write.LoadTemplate(tmplPath)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		raw, err = write.RenderTemplate(tmpl, rec)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	} else {
		client := write.NewLLMClient(s.cfg.LLMBaseURL, s.cfg.LLMModel, s.cfg.LLMAPIKey(), s.cfg.LLMTimeoutSeconds)
		if err := client.CheckModel(r.Context()); err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		userJSON, err := write.BuildUserJSON(rec)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		raw, err = client.Complete(r.Context(), userJSON)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		modelUsed = s.cfg.LLMModel
	}

	checked, _, err := write.CheckAndNormalize(raw, rec, ev.Seen)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	finalBody := checked.Body
	if cl, _ := s.st.GetLatestClip(id); cl != nil && cl.State == "rendered" && cl.MP4URL != "" && cl.GIFURL != "" {
		finalBody = write.AppendClipBlock(finalBody, cl.GIFURL, cl.MP4URL)
	}

	saved, err := s.st.SaveNewDraft(store.Draft{
		ProspectID: id,
		ContactID:  contact.ID,
		Mode:       mode,
		Model:      modelUsed,
		Grounding:  "pass",
		Words:      checked.Words,
		Subject:    checked.Subject,
		Body:       finalBody,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	pw, _ = s.st.GetProspectWithBusiness(id)
	detail, _ := s.buildDetail(*pw)
	writeJSON(w, http.StatusOK, map[string]any{
		"draft":  saved,
		"detail": detail,
	})
}

func (s *Server) handleEditDraft(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid prospect id"))
		return
	}
	var req struct {
		Subject string `json:"subject"`
		Body    string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	pw, err := s.st.GetProspectWithBusiness(id)
	if err != nil || pw == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("prospect %d not found", id))
		return
	}
	ev, _ := s.st.GetEvidenceByProspect(id)
	if ev == nil {
		writeErr(w, http.StatusBadRequest, &config.RefusedError{Reason: "no evidence row for prospect"})
		return
	}
	prev, _ := s.st.GetLatestDraft(id)
	if prev == nil {
		writeErr(w, http.StatusBadRequest, &config.RefusedError{Reason: "no existing draft to edit"})
		return
	}
	fromName := ""
	if p := s.cfg.Active(); p != nil {
		fromName = p.FromName
	}
	rec := write.BuildRecord(pw.Business, *ev, fromName, s.cfg.AgencyName(), s.cfg.AgencyContact())
	raw := "Subject: " + strings.TrimSpace(req.Subject) + "\n\n" + strings.TrimSpace(req.Body)
	checked, _, err := write.CheckAndNormalize(raw, rec, ev.Seen)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	updated, err := s.st.SaveEditedDraft(*prev, checked.Subject, checked.Body, checked.Words, "pass")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	pw, _ = s.st.GetProspectWithBusiness(id)
	detail, _ := s.buildDetail(*pw)
	writeJSON(w, http.StatusOK, map[string]any{
		"draft":  updated,
		"detail": detail,
	})
}

func (s *Server) handleDecideDraft(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid prospect id"))
		return
	}
	var req struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if req.State != "approved" && req.State != "skipped" {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("state must be approved or skipped"))
		return
	}
	dr, _ := s.st.GetLatestDraft(id)
	if dr == nil {
		writeErr(w, http.StatusBadRequest, &config.RefusedError{Reason: "no draft exists for prospect"})
		return
	}
	if err := s.st.DecideDraft(dr.ID, id, req.State); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	pw, _ := s.st.GetProspectWithBusiness(id)
	detail, _ := s.buildDetail(*pw)
	writeJSON(w, http.StatusOK, map[string]any{"detail": detail})
}

func (s *Server) handleSend(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid prospect id"))
		return
	}
	var req struct {
		Profile            string `json:"profile"`
		Live               bool   `json:"live"`
		AllowPrimaryDomain bool   `json:"allow_primary_domain"`
		Confirmation       string `json:"confirmation"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}

	prof, err := s.cfg.ProfileByName(req.Profile)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	pw, err := s.st.GetProspectWithBusiness(id)
	if err != nil || pw == nil {
		writeErr(w, http.StatusNotFound, fmt.Errorf("prospect %d not found", id))
		return
	}
	contact, _ := s.st.GetPrimaryContact(id)
	draftRec, _ := s.st.GetLatestDraft(id)
	clipRec, _ := s.st.GetLatestClip(id)

	var pm *send.PreparedMessage
	if draftRec != nil && contact != nil {
		pm, err = send.PrepareMessage(s.cfg, *prof, pw.Business.Name, contact.Email, pw.Business.WebsiteHost, draftRec.Subject, draftRec.Body, clipRec)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
	}

	now := time.Now().In(s.cfg.Location())
	out := send.CheckGuards(send.GuardInput{
		Config:             s.cfg,
		Profile:            *prof,
		Store:              s.st,
		Now:                now,
		Prospect:           pw.Prospect,
		Business:           pw.Business,
		Contact:            contact,
		Draft:              draftRec,
		Live:               req.Live,
		AllowPrimaryDomain: req.AllowPrimaryDomain,
		ConfirmIn:          strings.NewReader(req.Confirmation + "\n"),
	})

	if out.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{
			"mode":       "dry_run",
			"profile":    pm.ProfileName,
			"from":       fmt.Sprintf("%s <%s>", pm.FromName, pm.FromAddress),
			"reply_to":   pm.ReplyTo,
			"to":         fmt.Sprintf("%s <%s>", pm.ToName, pm.ToAddress),
			"subject":    pm.Subject,
			"message_id": pm.MessageID,
			"clip":       pm.ClipMP4URL,
			"size_kb":    (pm.SizeBytes + 1023) / 1024,
			"plain_body": pm.PlainBody,
			"html_body":  pm.HTMLBody,
		})
		return
	}
	if out.Err != nil {
		writeErr(w, http.StatusBadRequest, out.Err)
		return
	}

	actualID, err := send.SendOne(r.Context(), *prof, pm)
	if err != nil {
		cid := contact.ID
		_ = s.st.InsertSendAttempt(store.SendAttempt{
			ProspectID: pw.Prospect.ID,
			ContactID:  &cid,
			At:         now.Format(time.RFC3339),
			Mode:       "live",
			Outcome:    "error",
			Detail:     err.Error(),
		})
		writeErr(w, http.StatusBadGateway, err)
		return
	}

	sentAt := time.Now().In(s.cfg.Location())
	if _, err := s.st.RecordLiveSend(store.Send{
		ProspectID:      pw.Prospect.ID,
		ContactID:       contact.ID,
		DraftID:         draftRec.ID,
		MessageID:       actualID,
		Profile:         prof.Name,
		FromAddress:     prof.FromAddress,
		ReplyTo:         pm.ReplyTo,
		ToAddress:       contact.Email,
		RecipientDomain: pm.RecipientDomain,
		SiteHost:        pm.SiteHost,
		CapCounted:      out.CapCounted,
		SentOn:          sentAt.Format("2006-01-02"),
		SentAt:          sentAt.Format(time.RFC3339),
		SMTPResponse:    "250 OK",
	}); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}

	pw, _ = s.st.GetProspectWithBusiness(id)
	detail, _ := s.buildDetail(*pw)
	writeJSON(w, http.StatusOK, map[string]any{
		"mode":       "live",
		"message_id": actualID,
		"to":         contact.Email,
		"detail":     detail,
	})
}

func (s *Server) handleClipMedia(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	cl, err := s.st.GetLatestClip(id)
	if err != nil || cl == nil {
		http.NotFound(w, r)
		return
	}
	var path string
	switch r.PathValue("kind") {
	case "mp4":
		path = cl.MP4Path
	case "gif":
		path = cl.GIFPath
	case "poster":
		path = cl.PosterPath
	default:
		http.NotFound(w, r)
		return
	}
	if path == "" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, path)
}

func (s *Server) handleShotMedia(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.URL.Query().Get("path"))
	if raw == "" {
		http.NotFound(w, r)
		return
	}
	abs, err := filepath.Abs(raw)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ext := strings.ToLower(filepath.Ext(abs))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp":
	default:
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	// Restrict served images to screenshot search dirs or configured screenshot_dir.
	home, _ := os.UserHomeDir()
	allowed := append(capture.SearchDirs(home, os.Getenv("XDG_PICTURES_DIR"), "", nil), s.cfg.ScreenshotDir)
	ok := false
	for _, dir := range allowed {
		if dir == "" {
			continue
		}
		if dirAbs, err := filepath.Abs(dir); err == nil && filepath.Dir(abs) == dirAbs {
			ok = true
			break
		}
	}
	if !ok {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	http.ServeFile(w, r, abs)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]any{"error": err.Error()})
}
