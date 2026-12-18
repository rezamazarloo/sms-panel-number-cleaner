package cleaner

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"strconv"

	"number-cleaner/internal/tempfile"
)

// Write each mobile number directly to the response without creating a result file.
func (b *Batch) writeText(w io.Writer) error {
	out := bufio.NewWriterSize(w, 32<<10)
	var line [12]byte
	line[0] = '0'
	err := b.forEachUnique(func(key uint64) error {
		digits := strconv.AppendUint(line[:1], key, 10)
		_, err := out.Write(append(digits, '\n'))
		return err
	})
	if err != nil {
		return err
	}
	return out.Flush()
}

func (b *Batch) prepareJSON() error {
	err := b.forEachUnique(func(key uint64) error {
		if isMobile(key) {
			b.counts.Mobiles++
			return b.mobiles.appendNumber(b.dir, key)
		}
		b.counts.Phones++
		return b.phones.appendNumber(b.dir, key)
	})
	if err != nil {
		return err
	}
	b.counts.Unique = b.counts.Mobiles + b.counts.Phones
	b.counts.Duplicates = b.counts.Valid - b.counts.Unique
	for _, list := range []*jsonList{&b.mobiles, &b.phones, &b.invalid} {
		if list.file != nil {
			if err := list.writer.Flush(); err != nil {
				return err
			}
			if _, err := list.file.Seek(0, io.SeekStart); err != nil {
				return err
			}
		}
	}
	return b.ctx.Err()
}

// Spool JSON array contents until all counts and input errors are known.
// Never marshal a potentially multi-million-element slice into memory.
type jsonList struct {
	file   *os.File
	writer *bufio.Writer
}

func (l *jsonList) appendNumber(dir string, key uint64) error {
	var digits [13]byte
	digits[0], digits[1] = '"', '0'
	value := strconv.AppendUint(digits[:2], key, 10)
	return l.append(dir, append(value, '"'))
}

func (l *jsonList) append(dir string, encoded []byte) error {
	if l.file == nil {
		f, err := tempfile.New(dir, "list-")
		if err != nil {
			return err
		}
		l.file = f
		l.writer = bufio.NewWriterSize(f, 32<<10)
	} else if err := l.writer.WriteByte(','); err != nil {
		return err
	}
	_, err := l.writer.Write(encoded)
	return err
}

func (b *Batch) writeJSON(w io.Writer) error {
	header, err := json.Marshal(b.counts)
	if err != nil {
		return err
	}
	out := bufio.NewWriter(w)
	out.WriteString(`{"counts":`)
	out.Write(header)
	for _, field := range []struct {
		start string
		file  *os.File
	}{
		{`,"mobiles":[`, b.mobiles.file},
		{`,"phones":[`, b.phones.file},
		{`,"invalid":[`, b.invalid.file},
	} {
		out.WriteString(field.start)
		if field.file != nil {
			if _, err := io.Copy(out, field.file); err != nil {
				return err
			}
		}
		out.WriteByte(']')
	}
	out.WriteString("}\n")
	return out.Flush()
}
