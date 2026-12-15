package editor

import (
	"os"
	"runtime"
	"testing"
)

func TestDefaultEditor(t *testing.T) {
	t.Setenv("EDITOR", "")
	os.Unsetenv("EDITOR")
	got := Default()
	if runtime.GOOS == "windows" {
		if got != "notepad" {
			t.Fatalf("got %s", got)
		}
	} else if got != "vi" {
		t.Fatalf("got %s", got)
	}
	t.Setenv("EDITOR", "code --wait")
	if Default() != "code --wait" {
		t.Fatal(Default())
	}
}

func TestSplit(t *testing.T) {
	parts, err := Split(`"C:\Program Files\editor.exe" --wait`)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 2 || parts[0] != `C:\Program Files\editor.exe` || parts[1] != "--wait" {
		t.Fatalf("%q", parts)
	}
}

func TestDraftBOM(t *testing.T) {
	path, err := WriteDraft("Line one\nLine two")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	if err := os.WriteFile(path, []byte("\xef\xbb\xbfHello\r\nthere"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadDraft(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != "Hello\nthere" {
		t.Fatalf("%q", got)
	}
}
