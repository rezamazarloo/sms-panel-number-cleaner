package tests

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"number-cleaner/internal/server"
)

func TestUnprefixedRoutesReturnNotFound(t *testing.T) {
	h := testHandler(1)
	perform(t, h, httptest.NewRequest(http.MethodGet, "/health", nil), http.StatusNotFound)
	for _, path := range []string{"/clean", "/clean/txt"} {
		perform(t, h, httptest.NewRequest(http.MethodPost, path, nil), http.StatusNotFound)
	}
}

func TestBatch(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	h := testHandler(2)
	var files []part
	for _, name := range []string{"contacts.xls", "contacts.xlsx"} {
		content, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, part{name, string(content)})
	}
	files = append(files,
		part{"../same.CSV", "\ufeffname;\"+98 937 366 4099\";\r\n02112345678;\"09120000000, 02123456789\"\r\n"},
		part{"same.CSV", "\"phone, label\",۰۹۳۷۳۶۶۴۰۹۹\n"},
		part{"contacts.txt", "\ufeff٠٩٣٧٣٦٦٤٠٩٩\r\nbad\n\n"},
	)
	result := clean(t, h, files...)
	invalid := []string{"mobile", "phone", "invalid", "mobile", "phone", "invalid", "name", "phone, label", "bad", ""}
	if !slices.Equal(result.Invalid, invalid) {
		t.Errorf("invalid items %q, want %q", result.Invalid, invalid)
	}
	want := counts{Records: 25, Invalid: 10, Valid: 16, Duplicates: 12, Unique: 4, Mobiles: 2, Phones: 2}
	if result.Counts != want {
		t.Errorf("counts %+v, want %+v", result.Counts, want)
	}
	slices.Sort(result.Mobiles)
	slices.Sort(result.Phones)
	if !slices.Equal(result.Mobiles, []string{"09120000000", "09373664099"}) ||
		!slices.Equal(result.Phones, []string{"02112345678", "02123456789"}) {
		t.Fatal("unexpected clean result")
	}

	w := httptest.NewRecorder()
	h.ServeHTTP(w, request(t, textPath, files...))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "text/plain; charset=utf-8" ||
		w.Header().Get("Content-Disposition") != `attachment; filename="valid-numbers.txt"` ||
		w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected download: %d %v", w.Code, w.Header())
	}
	lines := strings.Split(strings.TrimSuffix(w.Body.String(), "\n"), "\n")
	slices.Sort(lines)
	if !slices.Equal(lines, result.Mobiles) {
		t.Fatalf("unexpected text download: %q", lines)
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatal("request files were not cleaned up")
	}
}

func TestTextLandlinesOnly(t *testing.T) {
	r := request(t, textPath, part{"landlines.txt", "02112345678\n+982123456789\n"})
	if data := perform(t, testHandler(1), r, http.StatusOK); len(data) != 0 {
		t.Fatalf("expected empty download for landlines, got %q", data)
	}
}

func TestNoNumbers(t *testing.T) {
	h := testHandler(1)
	data := perform(t, h, request(t, cleanPath, part{"x.txt", "nope\n123\n"}), 200)
	if string(data) != `{"counts":{"records":2,"invalid":2,"valid":0,"duplicates":0,"unique":0,"mobiles":0,"phones":0},"mobiles":[],"phones":[],"invalid":["nope","123"]}`+"\n" {
		t.Fatalf("unexpected empty response %s", data)
	}
	if data := perform(t, h, request(t, textPath, part{"x.txt", "nope\n123\n"}), 200); len(data) != 0 {
		t.Fatalf("expected empty download, got %q", data)
	}
}

func TestInvalidRecords(t *testing.T) {
	h := testHandler(1)
	long := strings.Repeat("a", 64<<10)
	mixed := "09373664099 7"
	special := "quote \" slash \\ tab\t and <tag>"
	got := clean(t, h,
		part{"a.txt", "bad\n" + mixed + "\n" + special + "\n" + long + "\n"},
		part{"b.csv", "\"two\nlines\",bad,,شماره\n"},
	)
	want := []string{"bad", mixed, special, long, "two\nlines", "bad", "شماره"}
	if !slices.Equal(got.Invalid, want) || !slices.Equal(got.Mobiles, []string{"09373664099"}) {
		t.Fatalf("invalid records or recovered number changed, counts %+v", got.Counts)
	}
}

func TestInvalidExcelValues(t *testing.T) {
	// Replace the first sheet with typed cells, preserving the rest of the workbook.
	book, err := zip.OpenReader("testdata/contacts.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	defer book.Close()
	var data bytes.Buffer
	out := zip.NewWriter(&data)
	for _, file := range book.File {
		if file.Name != "xl/worksheets/sheet1.xml" {
			if err := out.Copy(file); err != nil {
				t.Fatal(err)
			}
			continue
		}
		sheet, err := out.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		_, err = io.WriteString(sheet, `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
            <sheetData><row r="1">
                <c r="A1"><v>-9373664099</v></c>
                <c r="B1"><v>937366409.9</v></c>
                <c r="C1" t="b"><v>1</v></c>
                <c r="D1" t="d"><v>2026-01-02T03:04:05Z</v></c>
            </row></sheetData></worksheet>`)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	got := clean(t, testHandler(1), part{"typed.xlsx", data.String()})
	want := []string{"-9373664099", "937366409.9", "1", "2026-01-02T03:04:05Z"}
	if !slices.Equal(got.Invalid, want) || got.Counts.Valid != 3 {
		t.Fatalf("unexpected typed Excel values: %+v", got)
	}
}

func TestRequestFailures(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	h := testHandler(1)
	const maxRecord = 256 << 10
	valid := part{"valid.txt", "09373664099"}
	for _, tc := range []struct {
		file   part
		status int
	}{
		{part{"empty.txt", ""}, 400},
		{part{"other.pdf", "data"}, 415},
		{part{"invalid.csv", "\"unfinished"}, 422},
		{part{"invalid.xlsx", "09120000000"}, 422},
		{part{"invalid.xls", "09120000000"}, 422},
		{part{"long.txt", strings.Repeat("1", maxRecord+1)}, 413},
		{part{"long.csv", strings.Repeat("1", maxRecord+1)}, 413},
	} {
		for _, path := range []string{cleanPath, textPath} {
			data := perform(t, h, request(t, path, valid, tc.file), tc.status)
			if !json.Valid(data) || bytes.Contains(data, []byte(valid.data)) {
				t.Errorf("%s returned a partial or non-JSON response on failure", path)
			}
		}
	}
	perform(t, h, request(t, cleanPath), 400)
	bad := request(t, cleanPath, valid)
	bad.Header.Set("Content-Type", "text/plain")
	perform(t, h, bad, 415)
	cfg := testConfig(1)
	cfg.MaxFileBytes = 512
	h = server.New(cfg, slog.New(slog.DiscardHandler))
	epilogue := request(t, cleanPath, valid)
	epilogue.ContentLength = -1
	epilogue.Body = io.NopCloser(io.MultiReader(epilogue.Body, strings.NewReader(strings.Repeat("x", (1<<20)+10*512))))
	perform(t, h, epilogue, 413)
	for _, chunked := range []bool{false, true} {
		r := request(t, textPath, part{"big.txt", strings.Repeat("1", 2048)})
		if chunked {
			r.ContentLength = -1
		}
		perform(t, h, r, 413)
	}
	if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
		t.Fatal("failed requests left files behind")
	}
}

type disconnectReader func()

func (disconnect disconnectReader) Read([]byte) (int, error) {
	disconnect()
	return 0, io.ErrUnexpectedEOF
}

func TestInterruptedUpload(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	h := testHandler(1)
	first := part{"first.txt", "09373664099"}
	for _, path := range []string{cleanPath, textPath} {
		r := request(t, path, first, part{"second.txt", strings.Repeat("x", 32<<10)})
		// Interrupt the second file after several multipart read buffers.
		partial := io.LimitReader(r.Body, r.ContentLength-(16<<10))
		disconnected := false
		r.Body = io.NopCloser(io.MultiReader(partial, disconnectReader(func() {
			disconnected = true
			if runtime.GOOS != "windows" {
				files, err := filepath.Glob(filepath.Join(tmp, "number-cleaner-*", "*"))
				if err != nil || len(files) != 0 {
					t.Error("upload files were still linked during a partial upload")
				}
			}
		})))
		data := perform(t, h, r, http.StatusBadRequest)
		if !disconnected || !json.Valid(data) || bytes.Contains(data, []byte(first.data)) {
			t.Errorf("%s did not reject the entire interrupted batch", path)
		}
		if entries, err := os.ReadDir(tmp); err != nil || len(entries) != 0 {
			t.Errorf("%s left request data behind after disconnect", path)
		}
	}
}

func TestUploadLimits(t *testing.T) {
	// Use a smaller configured limit to exercise ten full files without
	// exceeding the separate 256 MiB decoded-data limit.
	cfg := testConfig(1)
	cfg.MaxFileBytes = 1 << 20
	h := server.New(cfg, slog.New(slog.DiscardHandler))
	row := "09373664099" + strings.Repeat(" ", 1012) + "\n"
	full := part{"full.txt", strings.Repeat(row, 1024)}
	tenFiles := slices.Repeat([]part{full}, 10)
	elevenFiles := slices.Repeat([]part{{"small.txt", "09120000000"}}, 11)
	for _, path := range []string{cleanPath, textPath} {
		data := perform(t, h, request(t, path, tenFiles...), http.StatusOK)
		if path == cleanPath {
			var result cleanResult
			if err := json.Unmarshal(data, &result); err != nil || result.Counts.Valid != 10*1024 ||
				result.Counts.Unique != 1 || result.Invalid == nil || len(result.Invalid) != 0 {
				t.Fatalf("%s failed to combine ten full-size files", path)
			}
		} else if string(data) != "09373664099\n" {
			t.Fatalf("unexpected combined download %q", data)
		}
		perform(t, h, request(t, path, elevenFiles...), http.StatusRequestEntityTooLarge)
	}
}

func TestUploadFileSize(t *testing.T) {
	h := testHandler(1)
	// Each row is 1 KiB, so the file is exactly 30 MiB.
	row := "09373664099" + strings.Repeat(" ", 1012) + "\n"
	over := part{"over.txt", strings.Repeat(row, 30*1024) + "x"}
	full := part{"full.txt", over.data[:len(over.data)-1]}
	for _, path := range []string{cleanPath, textPath} {
		perform(t, h, request(t, path, full), http.StatusOK)
		r := request(t, path, part{"small.txt", "09120000000"}, over)
		if path == textPath {
			r.ContentLength = -1
		}
		data := perform(t, h, r, http.StatusRequestEntityTooLarge)
		if !bytes.Contains(data, []byte("file exceeds the per-file size limit")) || bytes.Contains(data, []byte("09120000000")) {
			t.Fatalf("%s returned an unexpected response for an oversized file", path)
		}
	}
}

func TestCompressedLimit(t *testing.T) {
	var data bytes.Buffer
	z := zip.NewWriter(&data)
	entry, err := z.CreateHeader(&zip.FileHeader{Name: "xl/sharedStrings.xml", Method: zip.Deflate})
	if err != nil {
		t.Fatal(err)
	}
	block := make([]byte, 1<<20)
	for range 33 {
		if _, err := entry.Write(block); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	perform(t, testHandler(1), request(t, textPath, part{"compressed.xlsx", data.String()}), 413)
}

func TestConcurrentUploads(t *testing.T) {
	h := testHandler(16)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n := fmt.Sprintf("0912%07d", i)
			r := request(t, cleanPath, part{"same.txt", strings.Repeat(n+"\n", 5000)})
			<-start
			data := perform(t, h, r, 200)
			var result cleanResult
			if err := json.Unmarshal(data, &result); err != nil || result.Counts.Duplicates != 4999 ||
				!slices.Equal(result.Mobiles, []string{n}) {
				t.Error("uploads collided")
			}
		}()
	}
	close(start)
	wg.Wait()
}
