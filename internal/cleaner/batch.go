package cleaner

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"hash/maphash"
	"io"
	"os"

	"number-cleaner/internal/tempfile"
)

const (
	maxNumbers = 10_000_000
	shardBlock = 32 << 10
)

type Format int

const (
	JSON Format = iota
	Text
)

type counts struct {
	Records    int `json:"records"`
	Invalid    int `json:"invalid"`
	Valid      int `json:"valid"`
	Duplicates int `json:"duplicates"`
	Unique     int `json:"unique"`
	Mobiles    int `json:"mobiles"`
	Phones     int `json:"phones"`
}

// One batch spans all files, sheets and columns of a single HTTP request.
// Equal keys always land together. A fresh seed makes the partitioning
// unpredictable to callers, including those submitting crafted numbers.
type Batch struct {
	format                   Format
	ctx                      context.Context
	dir                      string
	seed                     maphash.Seed
	shards                   [64]shard
	counts                   counts
	decoded                  int64
	positions                int64
	mobiles, phones, invalid jsonList
}

func NewBatch(ctx context.Context, dir string, format Format) *Batch {
	return &Batch{ctx: ctx, dir: dir, format: format, seed: maphash.MakeSeed()}
}

// Load validates every file before the server starts writing a response.
func (b *Batch) Load(files []Upload) error {
	for _, file := range files {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if err := b.readFile(file); err != nil {
			return err
		}
	}
	if b.format == JSON {
		return b.prepareJSON()
	}
	return b.ctx.Err()
}

func (b *Batch) Write(w io.Writer) error {
	if b.format == JSON {
		return b.writeJSON(w)
	}
	return b.writeText(w)
}

func (b *Batch) Close() {
	for i := range b.shards {
		if f := b.shards[i].file; f != nil {
			f.Close()
		}
	}
	for _, list := range []*jsonList{&b.mobiles, &b.phones, &b.invalid} {
		if list.file != nil {
			list.file.Close()
		}
	}
}

func (b *Batch) record(raw []byte) error {
	return b.recordValue(raw, raw)
}

func (b *Batch) recordValue(value, source []byte) error {
	if err := b.ctx.Err(); err != nil {
		return err
	}
	b.counts.Records++
	b.decoded += int64(len(source))
	if b.counts.Records > maxNumbers || b.decoded > 256<<20 || len(source) > maxRecord {
		return ErrLimit
	}
	invalid, err := parseRecord(value, b.add)
	if err != nil || !invalid {
		return err
	}
	b.counts.Invalid++
	if b.format == Text {
		return nil
	}
	encoded, err := json.Marshal(string(source))
	if err != nil {
		return err
	}
	return b.invalid.append(b.dir, encoded)
}

type shard struct {
	data []byte
	file *os.File
}

func (b *Batch) add(key uint64) error {
	b.counts.Valid++
	if b.counts.Valid > maxNumbers {
		return ErrLimit
	}
	if b.format == Text && !isMobile(key) {
		return nil
	}
	index := maphash.Comparable(b.seed, key) % uint64(len(b.shards))
	s := &b.shards[index]
	s.data = binary.LittleEndian.AppendUint64(s.data, key)
	if len(s.data) < shardBlock {
		return nil
	}
	if s.file == nil {
		f, err := tempfile.New(b.dir, "shard-")
		if err != nil {
			return err
		}
		s.file = f
	}
	_, err := s.file.Write(s.data)
	s.data = s.data[:0]
	return err
}

func (s *shard) collect(ctx context.Context, seen map[uint64]struct{}) error {
	insert := func(data []byte) {
		for len(data) >= 8 {
			seen[binary.LittleEndian.Uint64(data)] = struct{}{}
			data = data[8:]
		}
	}
	insert(s.data)
	if s.file == nil {
		return nil
	}
	if _, err := s.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	// Only complete, fixed-size blocks are spilled. A short block is an error.
	block := s.data[:shardBlock]
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, err := io.ReadFull(s.file, block)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		insert(block)
	}
}

// Deduplicate a single partition at a time. Even a file full of repetitions
// needs just one map entry.
func (b *Batch) forEachUnique(emit func(uint64) error) error {
	seen := make(map[uint64]struct{})
	for i := range b.shards {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		clear(seen)
		if err := b.shards[i].collect(b.ctx, seen); err != nil {
			return err
		}
		for key := range seen {
			if err := emit(key); err != nil {
				return err
			}
		}
	}
	return b.ctx.Err()
}
