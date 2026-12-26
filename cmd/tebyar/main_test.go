package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInsideTemp(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	for path, want := range map[string]bool{
		filepath.Join(os.TempDir(), "Temp1_TebYar.zip", "TebYar.exe"): true,
		filepath.Join(home, "طب یار", "TebYar.exe"):                   false,
		strings.TrimRight(os.TempDir(), `/\`) + "orary/TebYar.exe":    false,
	} {
		if insideTemp(path) != want {
			t.Errorf("insideTemp(%q) = %v", path, !want)
		}
	}
}

// The folder does not exist, which refuses a file the same way as Program Files does without administrator rights.
func TestUnwritableFolder(t *testing.T) {
	err := run(filepath.Join(t.TempDir(), "gone", "TebYar.db"), 0, "", false)
	if err == nil || !strings.Contains(err.Error(), "اجازهٔ نوشتن") {
		t.Error(err)
	}
}
