package envd

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOversizeAndInterruptedUploadPreserveOriginalAndRemoveTemps(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	s, err := New(Config{Home: home, Limits: Limits{MaxFileBytes: 8}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err = os.WriteFile(filepath.Join(home, "data"), []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, interrupted := range []bool{false, true} {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		part, err := writer.CreateFormFile("file", "data")
		if err != nil {
			t.Fatal(err)
		}
		if interrupted {
			_, err = part.Write([]byte("part"))
		} else {
			_, err = part.Write([]byte("too-large"))
		}
		if err != nil {
			t.Fatal(err)
		}
		if !interrupted {
			_ = writer.Close()
		}
		r := httptest.NewRequest("POST", "/files", bytes.NewReader(body.Bytes()))
		r.Header.Set("Content-Type", writer.FormDataContentType())
		w := httptest.NewRecorder()
		s.upload(w, r)
		if w.Code != 413 {
			t.Fatalf("oversize/partial upload accepted: %d", w.Code)
		}
		original, _ := os.ReadFile(filepath.Join(home, "data"))
		if string(original) != "original" {
			t.Fatal("failed upload changed existing file")
		}
		files, _ := os.ReadDir(home)
		for _, file := range files {
			if strings.HasPrefix(file.Name(), ".agentrally-upload-") {
				t.Fatal("temporary upload leaked")
			}
		}
	}
}
