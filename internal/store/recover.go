package store

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"path"
	"slices"
	"strings"
)

// load reconstrói o índice e apaga o que uma queda deixa pela metade: temporários, .body sem .meta e objeto cujo
// tamanho não bate. Só apaga arquivo com nome que o store gera, para um cache.dir errado não levar arquivo alheio.
func (s *Store) load() error {
	temporary, err := fs.ReadDir(s.root.FS(), "tmp")

	if err != nil {
		return err
	}

	for _, entry := range temporary {
		if strings.HasPrefix(entry.Name(), temporaryPrefix) {
			s.root.Remove("tmp/" + entry.Name())
		}
	}

	found, err := s.stored(".meta")

	if err != nil {
		return err
	}

	type saved struct {
		meta       Meta
		headerSize int64
	}

	var objects []saved

	for _, name := range found {
		encoded, err := s.root.ReadFile(name)

		if err != nil {
			return err
		}

		var meta Meta

		if json.Unmarshal(encoded, &meta) != nil || objectName(meta.Variant)+".meta" != name {
			s.root.Remove(name)

			continue
		}

		info, err := s.root.Stat(objectName(meta.Variant) + ".body")

		if err != nil || info.Size() != meta.Size {
			s.root.Remove(name)

			continue
		}

		objects = append(objects, saved{meta: meta, headerSize: int64(len(encoded))})
	}

	// O último uso não é gravado: depois de reiniciar, o mais antigo na origem sai primeiro.
	slices.SortFunc(objects, func(a, b saved) int { return a.meta.ResponseTime.Compare(b.meta.ResponseTime) })

	for _, object := range objects {
		s.index(object.meta, object.headerSize)
	}

	bodies, err := s.stored(".body")

	if err != nil {
		return err
	}

	for _, name := range bodies {
		if _, err := s.root.Stat(strings.TrimSuffix(name, ".body") + ".meta"); errors.Is(err, fs.ErrNotExist) {
			s.root.Remove(name)
		}
	}

	// max_size pode ter diminuído desde a última execução.
	return s.reserve(0)
}

// stored lista os arquivos de objects/ com a extensão pedida e nome que o store gera.
func (s *Store) stored(extension string) ([]string, error) {
	found, err := fs.Glob(s.root.FS(), "objects/*/*"+extension)

	return slices.DeleteFunc(found, func(name string) bool {
		sum, err := hex.DecodeString(strings.TrimSuffix(path.Base(name), extension))

		return err != nil || len(sum) != 32
	}), err
}
