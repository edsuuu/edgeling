package purge

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
)

const (
	journalName = "purge.log"
	maxRecords  = 100_000
)

// header é a primeira linha do diário; as outras são um entry cada.
type header struct {
	Epoch uint64 `json:"epoch"`
	Base  uint64 `json:"base,omitempty"`
	Floor uint64 `json:"floor,omitempty"`
}

func (m *Marks) load(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	m.path = filepath.Join(dir, journalName)
	content, err := os.ReadFile(m.path)

	if errors.Is(err, fs.ErrNotExist) {
		m.epoch = newEpoch()

		return m.rewrite()
	}

	if err != nil {
		return err
	}

	damaged, lost := m.replay(content)

	// Um registro perdido pode ser de um purge que respondeu 200: tudo o que veio antes deixa de valer. As posições
	// também mudaram, e a época nova avisa os outros nós.
	if lost {
		m.epoch = newEpoch()
		m.floor = m.next()
		slog.Warn("diário de purge estragado; o cache anterior deixa de valer", "path", m.path)
	}

	if m.compact() || damaged || lost {
		return m.rewrite()
	}

	return nil
}

// replay aplica o que dá para ler. damaged: o arquivo precisa ser regravado. lost: faltou um registro que pode ter
// sido confirmado. A última linha sem "\n" não conta: o fsync dela nunca respondeu.
func (m *Marks) replay(content []byte) (damaged, lost bool) {
	lines := bytes.Split(content, []byte("\n"))
	damaged = len(lines[len(lines)-1]) > 0
	lines = lines[:len(lines)-1]

	var first header

	if len(lines) == 0 || json.Unmarshal(lines[0], &first) != nil || first.Epoch == 0 {
		return true, true
	}

	m.epoch, m.base, m.floor, m.last = first.Epoch, first.Base, first.Floor, first.Floor

	for _, line := range lines[1:] {
		var applied entry

		if json.Unmarshal(line, &applied) != nil || applied.Kind == "" {
			lost = true

			continue
		}

		m.add(applied)
		m.last = max(m.last, applied.Stamp)
	}

	return damaged, lost
}

// append acrescenta um registro. Se não der, o arquivo pode ter ficado com meia linha: a saída é regravar tudo.
func (m *Marks) append(e entry) error {
	line, err := json.Marshal(e)

	if err == nil {
		// Sem O_CREATE: um arquivo novo ficaria sem cabeçalho.
		err = writeSynced(m.path, os.O_WRONLY|os.O_APPEND, append(line, '\n'))
	}

	if err != nil {
		return m.rewrite()
	}

	return nil
}

// rewrite grava o diário inteiro de novo.
func (m *Marks) rewrite() error {
	m.dirty = true

	var content bytes.Buffer

	encoder := json.NewEncoder(&content)

	if err := encoder.Encode(header{Epoch: m.epoch, Base: m.base, Floor: m.floor}); err != nil {
		return err
	}

	for _, applied := range m.entries {
		if err := encoder.Encode(applied); err != nil {
			return err
		}
	}

	if err := ReplaceFile(m.path, content.Bytes()); err != nil {
		return err
	}

	m.dirty = false

	return nil
}

// ReplaceFile troca o conteúdo de path de uma vez e só volta com ele no disco.
func ReplaceFile(path string, content []byte) (err error) {
	temporary := path + ".tmp"

	defer func() {
		if err != nil {
			os.Remove(temporary)
		}
	}()

	if err := writeSynced(temporary, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, content); err != nil {
		return err
	}

	if err := os.Rename(temporary, path); err != nil {
		return err
	}

	directory, err := os.Open(filepath.Dir(path))

	if err != nil {
		return err
	}

	defer directory.Close()

	return directory.Sync()
}

func writeSynced(path string, flag int, content []byte) (err error) {
	file, err := os.OpenFile(path, flag, 0o600)

	if err != nil {
		return err
	}

	defer func() { err = errors.Join(err, file.Close()) }()

	if _, err := file.Write(content); err != nil {
		return err
	}

	return file.Sync()
}
