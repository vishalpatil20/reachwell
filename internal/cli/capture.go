package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/vishalpatil20/reachwell/internal/capture"
	"github.com/vishalpatil20/reachwell/internal/clip"
	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
	"github.com/vishalpatil20/reachwell/internal/write"
)

type captureOpts struct {
	prospectID int64
	query      string
	assistants string
	seen       string
	rivals     string
	pageURL    string
	why        string
	aiShot     string
	pageShot   string
	assumeYes  bool
	dirs       []string
}

func newCaptureCmd(flags *rootFlags) *cobra.Command {
	o := &captureOpts{}

	cmd := &cobra.Command{
		Use:   "capture",
		Short: "One command for the evidence step: ask the facts, pick your two screenshots, write evidence, preflight and render the clip",
		Long: `Record the AI-visibility finding for one prospect and render its clip in one pass.

Take the two screenshots yourself first, exactly as before: ask ChatGPT or
Perplexity the question, capture the answer, open the prospect's page, capture
that. Reachwell never drives a browser and never writes down what an assistant
said, because a clip has to show what you actually saw.

Everything after the screenshots is this one command. It finds the images in
~/Pictures/Screenshots and ~/Pictures, copies the two you pick into the data
directory, asks the facts only you can supply, writes the evidence row, runs the
clip preflight, and renders the MP4, the GIF and the poster frame.

Every question takes a flag instead, so the same command scripts. With --yes no
question is asked: anything that is a claim about the world has to be passed as
a flag, and only the screenshots are inferred from the two newest files.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			err := runCapture(flags, o)
			if errors.Is(err, capture.ErrNoInput) {
				return newUsageError("stdin ended before a question was answered; run this in a terminal, or pass every value as a flag with --yes")
			}
			return err
		},
	}

	cmd.Flags().Int64Var(&o.prospectID, "prospect", 0, "prospect ID (asks for one when omitted)")
	cmd.Flags().StringVar(&o.query, "query", "", "the question you asked the assistant")
	cmd.Flags().StringVar(&o.assistants, "assistants", "", "comma-separated: chatgpt, perplexity, gemini, copilot, google-ai-overviews")
	cmd.Flags().StringVar(&o.seen, "seen", "", "whether the business appeared in the answer: no or yes")
	cmd.Flags().StringVar(&o.rivals, "rivals", "", "businesses the answer named instead")
	cmd.Flags().StringVar(&o.pageURL, "page", "", "URL of the page on the prospect's own site")
	cmd.Flags().StringVar(&o.why, "why", "", "one sentence, your own words, on why they were missed")
	cmd.Flags().StringVar(&o.aiShot, "ai-shot", "", "screenshot of the assistant's answer")
	cmd.Flags().StringVar(&o.pageShot, "page-shot", "", "screenshot of the prospect's page")
	cmd.Flags().BoolVar(&o.assumeYes, "yes", false, "ask nothing: take the flags, and the two newest screenshots")
	cmd.Flags().StringSliceVar(&o.dirs, "dir", nil, "extra directory to look in for screenshots")
	return cmd
}

func runCapture(flags *rootFlags, o *captureOpts) error {
	cfg, st, err := loadConfigAndStore(flags)
	if err != nil {
		return err
	}
	defer st.Close()

	interactive := !o.assumeYes
	pr := capture.NewPrompter(os.Stdin, os.Stderr)

	prospectID := o.prospectID
	if prospectID <= 0 {
		if !interactive {
			return newUsageError("--prospect is required with --yes")
		}
		prospectID, err = chooseProspect(pr, st)
		if err != nil {
			return err
		}
	}

	pw, err := st.GetProspectWithBusiness(prospectID)
	if err != nil {
		return err
	}
	if pw == nil {
		return newRefusedError("prospect %d not found", prospectID)
	}
	existing, err := st.GetEvidenceByProspect(prospectID)
	if err != nil {
		return err
	}

	fmt.Printf("capture: prospect %d  %s · %s · %s\n",
		prospectID, pw.Business.Name, pw.Business.Category, pw.Business.Area)

	ev, err := resolveFinding(pr, pw, existing, o, interactive)
	if err != nil {
		return err
	}

	if ev.Seen {
		if _, err := st.UpsertEvidence(ev); err != nil {
			return err
		}
		fmt.Printf("evidence: prospect %d, seen yes, not usable\n", prospectID)
		fmt.Println("capture: no clip. They already appear in the answer, so the video would assert something false.")
		fmt.Printf("capture: move on to the next prospect: reachwell capture\n")
		return nil
	}

	aiPath, pagePath, err := resolveShots(cfg, pr, pw, existing, o, interactive)
	if err != nil {
		return err
	}
	ev.AIShotPath = aiPath
	ev.PageShotPath = pagePath

	if err := write.ValidateEvidence(&ev, pw.Business.WebsiteHost); err != nil {
		return err
	}
	if _, err := st.UpsertEvidence(ev); err != nil {
		return err
	}

	stored, err := st.GetEvidenceByProspect(prospectID)
	if err != nil {
		return err
	}
	rivals := countRivals(ev.Rivals)
	capturedDate := time.Now().In(cfg.Location()).Format("2006-01-02")
	if stored != nil && len(stored.CapturedAt) >= 10 {
		capturedDate = stored.CapturedAt[:10]
	}
	fmt.Printf("evidence: prospect %d, seen no, rivals %d, captured %s\n", prospectID, rivals, capturedDate)

	fmt.Fprintf(os.Stderr, "\n  3/4  preflight\n")
	check := clip.Check(context.Background(), prospectID, stored, cfg.FFmpegPath, cfg.ClipFontPath, cfg.ClipOutDir)
	printCheckRows(os.Stderr, prospectID, check)
	if len(check.Missing) > 0 {
		return newRefusedError(
			"clip preflight missing: %s. The evidence is saved; fix the line above and run `reachwell capture --prospect %d` again, which keeps the answers you just gave",
			strings.Join(check.Missing, ", "), prospectID)
	}

	fmt.Fprintf(os.Stderr, "\n  4/4  render\n")
	plan, res, err := renderClipFor(cfg, st, pw, stored)
	if err != nil {
		return err
	}
	for _, p := range []string{res.MP4Path, res.GIFPath, res.PosterPath} {
		if fi, statErr := os.Stat(p); statErr != nil || fi.Size() == 0 {
			return newRefusedError("render reported success but %s is missing or empty", p)
		}
	}

	fmt.Printf("clip: %s\n", clipSummary(res, prospectID))
	fmt.Printf("clip: files %s %s %s\n", res.MP4Path, res.GIFPath, res.PosterPath)
	if plan.MP4URL != "" {
		fmt.Printf("clip: urls %s %s %s\n", plan.MP4URL, plan.GIFURL, plan.PosterURL)
	} else {
		fmt.Println("clip: no urls yet; set clip_public_base_url so the email can link the clip instead of attaching it")
	}

	if flags.jsonOutput {
		return printJSON(map[string]any{
			"prospect_id":    prospectID,
			"seen":           false,
			"usable":         true,
			"rivals":         rivals,
			"query":          ev.Query,
			"assistants":     ev.Assistants,
			"page_url":       ev.PageURL,
			"why":            ev.Why,
			"ai_shot_path":   ev.AIShotPath,
			"page_shot_path": ev.PageShotPath,
			"captured":       capturedDate,
			"mp4_path":       res.MP4Path,
			"gif_path":       res.GIFPath,
			"poster_path":    res.PosterPath,
			"mp4_url":        plan.MP4URL,
			"gif_url":        plan.GIFURL,
			"poster_url":     plan.PosterURL,
			"gif_bytes":      res.GIFBytes,
			"duration_ms":    res.DurationMS,
		})
	}

	fmt.Printf("next: reachwell write --prospect %d\n      reachwell review\n", prospectID)
	return nil
}

// chooseProspect offers the prospects that have no evidence yet, so the
// operator does not have to remember an ID.
func chooseProspect(pr *capture.Prompter, st *store.Store) (int64, error) {
	list, err := st.ListProspectsWithoutEvidence(20)
	if err != nil {
		return 0, err
	}
	if len(list) == 0 {
		return 0, newRefusedError("every prospect already has evidence; pass --prospect <id> to capture one again")
	}
	fmt.Fprintf(os.Stderr, "  0/4  which prospect\n")
	fmt.Fprintf(os.Stderr, "       without evidence yet:\n")
	for i, pw := range list {
		fmt.Fprintf(os.Stderr, "       %2d  %-5d %s · %s · %s\n",
			i+1, pw.Prospect.ID, pw.Business.Name, pw.Business.Category, pw.Business.Area)
	}
	idx, err := pr.Choose("which one", len(list), 0)
	if err != nil {
		return 0, err
	}
	return list[idx].Prospect.ID, nil
}

// resolveFinding asks the facts only the operator can supply and returns the
// evidence row, before any screenshot is touched. The "did they appear" answer
// comes first because a yes ends the run: there is nothing to film.
func resolveFinding(pr *capture.Prompter, pw *store.ProspectWithBusiness, existing *store.Evidence, o *captureOpts, interactive bool) (store.Evidence, error) {
	ev := store.Evidence{ProspectID: pw.Prospect.ID}
	name := strings.TrimSpace(pw.Business.Name)

	fmt.Fprintf(os.Stderr, "\n  1/4  the finding\n")

	// The one answer nothing can be inferred from.
	if strings.TrimSpace(o.seen) != "" {
		seen, err := parseSeen(o.seen)
		if err != nil {
			return ev, err
		}
		ev.Seen = seen
	} else {
		if !interactive {
			return ev, newUsageError("--seen is required with --yes")
		}
		answer, err := pr.AskValid(fmt.Sprintf("did %s appear in that answer? (y/n)", name), "", validYesNo)
		if err != nil {
			return ev, err
		}
		ev.Seen = strings.HasPrefix(strings.ToLower(answer), "y")
	}
	if ev.Seen {
		return ev, nil
	}

	defQuery := ""
	defPage := ""
	defWhy := ""
	defRivals := ""
	if existing != nil {
		defQuery = strings.TrimSpace(existing.Query)
		defPage = strings.TrimSpace(existing.PageURL)
		defWhy = strings.TrimSpace(existing.Why)
		defRivals = strings.TrimSpace(existing.Rivals)
	}
	if defQuery == "" {
		defQuery = suggestQuery(pw.Business.Category, pw.Business.Area)
	}
	if defPage == "" && strings.TrimSpace(pw.Business.WebsiteHost) != "" {
		defPage = "https://" + strings.TrimPrefix(strings.TrimSpace(pw.Business.WebsiteHost), "www.") + "/"
	}

	fields := []struct {
		dst      *string
		label    string
		flagName string
		value    string
		def      string
		validate func(string) error
	}{
		{&ev.Query, "what you asked the assistant (edit it if you typed something else)", "query", o.query, defQuery, nonEmpty("paste the question you asked")},
		{&ev.Assistants, "which assistants answered, comma separated (chatgpt, perplexity, gemini, copilot, google-ai-overviews)", "assistants", o.assistants, assistantsDefault(existing), validAssistants},
		{&ev.Rivals, "which businesses the answer named instead, comma separated", "rivals", o.rivals, defRivals, nonEmpty("name at least one business the answer did show")},
		{&ev.PageURL, "the page on their own site that the finding points at", "page", o.pageURL, defPage, pageValidator(pw.Business.WebsiteHost)},
		{&ev.Why, "one sentence, your own words, on why they were missed", "why", o.why, defWhy, validWhy},
	}
	for _, f := range fields {
		got, err := resolveField(pr, interactive, f.label, f.flagName, f.value, f.def, f.validate)
		if err != nil {
			return ev, err
		}
		*f.dst = got
	}
	return ev, nil
}

// resolveShots picks the two screenshots, copies them into the data directory,
// and returns their paths.
func resolveShots(cfg *config.Config, pr *capture.Prompter, pw *store.ProspectWithBusiness, existing *store.Evidence, o *captureOpts, interactive bool) (string, string, error) {
	prospectID := pw.Prospect.ID
	capturedDate := time.Now().In(cfg.Location()).Format("2006-01-02")

	fmt.Fprintf(os.Stderr, "\n  2/4  screenshots\n")

	// Flags win over everything.
	if strings.TrimSpace(o.aiShot) != "" || strings.TrimSpace(o.pageShot) != "" {
		if strings.TrimSpace(o.aiShot) == "" || strings.TrimSpace(o.pageShot) == "" {
			return "", "", newUsageError("--ai-shot and --page-shot go together")
		}
		return copyShots(cfg, prospectID, o.aiShot, o.pageShot, capturedDate)
	}

	// A rerun after a failed preflight or render should not cost the picking again.
	if interactive && existing != nil && fileExists(existing.AIShotPath) && fileExists(existing.PageShotPath) {
		reuse, err := pr.Confirm("keep the two screenshots from the last capture", true)
		if err != nil {
			return "", "", err
		}
		if reuse {
			return existing.AIShotPath, existing.PageShotPath, nil
		}
	}

	dirs := capture.SearchDirs(homeDir(), os.Getenv("XDG_PICTURES_DIR"), cfg.ScreenshotDir, o.dirs)
	cands, read := capture.Discover(dirs, 8)
	if len(read) == 0 {
		return "", "", newRefusedError("no screenshot folder found: looked for ~/Pictures/Screenshots, ~/Pictures, ~/Screenshots and ~/Desktop. Take the two screenshots, or pass --ai-shot and --page-shot")
	}
	if len(cands) == 0 {
		return "", "", newRefusedError("no images in %s. Take the two screenshots, or pass --ai-shot and --page-shot", shortenList(read))
	}
	probeDims(cfg, cands)

	if !interactive {
		if len(cands) < 2 {
			return "", "", newRefusedError("only one image in %s; --yes needs two, or pass --ai-shot and --page-shot", shortenList(read))
		}
		// He captures the answer first and the page second, so the newest file is
		// the page shot.
		fmt.Fprintf(os.Stderr, "       taking the two newest: answer %s, page %s\n", cands[1].Name, cands[0].Name)
		return copyShots(cfg, prospectID, cands[1].Path, cands[0].Path, capturedDate)
	}

	fmt.Fprintf(os.Stderr, "       looked in %s\n", shortenList(read))
	for i, c := range cands {
		fmt.Fprintf(os.Stderr, "       %2d  %-44s %s  %-12s %s\n",
			i+1, truncate(c.Name, 44), c.ModTime.Format("15:04"), c.Dims(), capture.FormatSize(c.Bytes))
	}

	aiDef := 0
	pageDef := 0
	if len(cands) > 1 {
		aiDef, pageDef = 1, 0
	}
	aiIdx, err := pickShot(pr, "which one shows the assistant's answer", cands, aiDef, -1)
	if err != nil {
		return "", "", err
	}
	pageIdx, err := pickShot(pr, fmt.Sprintf("which one shows %s's own page", pw.Business.Name), cands, pageDef, aiIdx)
	if err != nil {
		return "", "", err
	}
	return copyShots(cfg, prospectID, cands[aiIdx].Path, cands[pageIdx].Path, capturedDate)
}

// pickShot asks for one screenshot and re-asks while the answer is unusable,
// which is faster than discovering at render time that a shot is 640 px wide.
func pickShot(pr *capture.Prompter, label string, cands []capture.Candidate, def, avoid int) (int, error) {
	for attempt := 0; attempt < 20; attempt++ {
		idx, err := pr.Choose(label, len(cands), def)
		if err != nil {
			return 0, err
		}
		if idx == avoid {
			fmt.Fprintf(os.Stderr, "       that is the same file as the other shot; pick a different one\n")
			continue
		}
		c := cands[idx]
		if c.Width > 0 && c.Height > 0 && (c.Width < clip.MinShotDim || c.Height < clip.MinShotDim) {
			fmt.Fprintf(os.Stderr, "       %s is %s; the clip needs at least %d px on each side\n", c.Name, c.Dims(), clip.MinShotDim)
			continue
		}
		return idx, nil
	}
	return 0, newRefusedError("no usable screenshot chosen for %q", label)
}

func copyShots(cfg *config.Config, prospectID int64, aiSrc, pageSrc, capturedDate string) (string, string, error) {
	ai, err := capture.CopyShot(aiSrc, cfg.ScreenshotDir, prospectID, capture.KindAI, capturedDate)
	if err != nil {
		return "", "", err
	}
	page, err := capture.CopyShot(pageSrc, cfg.ScreenshotDir, prospectID, capture.KindPage, capturedDate)
	if err != nil {
		return "", "", err
	}
	fmt.Fprintf(os.Stderr, "       copied %s and %s into %s\n",
		filepath.Base(ai), filepath.Base(page), shortenPath(cfg.ScreenshotDir))
	return ai, page, nil
}

func resolveField(pr *capture.Prompter, interactive bool, label, flagName, value, def string, validate func(string) error) (string, error) {
	if strings.TrimSpace(value) != "" {
		if err := validate(value); err != nil {
			return "", newUsageError("--%s: %v", flagName, err)
		}
		return strings.TrimSpace(value), nil
	}
	if !interactive {
		return "", newUsageError("--%s is required with --yes", flagName)
	}
	return pr.AskValid(label, def, validate)
}

func printCheckRows(w io.Writer, prospectID int64, res clip.CheckResult) {
	fmt.Fprintf(w, "       clip --check: prospect %d\n", prospectID)
	for _, r := range res.Rows {
		if r.Detail != "" {
			fmt.Fprintf(w, "         %-11s %-50s %-12s %s\n", r.Label, shortenPath(r.Target), r.Status, r.Detail)
		} else {
			fmt.Fprintf(w, "         %-11s %-50s %s\n", r.Label, shortenPath(r.Target), r.Status)
		}
	}
	if len(res.Missing) == 0 {
		fmt.Fprintf(w, "         missing: nothing\n")
	} else {
		fmt.Fprintf(w, "         missing: %s\n", strings.Join(res.Missing, ", "))
	}
}

func parseSeen(s string) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "no":
		return false, nil
	case "yes":
		return true, nil
	}
	return false, newUsageError("--seen must be 'no' or 'yes'")
}

func validYesNo(s string) error {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "y", "yes", "n", "no":
		return nil
	}
	return fmt.Errorf("answer y or n")
}

func nonEmpty(reason string) func(string) error {
	return func(s string) error {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s", reason)
		}
		return nil
	}
}

func validAssistants(s string) error {
	if _, err := write.FormatAssistants(s); err != nil {
		return fmt.Errorf("%s", strings.TrimPrefix(err.Error(), "refused: "))
	}
	return nil
}

func validWhy(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("write one sentence in your own words")
	}
	if len(s) > 300 {
		return fmt.Errorf("that is %d characters and the limit is 300; cut it down", len(s))
	}
	if strings.Contains(s, "{{") || strings.Contains(s, "}}") || strings.Contains(strings.ToLower(s), "template") {
		return fmt.Errorf("that has to be your own words, without '{{', '}}' or the word 'template'")
	}
	return nil
}

func pageValidator(websiteHost string) func(string) error {
	bizHost := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(websiteHost), "www."))
	return func(s string) error {
		s = strings.TrimSpace(s)
		if s == "" {
			return fmt.Errorf("paste the URL of the page you screenshotted")
		}
		u, err := url.Parse(s)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
			return fmt.Errorf("that is not a full http(s) URL")
		}
		pageHost := strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
		if bizHost != "" && pageHost != bizHost {
			return fmt.Errorf("that host is %s and their site is %s; the page has to be on their own site", pageHost, bizHost)
		}
		return nil
	}
}

// suggestQuery guesses the question from the prospect's record. It is a default
// the operator can overwrite, not a recorded fact.
func suggestQuery(category, area string) string {
	category = strings.TrimSpace(category)
	area = strings.TrimSpace(area)
	if i := strings.Index(area, ","); i > 0 {
		area = strings.TrimSpace(area[:i])
	}
	if category == "" || area == "" {
		return ""
	}
	return fmt.Sprintf("best %s in %s", category, area)
}

// assistantsDefault only reuses what a previous capture actually recorded.
func assistantsDefault(existing *store.Evidence) string {
	if existing == nil {
		return ""
	}
	return strings.TrimSpace(existing.Assistants)
}

func countRivals(csv string) int {
	n := 0
	for _, part := range strings.Split(csv, ",") {
		if strings.TrimSpace(part) != "" {
			n++
		}
	}
	return n
}

func probeDims(cfg *config.Config, cands []capture.Candidate) {
	ffprobe := ffprobeBinary(cfg)
	if ffprobe == "" {
		return
	}
	for i := range cands {
		w, h, err := clip.ProbeImageDimensions(context.Background(), ffprobe, cands[i].Path)
		if err != nil {
			continue
		}
		cands[i].Width, cands[i].Height = w, h
	}
}

func ffprobeBinary(cfg *config.Config) string {
	if p, err := exec.LookPath(cfg.FFmpegPath); err == nil {
		return clip.FFprobePath(p)
	}
	if p, err := exec.LookPath("ffprobe"); err == nil {
		return p
	}
	return ""
}

func fileExists(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func homeDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return home
}

func shortenPath(p string) string {
	home := homeDir()
	if home != "" && strings.HasPrefix(p, home) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}

func shortenList(paths []string) string {
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, shortenPath(p))
	}
	return strings.Join(out, ", ")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n <= 1 {
		return s[:n]
	}
	return s[:n-1] + "…"
}
