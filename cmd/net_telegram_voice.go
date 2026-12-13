package cmd

// Voice messages for the Telegram assistant. The audio is turned into text on
// the computer that runs the bot, with a speech-to-text tool already there
// (whisper.cpp, mlx-whisper or OpenAI's whisper), so it never leaves your
// computers and costs nothing. `cerver net telegram voice` installs one.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// whisper.cpp model `cerver net telegram voice` downloads: multilingual, fast
// on Apple silicon, ~550 MB.
const voiceModelName = "ggml-large-v3-turbo-q5_0.bin"
const voiceModelURL = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + voiceModelName

// toolDirs: where speech tools usually are. The bot runs inside the network
// service, whose PATH doesn't include the person's own tools.
func toolDirs(home string) []string {
	return []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, "miniforge3", "bin"),
		filepath.Join(home, "miniconda3", "bin"),
		filepath.Join(home, "anaconda3", "bin"),
		"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin",
	}
}

func findTool(dirs []string, names ...string) string {
	for _, n := range names {
		for _, d := range dirs {
			p := filepath.Join(d, n)
			if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
				return p
			}
		}
	}
	return ""
}

// pickCppModel: the best whisper.cpp model in dir (turbo, then large, then
// any), or "". Pure on the file names, for tests.
func pickCppModel(names []string) string {
	sort.Strings(names)
	best, score := "", 0
	for _, n := range names {
		if !strings.HasPrefix(n, "ggml-") || !strings.HasSuffix(n, ".bin") {
			continue
		}
		s := 1
		switch {
		case strings.Contains(n, "turbo"):
			s = 4
		case strings.Contains(n, "large"):
			s = 3
		case strings.Contains(n, "small") || strings.Contains(n, "medium"):
			s = 2
		}
		if s > score {
			best, score = n, s
		}
	}
	return best
}

// pickPyModel: OpenAI whisper's model to use, from what is already downloaded
// in ~/.cache/whisper (so the first voice message doesn't wait on a download
// of 1.5 GB). Pure, for tests.
func pickPyModel(cached []string) string {
	has := map[string]bool{}
	for _, c := range cached {
		has[strings.TrimSuffix(c, ".pt")] = true
	}
	for _, m := range []string{"large-v3-turbo", "large-v3", "medium", "small", "base"} {
		if has[m] {
			if m == "large-v3-turbo" {
				return "turbo"
			}
			return m
		}
	}
	return "base"
}

type voiceTool struct {
	Name string
	run  func(ctx context.Context, audio, work string) (string, error)
}

func dirNames(dir string) []string {
	es, _ := os.ReadDir(dir)
	var out []string
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

// findVoiceTool: the speech-to-text tool on this computer, or nil.
func findVoiceTool(home string, asOwner func(*exec.Cmd)) *voiceTool {
	dirs := toolDirs(home)
	env := append(os.Environ(), "HOME="+home, "PATH="+strings.Join(dirs, ":"))
	exe := func(ctx context.Context, name string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = env
		asOwner(cmd)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(errb.String())
			if len(msg) > 300 {
				msg = msg[len(msg)-300:]
			}
			return "", fmt.Errorf("%s: %v %s", filepath.Base(name), err, msg)
		}
		return out.String(), nil
	}
	readTxt := func(work string) (string, error) {
		for _, n := range dirNames(work) {
			if strings.HasSuffix(n, ".txt") {
				b, err := os.ReadFile(filepath.Join(work, n))
				return string(b), err
			}
		}
		return "", fmt.Errorf("no transcript written")
	}
	ffmpeg := findTool(dirs, "ffmpeg")
	if ffmpeg == "" {
		return nil
	}
	models := filepath.Join(home, ".cerver", "models")
	if cli := findTool(dirs, "whisper-cli", "whisper-cpp"); cli != "" {
		if m := pickCppModel(dirNames(models)); m != "" {
			return &voiceTool{Name: "whisper.cpp", run: func(ctx context.Context, audio, work string) (string, error) {
				wav := filepath.Join(work, "voice.wav")
				if _, err := exe(ctx, ffmpeg, "-loglevel", "error", "-y", "-i", audio, "-ar", "16000", "-ac", "1", wav); err != nil {
					return "", err
				}
				return exe(ctx, cli, "-m", filepath.Join(models, m), "-f", wav, "-l", "auto", "-nt", "-np")
			}}
		}
	}
	if mlx := findTool(dirs, "mlx_whisper"); mlx != "" {
		return &voiceTool{Name: "mlx-whisper", run: func(ctx context.Context, audio, work string) (string, error) {
			if _, err := exe(ctx, mlx, audio, "--model", "mlx-community/whisper-large-v3-turbo", "--output-dir", work, "--output-format", "txt"); err != nil {
				return "", err
			}
			return readTxt(work)
		}}
	}
	if py := findTool(dirs, "whisper"); py != "" {
		model := pickPyModel(dirNames(filepath.Join(home, ".cache", "whisper")))
		return &voiceTool{Name: "whisper (" + model + ")", run: func(ctx context.Context, audio, work string) (string, error) {
			if _, err := exe(ctx, py, audio, "--model", model, "--output_format", "txt", "--output_dir", work, "--fp16", "False"); err != nil {
				return "", err
			}
			return readTxt(work)
		}}
	}
	return nil
}

// transcribe turns a voice message saved on this computer into text.
func (b *tgBot) transcribe(ctx context.Context, audio string) (string, error) {
	t := findVoiceTool(b.home, func(c *exec.Cmd) { runAsOwnerOf(c, b.home) })
	if t == nil {
		return "", fmt.Errorf("voice messages need speech-to-text on %s. Run this there once: cerver net telegram voice", relayDefaultName())
	}
	base := filepath.Join(b.home, ".cerver", "tmp")
	_ = os.MkdirAll(base, 0o755)
	b.giveToOwner(base)
	work, err := os.MkdirTemp(base, "voice-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	b.giveToOwner(work)
	c, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	text, err := t.run(c, audio, work)
	if err != nil {
		return "", fmt.Errorf("couldn't turn the voice message into text (%s): %v", t.Name, err)
	}
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return "", fmt.Errorf("couldn't hear any words in that voice message")
	}
	return text, nil
}

// netTelegramVoice: `cerver net telegram voice` checks for a speech-to-text
// tool and installs whisper.cpp plus a model if there is none. Runs as you,
// on the computer that answers.
func netTelegramVoice() error {
	home, _ := os.UserHomeDir()
	if t := findVoiceTool(home, func(*exec.Cmd) {}); t != nil {
		fmt.Printf("Voice messages are ready on this computer (%s).\n", t.Name)
		return nil
	}
	brew := findTool(toolDirs(home), "brew")
	if brew == "" {
		if runtime.GOOS == "linux" {
			return fmt.Errorf("install ffmpeg and a speech-to-text tool, then try again:\n  sudo apt install ffmpeg && pipx install openai-whisper")
		}
		return fmt.Errorf("needs Homebrew (https://brew.sh), or install ffmpeg and openai-whisper yourself")
	}
	fmt.Println("Installing whisper.cpp and ffmpeg (Homebrew)…")
	cmd := exec.Command(brew, "install", "whisper-cpp", "ffmpeg")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return err
	}
	models := filepath.Join(home, ".cerver", "models")
	if err := os.MkdirAll(models, 0o755); err != nil {
		return err
	}
	if pickCppModel(dirNames(models)) == "" {
		fmt.Println("Downloading the speech model (about 550 MB, once)…")
		dst := filepath.Join(models, voiceModelName)
		cmd = exec.Command("curl", "-fL", "--progress-bar", "-o", dst+".part", voiceModelURL)
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		if err := cmd.Run(); err != nil {
			return err
		}
		if err := os.Rename(dst+".part", dst); err != nil {
			return err
		}
	}
	if t := findVoiceTool(home, func(*exec.Cmd) {}); t != nil {
		fmt.Printf("Done. Voice messages work now (%s). Send your bot one.\n", t.Name)
		return nil
	}
	return fmt.Errorf("installed, but whisper.cpp wasn't found afterwards")
}
