package purge

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func open(t *testing.T, dir string) *Marks {
	t.Helper()

	marks, err := Open(dir)

	if err != nil {
		t.Fatal(err)
	}

	return marks
}

func apply(t *testing.T, m *Marks, kind, value string) Record {
	t.Helper()

	r := Record{Epoch: m.Epoch(), Seq: m.Stamp(), Kind: kind, Value: value}
	applied, err := m.Apply(r)

	if !applied || err != nil {
		t.Fatalf("Apply(%s %q) = %v, %v", kind, value, applied, err)
	}

	return r
}

func TestMarksValid(t *testing.T) {
	tests := []struct {
		name, kind, value, primary string
		tags                       []string
		valid                      bool
	}{
		{"url", KindURL, "http://site.test/a", "http://site.test/a", nil, false},
		{"url in the other scheme", KindURL, "https://site.test/a", "http://site.test/a", nil, false},
		{"url with another query", KindURL, "http://site.test/a", "http://site.test/a?v=2", nil, true},
		{"url of another host", KindURL, "http://site.test/a", "http://outro.test/a", nil, true},
		{"tag", KindTag, "produto", "http://site.test/a", []string{"home", "produto"}, false},
		{"another tag", KindTag, "produto", "http://site.test/a", []string{"home"}, true},
		{"prefix", KindPrefix, "https://site.test/docs/", "http://site.test/docs/a?b=1", nil, false},
		{"outside the prefix", KindPrefix, "https://site.test/docs/", "http://site.test/doc", nil, true},
		{"all", KindAll, "", "http://site.test/a", nil, false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m := open(t, t.TempDir())
			before := m.Stamp()
			apply(t, m, test.kind, test.value)

			if got := m.Valid(test.primary, test.tags, before); got != test.valid {
				t.Errorf("before the purge: Valid = %v, want %v", got, test.valid)
			}

			if !m.Valid(test.primary, test.tags, m.Stamp()) {
				t.Error("a search started after the purge is invalid")
			}
		})
	}

	t.Run("same stamp as the mark", func(t *testing.T) {
		m := open(t, t.TempDir())
		now := time.Unix(1000, 0)
		m.now = func() time.Time { return now }
		apply(t, m, KindAll, "")
		mark := m.entries[0].Stamp

		if m.Valid("http://site.test/", nil, mark) || !m.Valid("http://site.test/", nil, mark+1) {
			t.Error("a stamp equal to the mark must be invalid")
		}
	})
}

func TestApplySameRecordOnce(t *testing.T) {
	m := open(t, t.TempDir())
	r := apply(t, m, KindURL, "http://site.test/a")
	after := m.Stamp()

	if applied, err := m.Apply(r); applied || err != nil {
		t.Fatalf("again: %v, %v", applied, err)
	}

	if !m.Valid("http://site.test/a", nil, after) {
		t.Error("the repeated record purged again")
	}

	if _, err := m.Apply(Record{Seq: 1, Kind: "host", Value: "site.test"}); err == nil {
		t.Error("unknown kind accepted")
	}
}

func TestStampMonotonicUnderClockStepBack(t *testing.T) {
	dir := t.TempDir()
	m := open(t, dir)
	now := time.Now()
	m.now = func() time.Time { return now }
	fetched := m.Stamp()

	now = now.Add(-time.Hour)
	apply(t, m, KindURL, "http://site.test/a")

	if m.Valid("http://site.test/a", nil, fetched) {
		t.Error("the object survived a purge because the clock went back")
	}

	next := m.Stamp()

	if !m.Valid("http://site.test/a", nil, next) {
		t.Error("a search after the purge is invalid")
	}

	reopened := open(t, dir)
	reopened.now = m.now

	if stamp := reopened.Stamp(); reopened.Valid("http://site.test/a", nil, fetched) || !reopened.Valid("http://site.test/a", nil, stamp) {
		t.Errorf("after restart: stamp = %d", stamp)
	}

	reopened.Observe(next + 1000)

	if stamp := reopened.Stamp(); stamp <= next+1000 {
		t.Errorf("stamp = %d, want past the observed one", stamp)
	}
}

func TestJournalReplay(t *testing.T) {
	dir := t.TempDir()
	m := open(t, dir)
	before := m.Stamp()
	apply(t, m, KindURL, "https://site.test/a")
	apply(t, m, KindTag, "produto")
	apply(t, m, KindPrefix, "http://site.test/docs/")
	after := m.Stamp()
	reopened := open(t, dir)

	for _, stamp := range []uint64{before, after} {
		for _, probe := range []struct {
			primary string
			tags    []string
		}{
			{"http://site.test/a", nil},
			{"http://site.test/b", []string{"produto"}},
			{"http://site.test/docs/x", nil},
			{"http://site.test/b", nil},
		} {
			if got, want := reopened.Valid(probe.primary, probe.tags, stamp), m.Valid(probe.primary, probe.tags, stamp); got != want {
				t.Errorf("%v at %d: Valid = %v, want %v", probe, stamp, got, want)
			}
		}
	}

	if reopened.Epoch() != m.Epoch() {
		t.Errorf("epoch = %d, want %d", reopened.Epoch(), m.Epoch())
	}
}

// Uma linha sem fim é de um purge que nunca respondeu 200; uma linha estragada no meio pode ser de um que respondeu.
func TestJournalDamage(t *testing.T) {
	tests := []struct {
		name, tail string
		untouched  bool
	}{
		{"cut in the middle of a write", `{"stamp":99,"ki`, true},
		{"unreadable line", "lixo\n", false},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			m := open(t, dir)
			apply(t, m, KindURL, "http://site.test/a")
			cached := m.Stamp()

			file, err := os.OpenFile(filepath.Join(dir, "purge.log"), os.O_WRONLY|os.O_APPEND, 0)

			if err != nil {
				t.Fatal(err)
			}

			file.WriteString(test.tail)
			file.Close()

			reopened := open(t, dir)

			if got := reopened.Valid("http://site.test/outro", nil, cached); got != test.untouched {
				t.Errorf("unrelated object: Valid = %v, want %v", got, test.untouched)
			}

			if same := reopened.Epoch() == m.Epoch(); same != test.untouched {
				t.Errorf("same epoch = %v, want %v", same, test.untouched)
			}

			apply(t, reopened, KindURL, "http://site.test/b")
			final := open(t, dir)

			if records, _, _ := final.Since(final.Epoch(), 0); len(records) != 2 {
				t.Errorf("records = %v", records)
			}
		})
	}
}

func TestJournalRecoversAfterWriteFailure(t *testing.T) {
	dir := t.TempDir()
	m := open(t, dir)
	path := filepath.Join(dir, "purge.log")
	cached := m.Stamp()

	// Um diretório no lugar do arquivo recusa a escrita.
	os.Remove(path)

	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}

	r := Record{Seq: 1, Kind: KindURL, Value: "http://site.test/a"}

	if applied, err := m.Apply(r); !applied || err == nil {
		t.Fatalf("Apply = %v, %v", applied, err)
	}

	if m.Valid("http://site.test/a", nil, cached) {
		t.Error("the mark does not hold in memory")
	}

	// O mesmo registro de novo ainda não está no disco.
	if applied, err := m.Apply(r); applied || err == nil {
		t.Fatalf("again = %v, %v", applied, err)
	}

	os.Remove(path)
	apply(t, m, KindURL, "http://site.test/b")

	if open(t, dir).Valid("http://site.test/a", nil, cached) {
		t.Error("the purge that failed was never written")
	}
}

func TestJournalCompactionFloor(t *testing.T) {
	dir := t.TempDir()

	// Escrito direto: 100.000 chamadas a Apply fariam 100.000 fsync.
	var journal bytes.Buffer

	encoder := json.NewEncoder(&journal)
	encoder.Encode(header{Epoch: 7})

	for i := range uint64(maxRecords) {
		encoder.Encode(entry{Stamp: 1000 + i, Record: Record{Epoch: 7, Seq: i + 1, Kind: KindTag, Value: "t"}})
	}

	if err := os.WriteFile(filepath.Join(dir, "purge.log"), journal.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	m := open(t, dir)

	if !m.Valid("http://site.test/a", nil, 1) {
		t.Fatal("invalid before the compaction")
	}

	apply(t, m, KindTag, "outra")

	if len(m.entries) > maxRecords {
		t.Errorf("records = %d", len(m.entries))
	}

	reopened := open(t, dir)

	for name, marks := range map[string]*Marks{"memory": m, "disk": reopened} {
		if marks.Valid("http://site.test/a", nil, 1) || !marks.Valid("http://site.test/a", nil, marks.Stamp()) {
			t.Errorf("%s: the floor is not applied", name)
		}

		if _, _, gap := marks.Since(marks.Epoch(), 0); !gap {
			t.Errorf("%s: a reader left behind the floor was not told", name)
		}
	}
}

func TestSince(t *testing.T) {
	m := open(t, t.TempDir())
	first := apply(t, m, KindTag, "a")
	_, next, gap := m.Since(m.Epoch(), 0)

	if next != 1 || gap {
		t.Fatalf("next = %d, gap = %v", next, gap)
	}

	second := apply(t, m, KindTag, "b")
	records, next, gap := m.Since(m.Epoch(), 1)

	if !slices.Equal(records, []Record{second}) || next != 2 || gap {
		t.Errorf("records = %v, next = %d, gap = %v", records, next, gap)
	}

	if records, _, _ := m.Since(m.Epoch(), 0); !slices.Equal(records, []Record{first, second}) {
		t.Errorf("all = %v", records)
	}

	for name, probe := range map[string][2]uint64{"another epoch": {m.Epoch() + 1, 0}, "past the end": {m.Epoch(), 9}} {
		if records, next, gap := m.Since(probe[0], probe[1]); !gap || next != 2 || records != nil {
			t.Errorf("%s: records = %v, next = %d, gap = %v", name, records, next, gap)
		}
	}
}
