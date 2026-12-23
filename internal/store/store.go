// Package store guarda objetos em disco: <dir>/objects/ab/<sha256 da variante>.meta e .body.
// O objeto existe quando o .meta existe. Não há fsync: cache é descartável.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

// Meta descreve um objeto. VaryNames são os nomes que formam a chave, em minúsculas. ID identifica o corpo.
type Meta struct {
	ID           string
	Primary      string
	Variant      string
	Status       int
	Header       http.Header
	VaryNames    []string
	Tags         []string
	RequestTime  time.Time
	ResponseTime time.Time
	Stamp        uint64
	Size         int64
}

var (
	ErrFull     = errors.New("cache cheio")
	ErrReplaced = errors.New("o objeto mudou durante a revalidação")
)

const (
	temporaryPrefix = "borda-"
	maxVariants     = 64
	maxUnused       = 10_000
)

// ponytail: sem expulsão. Cheio, para de gravar até a T5 trazer o LRU.
type Store struct {
	mutex    sync.Mutex
	root     *os.Root
	maxBytes int64
	bytes    int64
	inflight int64
	objects  map[string]Meta
	urls     map[string]*url
}

// url guarda o que vale para todas as variantes de uma chave primária.
type url struct {
	names    []string
	variants []string // da mais antiga para a mais nova
}

func Open(dir string, maxBytes int64) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("criar diretório do cache: %w", err)
	}

	root, err := os.OpenRoot(dir)

	if err != nil {
		return nil, fmt.Errorf("abrir diretório do cache: %w", err)
	}

	s := &Store{root: root, maxBytes: maxBytes, objects: map[string]Meta{}, urls: map[string]*url{}}

	for _, sub := range []string{"objects", "tmp"} {
		if err := root.MkdirAll(sub, 0o700); err != nil {
			return nil, fmt.Errorf("criar %s no cache: %w", sub, err)
		}
	}

	if err := s.load(); err != nil {
		return nil, fmt.Errorf("ler o cache: %w", err)
	}

	return s, nil
}

func (s *Store) VaryNames(primary string) ([]string, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	entry, ok := s.urls[primary]

	if !ok {
		return nil, false
	}

	return entry.names, true
}

// Get devolve o corpo já aberto; quem chama fecha. Regravar a variante não muda um arquivo aberto.
func (s *Store) Get(variant string) (Meta, *os.File, bool) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	meta, ok := s.objects[variant]

	if !ok {
		return Meta{}, nil, false
	}

	file, err := s.root.Open(objectName(variant) + ".body")

	if err == nil {
		info, statErr := file.Stat()

		if statErr == nil && info.Size() == meta.Size {
			return meta, file, true
		}

		file.Close()
	}

	s.forget(variant)

	return Meta{}, nil, false
}

func (s *Store) Stats() (objects int, bytes int64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	return len(s.objects), s.bytes
}

// UpdateMeta troca só os metadados, depois de um 304. O m.ID diz de qual corpo eles são: se outro já ocupou a variante,
// nada muda e a resposta é ErrReplaced.
func (s *Store) UpdateMeta(variant string, m Meta) error {
	encoded, err := json.Marshal(m)

	if err != nil {
		return fmt.Errorf("codificar metadados: %w", err)
	}

	s.mutex.Lock()
	defer s.mutex.Unlock()

	current, ok := s.objects[variant]

	if !ok || current.ID != m.ID {
		return ErrReplaced
	}

	temporary := "tmp/" + temporaryPrefix + rand.Text()

	if err := s.root.WriteFile(temporary, encoded, 0o600); err != nil {
		s.root.Remove(temporary)

		return fmt.Errorf("gravar metadados: %w", err)
	}

	if err := s.root.Rename(temporary, objectName(variant)+".meta"); err != nil {
		s.root.Remove(temporary)

		return fmt.Errorf("publicar metadados: %w", err)
	}

	s.objects[variant] = m
	s.learn(m.Primary, m.VaryNames)

	return nil
}

// LearnVary registra o Vary antes de o objeto existir, para quem chega durante a busca já montar a chave certa.
func (s *Store) LearnVary(primary string, names []string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.learn(primary, names)
}

func (s *Store) Delete(variant string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	s.forget(variant)
}

// DeletePrimary apaga todas as variantes da URL.
func (s *Store) DeletePrimary(primary string) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	if entry, ok := s.urls[primary]; ok {
		for _, variant := range slices.Clone(entry.variants) {
			s.forget(variant)
		}
	}
}

func (s *Store) Clear() {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	for variant := range s.objects {
		s.forget(variant)
	}
}

func (s *Store) index(m Meta) {
	s.objects[m.Variant] = m
	s.bytes += m.Size

	entry := s.learn(m.Primary, m.VaryNames)
	entry.variants = append(entry.variants, m.Variant)

	if len(entry.variants) > maxVariants {
		s.forget(entry.variants[0])
	}
}

// learn só acrescenta: um nome a menos na chave misturaria variantes já guardadas.
func (s *Store) learn(primary string, names []string) *url {
	entry, ok := s.urls[primary]

	if !ok {
		s.forgetUnused()
		entry = &url{}
		s.urls[primary] = entry
	}

	// Lista nova a cada vez: a anterior pode estar em uso por quem chamou VaryNames.
	names = slices.Concat(entry.names, names)
	slices.Sort(names)
	entry.names = slices.Compact(names)

	return entry
}

// forgetUnused limita as URLs que só têm Vary aprendido, sem objeto: um cliente pode inventar quantas quiser.
func (s *Store) forgetUnused() {
	if len(s.urls) < len(s.objects)+maxUnused {
		return
	}

	maps.DeleteFunc(s.urls, func(_ string, entry *url) bool { return len(entry.variants) == 0 })
}

func (s *Store) forget(variant string) {
	meta, ok := s.objects[variant]

	if !ok {
		return
	}

	s.root.Remove(objectName(variant) + ".meta")
	s.root.Remove(objectName(variant) + ".body")
	delete(s.objects, variant)
	s.bytes -= meta.Size

	entry := s.urls[meta.Primary]
	entry.variants = slices.DeleteFunc(entry.variants, func(kept string) bool { return kept == variant })

	if len(entry.variants) == 0 {
		delete(s.urls, meta.Primary)
	}
}

// ponytail: apaga só os temporários que são dele e reconstrói o índice. A T5 acrescenta a limpeza de .body órfão.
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

	found, err := fs.Glob(s.root.FS(), "objects/*/*.meta")

	if err != nil {
		return err
	}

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

		s.index(meta)
	}

	return nil
}

func objectName(variant string) string {
	sum := sha256.Sum256([]byte(variant))
	encoded := hex.EncodeToString(sum[:])

	return "objects/" + encoded[:2] + "/" + encoded
}
