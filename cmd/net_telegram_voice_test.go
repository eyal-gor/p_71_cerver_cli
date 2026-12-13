package cmd

import "testing"

func TestPickVoiceModels(t *testing.T) {
	if got := pickCppModel([]string{"ggml-base.bin", "ggml-large-v3-turbo-q5_0.bin", "notes.txt"}); got != "ggml-large-v3-turbo-q5_0.bin" {
		t.Fatalf("cpp: %q", got)
	}
	if got := pickCppModel([]string{"x.bin"}); got != "" {
		t.Fatalf("cpp none: %q", got)
	}
	if got := pickPyModel([]string{"small.pt", "large-v3-turbo.pt"}); got != "turbo" {
		t.Fatalf("py: %q", got)
	}
	if got := pickPyModel(nil); got != "base" {
		t.Fatalf("py default: %q", got)
	}
}
