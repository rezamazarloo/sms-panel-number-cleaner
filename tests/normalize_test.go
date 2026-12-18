package tests

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"number-cleaner/internal/cleaner"
)

func TestNormalization(t *testing.T) {
	const mobile = "09373664099"
	for _, input := range []string{
		"09373664099", "9373664099", "989373664099", "+989373664099",
		"0098 937 3664 099", "98-937-3664-099", "937-366-4099",
		"۰۹۳۷۳۶۶۴۰۹۹", "٠٩٣٧٣٦٦٤٠٩٩", "(0937) 366|4099",
	} {
		checkRecord(t, input, []string{mobile}, false)
	}
	for _, input := range []string{"", "----", "123", "00000000000", "x09373664099", "شماره 09373664099", "09373664099\x00", "09373664099\xff"} {
		checkRecord(t, input, nil, true)
	}
	checkRecord(t, "09373664099,02112345678", []string{mobile, "02112345678"}, false)
	checkRecord(t, "09373664099 7", []string{mobile}, true)
}

func checkRecord(t *testing.T, input string, want []string, invalid bool) {
	t.Helper()
	got := clean(t, testHandler(1), part{"row.txt", input + "\n"})
	if !slices.Equal(want, slices.Concat(got.Mobiles, got.Phones)) {
		t.Errorf("parse %q: got %v %v, want %v", input, got.Mobiles, got.Phones, want)
	}
	var rejected []string
	if invalid {
		rejected = []string{strings.ToValidUTF8(input, "�")}
	}
	if !slices.Equal(got.Invalid, rejected) {
		t.Errorf("parse %q: got invalid %q, want %q", input, got.Invalid, rejected)
	}
}

func TestSpillAndTextDownload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "upload.txt")
	data := strings.Repeat("09373664099\nbad\n", 10000)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	b := cleaner.NewBatch(context.Background(), dir, cleaner.Text)
	defer b.Close()
	if err := b.Load([]cleaner.Upload{{Path: path, Ext: ".txt", Size: int64(len(data))}}); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	if err := b.Write(&out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "09373664099\n" {
		t.Fatal("disk and in-memory records did not deduplicate together")
	}
	if lists, err := filepath.Glob(filepath.Join(dir, "list-*")); err != nil || len(lists) != 0 {
		t.Fatal("text download created JSON lists")
	}
}
