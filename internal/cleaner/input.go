package cleaner

import (
	"archive/zip"
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"path"
	"strconv"
	"strings"

	excel "github.com/jloor/go-excel-reader"
)

const maxRecord = 256 << 10

var (
	ErrLimit  = errors.New("input exceeds processing limits")
	ErrFormat = errors.New("malformed or unsupported file contents")
)

type Upload struct {
	File io.ReaderAt
	Ext  string
	Size int64
}

func (b *Batch) readFile(u Upload) error {
	f := io.NewSectionReader(u.File, 0, u.Size)
	switch u.Ext {
	case ".xlsx":
		if err := checkArchive(f, u.Size); err != nil {
			return err
		}
		book, err := excel.OpenXLSX(f, excel.WithErrorValues(true))
		if err != nil {
			return ErrFormat
		}
		return b.workbook(book)
	case ".xls":
		book, err := excel.OpenXLS(f, excel.WithErrorValues(true))
		if err != nil {
			return ErrFormat
		}
		return b.workbook(book)
	}

	src := bufio.NewReader(f)
	if prefix, _ := src.Peek(3); bytes.Equal(prefix, []byte{0xef, 0xbb, 0xbf}) {
		src.Discard(3)
	}
	if u.Ext == ".csv" {
		return b.csv(src)
	}
	scanner := bufio.NewScanner(src)
	scanner.Buffer(make([]byte, 4096), maxRecord+2)
	for scanner.Scan() {
		if err := b.record(scanner.Bytes()); err != nil {
			return err
		}
	}
	if errors.Is(scanner.Err(), bufio.ErrTooLong) {
		return ErrLimit
	}
	return scanner.Err()
}

func (b *Batch) csv(src *bufio.Reader) error {
	// Limit a logical record, including quoted newlines, before encoding/csv
	// can grow its internal buffers to the size of the entire upload.
	window := &io.LimitedReader{R: src, N: maxRecord + 1}
	r := csv.NewReader(window)
	r.FieldsPerRecord = -1
	r.ReuseRecord = true
	sample, _ := src.Peek(src.Size())
	r.Comma = delimiter(sample)
	for {
		start := r.InputOffset()
		row, err := r.Read()
		if r.InputOffset()-start > maxRecord || window.N == 0 && err != nil {
			return ErrLimit
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrFormat
		}
		window.N = maxRecord + 1
		for _, field := range row {
			if field != "" {
				if err := b.record([]byte(field)); err != nil {
					return err
				}
			}
		}
	}
}

func delimiter(sample []byte) rune {
	quoted := false
	for _, c := range sample {
		if c == '"' {
			quoted = !quoted
		} else if !quoted {
			switch c {
			case ',', ';', '\t':
				return rune(c)
			case '\n':
				return ','
			}
		}
	}
	return ','
}

// ZIP sizes are checked before the Excel reader builds shared strings.
// archive/zip also enforces each declared size during decompression.
func checkArchive(f io.ReaderAt, size int64) error {
	z, err := zip.NewReader(f, size)
	if err != nil {
		return ErrFormat
	}
	if len(z.File) > 4096 {
		return ErrLimit
	}
	remaining := uint64(128 << 20)
	for _, entry := range z.File {
		n := entry.UncompressedSize64
		name := path.Clean("/" + strings.ToLower(entry.Name))
		if n > remaining || (!strings.HasPrefix(name, "/xl/worksheets/") && n > 32<<20) {
			return ErrLimit
		}
		remaining -= n
	}
	return nil
}

func (b *Batch) workbook(book excel.Reader) error {
	defer book.Close()
	if book.SheetCount() == 0 {
		return ErrFormat
	}
	if book.SheetCount() > 256 {
		return ErrLimit
	}
	for book.NextSheet() {
		for book.Read() {
			if err := b.ctx.Err(); err != nil {
				return err
			}
			// Sparse worksheets can expand to millions of implicit blank rows
			// or columns. Bound the work even when no records are emitted.
			width := book.FieldCount()
			b.positions += int64(max(1, width))
			if book.RowIndex() >= 1<<20 || width > 1<<14 || b.positions > 64_000_000 {
				return ErrLimit
			}
			for col := 0; col < width; col++ {
				cell, _ := book.Cell(col)
				if cell.Value == nil || cell.Value == "" {
					continue
				}
				if len(cell.Raw) > maxRecord {
					return ErrLimit
				}
				source := []byte(cell.Raw)
				var value []byte
				if _, ok := cell.Value.(string); ok {
					value = source
				} else if n, ok := book.GetInt(col); ok && n >= 0 {
					value = strconv.AppendInt(nil, n, 10)
				}
				// Dates, booleans, negative and fractional numbers are invalid.
				// Keep their source text for the response, but never parse it as digits.
				if err := b.recordValue(value, source); err != nil {
					return err
				}
			}
		}
	}
	if book.Err() != nil {
		return ErrFormat
	}
	return nil
}
