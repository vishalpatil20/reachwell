package clip

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vishalpatil20/reachwell/internal/config"
	"github.com/vishalpatil20/reachwell/internal/store"
)

const (
	MaxGIFBytes = 500 * 1024 // 500 KiB
	MinShotDim  = 720
)

// Runner abstracts executing an external command so tests can script ffmpeg/ffprobe without binaries.
type Runner func(ctx context.Context, argv []string) (stdout, stderr string, err error)

// StatFunc abstracts os.Stat for GIF size testing.
type StatFunc func(path string) (int64, error)

// RenderInput holds all parameters needed to render MP4, GIF, and poster PNG.
type RenderInput struct {
	Plan       *Plan
	FFmpegPath string
	FontPath   string
	OutDir     string
	RunCmd     Runner
	StatSize   StatFunc
}

// RenderResult describes the rendered files and probed metrics.
type RenderResult struct {
	MP4Path       string
	GIFPath       string
	PosterPath    string
	MP4Bytes      int64
	GIFBytes      int64
	DurationMS    int
	Width         int
	Height        int
	GIFWidth      int
	GIFHeight     int
	FFmpegVersion string
}

// CheckRow describes one prerequisite row in `clip --check`.
type CheckRow struct {
	Label  string `json:"label"`
	Target string `json:"target"`
	Status string `json:"status"` // ok, missing, not writable, fail
	Detail string `json:"detail"`
}

// CheckResult is returned by Check.
type CheckResult struct {
	Rows    []CheckRow `json:"rows"`
	Missing []string   `json:"missing"`
}

// WriteTextFiles writes every T_* text file into workDir and returns key -> file path.
func WriteTextFiles(workDir string, p *Plan) (map[string]string, error) {
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		return nil, err
	}
	paths := make(map[string]string, len(p.Texts))
	for k, v := range p.Texts {
		fp := filepath.Join(workDir, k+".txt")
		if err := os.WriteFile(fp, []byte(v), 0o600); err != nil {
			return nil, err
		}
		paths[k] = fp
	}
	return paths, nil
}

// BuildFilterGraph constructs the exact five-branch ffmpeg filter_complex graph.
func BuildFilterGraph(fontPath string, textFiles map[string]string) string {
	frames1 := SceneDurationsMS[1] * 30 / 1000 // 210
	frames3 := SceneDurationsMS[3] * 30 / 1000 // 180

	return strings.Join([]string{
		fmt.Sprintf("[0:v]drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=56:fontcolor=0xF5F7FA:line_spacing=16:x=(w-tw)/2:y=h*0.36,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=40:fontcolor=0x9FB0C0:x=(w-tw)/2:y=h*0.36+220,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=28:fontcolor=0x7E8C99:x=(w-tw)/2:y=h-170,"+
			"setsar=1,format=yuv420p[v0]",
			fontPath, textFiles["T_question"],
			fontPath, textFiles["T_area"],
			fontPath, textFiles["T_captured_small"],
		),
		fmt.Sprintf("[1:v]scale=2160:3840:force_original_aspect_ratio=increase,crop=2160:3840,setsar=1,"+
			"zoompan=z='min(1.0+0.08*on/%d,1.08)':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=1:s=1080x1920:fps=30,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=38:fontcolor=0xFFFFFF:box=1:boxcolor=0x000000@0.62:boxborderw=26:line_spacing=8:x=(w-tw)/2:y=h-400,"+
			"setsar=1,format=yuv420p[v1]",
			frames1, fontPath, textFiles["T_rivals"],
		),
		fmt.Sprintf("[2:v]drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=64:fontcolor=0xF5F7FA:x=(w-tw)/2:y=h*0.40,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=40:fontcolor=0x9FB0C0:line_spacing=12:x=(w-tw)/2:y=h*0.40+150,"+
			"setsar=1,format=yuv420p[v2]",
			fontPath, textFiles["T_name"],
			fontPath, textFiles["T_notseen"],
		),
		fmt.Sprintf("[3:v]scale=2160:3840:force_original_aspect_ratio=increase,crop=2160:3840,setsar=1,"+
			"zoompan=z='min(1.0+0.08*on/%d,1.08)':x='iw/2-(iw/zoom/2)':y='ih/2-(ih/zoom/2)':d=1:s=1080x1920:fps=30,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=38:fontcolor=0xFFFFFF:box=1:boxcolor=0x000000@0.62:boxborderw=26:line_spacing=8:x=(w-tw)/2:y=h-400,"+
			"setsar=1,format=yuv420p[v3]",
			frames3, fontPath, textFiles["T_reason"],
		),
		fmt.Sprintf("[4:v]drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=56:fontcolor=0xF5F7FA:x=(w-tw)/2:y=h*0.40,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=36:fontcolor=0x9FB0C0:x=(w-tw)/2:y=h*0.40+140,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=28:fontcolor=0x7E8C99:x=(w-tw)/2:y=h-170,"+
			"setsar=1,format=yuv420p[v4]",
			fontPath, textFiles["T_who"],
			fontPath, textFiles["T_contact"],
			fontPath, textFiles["T_captured"],
		),
		"[v0][v1][v2][v3][v4]concat=n=5:v=1:a=0[vout]",
	}, ";")
}

// BuildMP4Args builds the exact argv slice for the MP4 render pass.
func BuildMP4Args(ffmpegPath string, p *Plan, fontPath string, textFiles map[string]string, outPath string) []string {
	d0 := SceneDurationsMS[0] / 1000
	d1 := SceneDurationsMS[1] / 1000
	d2 := SceneDurationsMS[2] / 1000
	d3 := SceneDurationsMS[3] / 1000
	d4 := SceneDurationsMS[4] / 1000

	graph := BuildFilterGraph(fontPath, textFiles)
	return []string{
		ffmpegPath, "-hide_banner", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=0x0F1519:s=1080x1920:r=30:d=%d", d0),
		"-loop", "1", "-framerate", "30", "-t", strconv.Itoa(d1), "-i", p.AIShotPath,
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=0x0F1519:s=1080x1920:r=30:d=%d", d2),
		"-loop", "1", "-framerate", "30", "-t", strconv.Itoa(d3), "-i", p.PageShotPath,
		"-f", "lavfi", "-i", fmt.Sprintf("color=c=0x0F1519:s=1080x1920:r=30:d=%d", d4),
		"-filter_complex", graph,
		"-map", "[vout]", "-an",
		"-c:v", "libx264", "-preset", "medium", "-crf", "20", "-profile:v", "high", "-level", "4.0",
		"-pix_fmt", "yuv420p", "-r", "30", "-g", "60", "-movflags", "+faststart",
		"-f", "mp4", outPath,
	}
}

// BuildGIFArgs builds the argv slice for the 5-second looping GIF preview.
// Pass 1 uses fps=12 and max_colors=128; retry pass uses fps=10 and max_colors=96.
func BuildGIFArgs(ffmpegPath, mp4Path, gifPath string, retry bool) []string {
	fps := 12
	colors := 128
	if retry {
		fps = 10
		colors = 96
	}
	fg := fmt.Sprintf("fps=%d,scale=600:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=%d:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=5", fps, colors)
	return []string{
		ffmpegPath, "-hide_banner", "-y",
		"-ss", "3.0", "-t", "5", "-i", mp4Path,
		"-filter_complex", fg,
		"-loop", "0", "-f", "gif", gifPath,
	}
}

// BuildPosterArgs builds the argv slice for the 1080x1920 title card poster PNG.
func BuildPosterArgs(ffmpegPath, mp4Path, posterPath string) []string {
	return []string{
		ffmpegPath, "-hide_banner", "-y",
		"-ss", "1.0", "-i", mp4Path,
		"-frames:v", "1", "-update", "1",
		"-f", "image2", posterPath,
	}
}

// FFprobePath derives ffprobe next to ffmpegPath or on PATH.
func FFprobePath(ffmpegPath string) string {
	if filepath.Base(ffmpegPath) == "ffmpeg" {
		dir := filepath.Dir(ffmpegPath)
		if dir != "." && dir != "" {
			cand := filepath.Join(dir, "ffprobe")
			if _, err := os.Stat(cand); err == nil {
				return cand
			}
		}
	}
	if p, err := exec.LookPath("ffprobe"); err == nil {
		return p
	}
	return "ffprobe"
}

func defaultRunner(ctx context.Context, argv []string) (string, string, error) {
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	var outBuf, errBuf strings.Builder
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	return outBuf.String(), errBuf.String(), err
}

func defaultStatSize(path string) (int64, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return fi.Size(), nil
}

// RenderGIFWithRetry runs the GIF encode pass and retries once if > 500 KB.
func RenderGIFWithRetry(ctx context.Context, ffmpegPath, mp4Path, gifPartPath string, run Runner, stat StatFunc) (int64, error) {
	if run == nil {
		run = defaultRunner
	}
	if stat == nil {
		stat = defaultStatSize
	}

	if _, stderr, err := run(ctx, BuildGIFArgs(ffmpegPath, mp4Path, gifPartPath, false)); err != nil {
		return 0, fmt.Errorf("gif pass 1 failed: %v (%s)", err, lastLine(stderr))
	}
	sz, err := stat(gifPartPath)
	if err != nil {
		return 0, err
	}
	if sz <= MaxGIFBytes {
		return sz, nil
	}

	// Retry once with fps=10 and max_colors=96.
	if _, stderr, err := run(ctx, BuildGIFArgs(ffmpegPath, mp4Path, gifPartPath, true)); err != nil {
		return 0, fmt.Errorf("gif pass 2 failed: %v (%s)", err, lastLine(stderr))
	}
	sz, err = stat(gifPartPath)
	if err != nil {
		return 0, err
	}
	if sz > MaxGIFBytes {
		_ = os.Remove(gifPartPath)
		return sz, &config.RefusedError{
			Reason: fmt.Sprintf("the GIF preview is %d KB after two passes, the limit is 500 KB", (sz+1023)/1024),
		}
	}
	return sz, nil
}

// BuildStillGIFArgs builds the argv for the fallback preview: the AI answer
// screenshot at 600 px wide with the rivals caption sliding in, instead of the
// clip's own zooming frames.
//
// The clip frames cannot fit under 500 KB for a text-heavy screenshot. The zoom
// changes every pixel every frame, so GIF delta compression has nothing to reuse
// and the preview lands in the megabytes however few colours it is given. The
// still composition keeps every constraint that matters — five seconds, 600 px
// wide, looping, palette pass, under the cap — and moves only the caption band.
func BuildStillGIFArgs(ffmpegPath, aiShotPath, fontPath, rivalsTextFile, gifPath string, retry bool) []string {
	fps := 12
	colors := 128
	if retry {
		fps = 10
		colors = 96
	}
	// 600x1067 is the size the clip's own frames produce at 600 px wide, and the
	// caption is the scene-2 caption at that scale: 38 px at 1080 becomes 21 px,
	// the 400 px bottom offset becomes 222, the 26 px box border becomes 14.
	graph := fmt.Sprintf(
		"scale=600:1067:force_original_aspect_ratio=increase,crop=600:1067,setsar=1,"+
			"drawtext=fontfile=%s:textfile=%s:expansion=none:fontsize=21:fontcolor=0xFFFFFF:"+
			"box=1:boxcolor=0x000000@0.62:boxborderw=14:line_spacing=5:x=(w-tw)/2:y='845+18*(1-min(t/0.45,1))',"+
			"fps=%d,split[a][b];[a]palettegen=max_colors=%d:stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=5",
		fontPath, rivalsTextFile, fps, colors)
	return []string{
		ffmpegPath, "-hide_banner", "-y",
		"-loop", "1", "-framerate", "12", "-t", "5", "-i", aiShotPath,
		"-filter_complex", graph,
		"-loop", "0", "-f", "gif", gifPath,
	}
}

// GIFInput holds what the preview encode needs.
type GIFInput struct {
	Plan       *Plan
	FFmpegPath string
	FontPath   string
	OutPath    string
	TextFiles  map[string]string
	Run        Runner
	Stat       StatFunc
}

// RenderGIF encodes the five-second preview under the 500 KB cap.
//
// It first tries the clip's own frames with the spec's two passes. When a text
// screenshot makes both of those overshoot, it composes the preview from the
// still answer screenshot with the caption animated in. If that also overshoots,
// the original refusal stands and nothing is written: the cap is a promise, and
// the tool does not quietly ship a heavier file.
func RenderGIF(ctx context.Context, in GIFInput) (int64, error) {
	run := in.Run
	if run == nil {
		run = defaultRunner
	}
	stat := in.Stat
	if stat == nil {
		stat = defaultStatSize
	}

	sz, err := RenderGIFWithRetry(ctx, in.FFmpegPath, in.Plan.MP4Path, in.OutPath, run, stat)
	if err == nil {
		return sz, nil
	}
	var refused *config.RefusedError
	if !errors.As(err, &refused) {
		return 0, err
	}

	rivals := in.TextFiles["T_rivals"]
	if rivals == "" {
		return 0, err
	}
	for attempt := 0; attempt < 2; attempt++ {
		_ = os.Remove(in.OutPath)
		if _, stderr, runErr := run(ctx, BuildStillGIFArgs(in.FFmpegPath, in.Plan.AIShotPath, in.FontPath, rivals, in.OutPath, attempt == 1)); runErr != nil {
			return 0, fmt.Errorf("gif still pass failed: %v (%s)", runErr, lastLine(stderr))
		}
		stillBytes, statErr := stat(in.OutPath)
		if statErr != nil {
			return 0, statErr
		}
		if stillBytes <= MaxGIFBytes {
			return stillBytes, nil
		}
	}
	_ = os.Remove(in.OutPath)
	return 0, err
}

// Render validates all prerequisites, renders MP4, GIF, and poster PNG via atomic
// .part renames, and verifies MP4 properties with ffprobe.
func Render(ctx context.Context, in RenderInput) (*RenderResult, error) {
	run := in.RunCmd
	if run == nil {
		run = defaultRunner
	}
	stat := in.StatSize
	if stat == nil {
		stat = defaultStatSize
	}

	if in.Plan == nil {
		return nil, &config.RefusedError{Reason: "clip plan is missing"}
	}
	if err := checkRegularFile(in.Plan.AIShotPath); err != nil {
		return nil, &config.RefusedError{Reason: fmt.Sprintf("the AI answer screenshot is missing: %s", in.Plan.AIShotPath)}
	}
	if err := checkRegularFile(in.Plan.PageShotPath); err != nil {
		return nil, &config.RefusedError{Reason: fmt.Sprintf("the page screenshot is missing: %s", in.Plan.PageShotPath)}
	}
	ffmpegBin, err := exec.LookPath(in.FFmpegPath)
	if err != nil {
		return nil, &config.RefusedError{Reason: "ffmpeg is not installed or not on PATH"}
	}
	if err := checkRegularFile(in.FontPath); err != nil {
		return nil, &config.RefusedError{Reason: fmt.Sprintf("the font file is missing: %s", in.FontPath)}
	}
	if err := checkWritableDir(in.OutDir); err != nil {
		return nil, &config.RefusedError{Reason: fmt.Sprintf("the clip directory is not writable: %s", in.OutDir)}
	}

	ffprobeBin := FFprobePath(ffmpegBin)
	aiW, aiH, err := probeDimensions(ctx, run, ffprobeBin, in.Plan.AIShotPath)
	if err != nil {
		return nil, &config.RefusedError{Reason: fmt.Sprintf("could not read AI answer screenshot dimensions: %v", err)}
	}
	if aiW < MinShotDim || aiH < MinShotDim {
		return nil, &config.RefusedError{
			Reason: fmt.Sprintf("the AI answer screenshot is %dx%d, at least 720x720 is needed for legible text", aiW, aiH),
		}
	}
	pgW, pgH, err := probeDimensions(ctx, run, ffprobeBin, in.Plan.PageShotPath)
	if err != nil {
		return nil, &config.RefusedError{Reason: fmt.Sprintf("could not read page screenshot dimensions: %v", err)}
	}
	if pgW < MinShotDim || pgH < MinShotDim {
		return nil, &config.RefusedError{
			Reason: fmt.Sprintf("the page screenshot is %dx%d, at least 720x720 is needed for legible text", pgW, pgH),
		}
	}

	ffVer := probeFFmpegVersion(ctx, run, ffmpegBin)

	workDir, err := os.MkdirTemp("", "reachwell-clip-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(workDir)

	textFiles, err := WriteTextFiles(workDir, in.Plan)
	if err != nil {
		return nil, err
	}

	// Pass 1: MP4
	mp4Part := in.Plan.MP4Path + ".part"
	_ = os.Remove(mp4Part)
	if _, stderr, err := run(ctx, BuildMP4Args(ffmpegBin, in.Plan, in.FontPath, textFiles, mp4Part)); err != nil {
		_ = os.Remove(mp4Part)
		return nil, fmt.Errorf("ffmpeg mp4 render failed: %v (%s)", err, lastLine(stderr))
	}

	durSec, w, h, pixFmt, mp4Size, err := probeVideo(ctx, run, ffprobeBin, mp4Part)
	if err != nil {
		_ = os.Remove(mp4Part)
		return nil, fmt.Errorf("ffprobe mp4 check failed: %w", err)
	}
	if durSec < 24.9 || durSec > 25.1 || w != 1080 || h != 1920 || pixFmt != "yuv420p" {
		_ = os.Remove(mp4Part)
		return nil, &config.RefusedError{
			Reason: fmt.Sprintf("rendered mp4 mismatch: got %.2fs %dx%d %s, expected 25.0s 1080x1920 yuv420p", durSec, w, h, pixFmt),
		}
	}
	if err := os.Rename(mp4Part, in.Plan.MP4Path); err != nil {
		_ = os.Remove(mp4Part)
		return nil, err
	}

	// Pass 2: GIF (with 1 retry if > 500 KB; MP4 is kept if GIF fails)
	gifPart := in.Plan.GIFPath + ".part"
	_ = os.Remove(gifPart)
	gifBytes, err := RenderGIF(ctx, GIFInput{
		Plan:       in.Plan,
		FFmpegPath: ffmpegBin,
		FontPath:   in.FontPath,
		OutPath:    gifPart,
		TextFiles:  textFiles,
		Run:        run,
		Stat:       stat,
	})
	if err != nil {
		return nil, err
	}
	if err := os.Rename(gifPart, in.Plan.GIFPath); err != nil {
		_ = os.Remove(gifPart)
		return nil, err
	}
	gifW, gifH, _ := probeDimensions(ctx, run, ffprobeBin, in.Plan.GIFPath)

	// Pass 3: Poster PNG
	posterPart := in.Plan.PosterPath + ".part"
	_ = os.Remove(posterPart)
	if _, stderr, err := run(ctx, BuildPosterArgs(ffmpegBin, in.Plan.MP4Path, posterPart)); err != nil {
		_ = os.Remove(posterPart)
		return nil, fmt.Errorf("ffmpeg poster render failed: %v (%s)", err, lastLine(stderr))
	}
	if err := os.Rename(posterPart, in.Plan.PosterPath); err != nil {
		_ = os.Remove(posterPart)
		return nil, err
	}

	return &RenderResult{
		MP4Path:       in.Plan.MP4Path,
		GIFPath:       in.Plan.GIFPath,
		PosterPath:    in.Plan.PosterPath,
		MP4Bytes:      mp4Size,
		GIFBytes:      gifBytes,
		DurationMS:    int(durSec * 1000),
		Width:         w,
		Height:        h,
		GIFWidth:      gifW,
		GIFHeight:     gifH,
		FFmpegVersion: ffVer,
	}, nil
}

// Check verifies every prerequisite for `clip --check` without rendering.
func Check(ctx context.Context, prospectID int64, ev *store.Evidence, ffmpegPath, fontPath, outDir string) CheckResult {
	var res CheckResult
	add := func(label, target, status, detail string, missingKey string) {
		res.Rows = append(res.Rows, CheckRow{Label: label, Target: target, Status: status, Detail: detail})
		if status != "ok" && missingKey != "" {
			res.Missing = append(res.Missing, missingKey)
		}
	}

	if ev == nil {
		add("evidence", fmt.Sprintf("prospect %d", prospectID), "missing", "no evidence row", "evidence")
	} else if ev.Seen {
		add("evidence", "seen yes", "fail", "already appears in answer", "evidence")
	} else {
		add("evidence", "seen no", "ok", "", "")
	}

	ffmpegBin, err := exec.LookPath(ffmpegPath)
	ffprobeBin := "ffprobe"
	if err != nil {
		add("ffmpeg", ffmpegPath, "missing", "not on PATH", "ffmpeg")
	} else {
		ffprobeBin = FFprobePath(ffmpegBin)
		ver := probeFFmpegVersion(ctx, defaultRunner, ffmpegBin)
		add("ffmpeg", ffmpegBin, "ok", ver, "")
	}

	if err := checkRegularFile(fontPath); err != nil {
		add("font", fontPath, "missing", "", "font")
	} else {
		add("font", fontPath, "ok", "", "")
	}

	if ev != nil && !ev.Seen {
		if err := checkRegularFile(ev.AIShotPath); err != nil {
			add("ai shot", ev.AIShotPath, "missing", "", "ai shot")
		} else if w, h, perr := probeDimensions(ctx, defaultRunner, ffprobeBin, ev.AIShotPath); perr != nil {
			add("ai shot", ev.AIShotPath, "fail", perr.Error(), "ai shot")
		} else if w < MinShotDim || h < MinShotDim {
			add("ai shot", ev.AIShotPath, "fail", fmt.Sprintf("%dx%d (< 720x720)", w, h), "ai shot")
		} else {
			add("ai shot", ev.AIShotPath, "ok", fmt.Sprintf("%dx%d", w, h), "")
		}

		if err := checkRegularFile(ev.PageShotPath); err != nil {
			add("page shot", ev.PageShotPath, "missing", "", "page shot")
		} else if w, h, perr := probeDimensions(ctx, defaultRunner, ffprobeBin, ev.PageShotPath); perr != nil {
			add("page shot", ev.PageShotPath, "fail", perr.Error(), "page shot")
		} else if w < MinShotDim || h < MinShotDim {
			add("page shot", ev.PageShotPath, "fail", fmt.Sprintf("%dx%d (< 720x720)", w, h), "page shot")
		} else {
			add("page shot", ev.PageShotPath, "ok", fmt.Sprintf("%dx%d", w, h), "")
		}
	}

	if err := checkWritableDir(outDir); err != nil {
		add("output dir", outDir, "not writable", err.Error(), "output dir")
	} else {
		add("output dir", outDir, "ok", "writable", "")
	}

	return res
}

func checkRegularFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return os.ErrNotExist
	}
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("not a regular file")
	}
	return nil
}

func checkWritableDir(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return fmt.Errorf("empty path")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".reachwell-write-check-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return nil
}

func probeFFmpegVersion(ctx context.Context, run Runner, ffmpegBin string) string {
	out, _, err := run(ctx, []string{ffmpegBin, "-version"})
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(out, "\n")
	fields := strings.Fields(first)
	if len(fields) >= 3 && fields[0] == "ffmpeg" && fields[1] == "version" {
		return fields[2]
	}
	return strings.TrimSpace(first)
}

// ProbeImageDimensions returns an image's pixel width and height, so the
// evidence step can refuse a screenshot that is too small before a render
// spends a minute of ffmpeg on it.
func ProbeImageDimensions(ctx context.Context, ffprobePath, path string) (int, int, error) {
	return probeDimensions(ctx, defaultRunner, ffprobePath, path)
}

func probeDimensions(ctx context.Context, run Runner, ffprobeBin, path string) (int, int, error) {
	out, stderr, err := run(ctx, []string{
		ffprobeBin, "-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=width,height",
		"-of", "default=noprint_wrappers=1",
		path,
	})
	if err != nil {
		return 0, 0, fmt.Errorf("%v (%s)", err, lastLine(stderr))
	}
	var w, h int
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "width":
			w, _ = strconv.Atoi(v)
		case "height":
			h, _ = strconv.Atoi(v)
		}
	}
	if w <= 0 || h <= 0 {
		return 0, 0, fmt.Errorf("invalid dimensions in ffprobe output: %q", strings.TrimSpace(out))
	}
	return w, h, nil
}

func probeVideo(ctx context.Context, run Runner, ffprobeBin, path string) (durSec float64, w, h int, pixFmt string, size int64, err error) {
	out, stderr, runErr := run(ctx, []string{
		ffprobeBin, "-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "format=duration,size:stream=width,height,pix_fmt",
		"-of", "default=noprint_wrappers=1",
		path,
	})
	if runErr != nil {
		return 0, 0, 0, "", 0, fmt.Errorf("%v (%s)", runErr, lastLine(stderr))
	}
	for _, line := range strings.Split(out, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch k {
		case "duration":
			durSec, _ = strconv.ParseFloat(v, 64)
		case "size":
			size, _ = strconv.ParseInt(v, 10, 64)
		case "width":
			w, _ = strconv.Atoi(v)
		case "height":
			h, _ = strconv.Atoi(v)
		case "pix_fmt":
			pixFmt = v
		}
	}
	return durSec, w, h, pixFmt, size, nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) == 0 {
		return ""
	}
	return strings.TrimSpace(lines[len(lines)-1])
}
