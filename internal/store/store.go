// Package store guarda objetos em disco: <dir>/objects/ab/<sha256 da variante>.meta e .body.
// O objeto existe quando o .meta existe. Não há fsync: cache é descartável. max_size vale para corpos, metadados e
// escritas em andamento; cheio, sai o objeto usado há mais tempo.
package store

import (
	"container/list"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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
	temporaryPrefix = "edgeling-"
	maxVariants     = 64
	maxUnused       = 10_000
)

// ponytail: um mutex para tudo. Se a disputa aparecer no perfil, dividir o índice por variante.
type Store struct {
	// OnEvict, se definido, é chamado a cada objeto expulso, com a trava do store. Defina antes de usar.
	OnEvict func()

	mutex    sync.Mutex
	root     *os.Root
	maxBytes int64
	bytes    int64 // corpos publicados
	used     int64 // corpos e .meta publicados
	inflight int64 // reservado por escritas em andamento
	objects  map[string]*object
	recency  *list.List // variantes, a usada por último na frente
	urls     map[string]*url
}

type object struct {
	meta       Meta
	headerSize int64 // do .meta
	recency    *list.Element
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

	s := &Store{root: root, maxBytes: maxBytes, objects: map[string]*object{}, recency: list.New(), urls: map[string]*url{}}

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

	found, ok := s.objects[variant]

	if !ok {
		return Meta{}, nil, false
	}

	meta := found.meta
	// Um open só, sem os.Root, que abre um nível por vez e levava metade do processador de um acerto. O nome é um
	// SHA-256 calculado aqui: não há o que escapar do diretório.
	file, err := os.Open(filepath.Join(s.root.Name(), objectName(variant)+".body"))

	if err == nil {
		info, statErr := file.Stat()

		if statErr == nil && info.Size() == meta.Size {
			s.recency.MoveToFront(found.recency)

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

// MaxStamp é o maior carimbo guardado, para o relógio de purge partir dele depois de um reinício.
func (s *Store) MaxStamp() (stamp uint64) {
	s.mutex.Lock()
	defer s.mutex.Unlock()

	for _, stored := range s.objects {
		stamp = max(stamp, stored.meta.Stamp)
	}

	return stamp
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

	if current, ok := s.objects[variant]; !ok || current.meta.ID != m.ID {
		return ErrReplaced
	}

	// O .meta novo convive com o antigo até o rename.
	size := int64(len(encoded))

	if err := s.reserve(size); err != nil {
		return err
	}

	defer func() { s.inflight -= size }()

	// A própria expulsão pode ter levado este objeto.
	current, ok := s.objects[variant]

	if !ok {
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

	s.used += size - current.headerSize
	current.meta, current.headerSize = m, size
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

func (s *Store) index(m Meta, headerSize int64) {
	s.objects[m.Variant] = &object{meta: m, headerSize: headerSize, recency: s.recency.PushFront(m.Variant)}
	s.bytes += m.Size
	s.used += m.Size + headerSize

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
	found, ok := s.objects[variant]

	if !ok {
		return
	}

	s.root.Remove(objectName(variant) + ".meta")
	s.root.Remove(objectName(variant) + ".body")
	delete(s.objects, variant)
	s.recency.Remove(found.recency)
	s.bytes -= found.meta.Size
	s.used -= found.meta.Size + found.headerSize

	entry := s.urls[found.meta.Primary]
	entry.variants = slices.DeleteFunc(entry.variants, func(kept string) bool { return kept == variant })

	if len(entry.variants) == 0 {
		delete(s.urls, found.meta.Primary)
	}
}

func objectName(variant string) string {
	sum := sha256.Sum256([]byte(variant))
	encoded := hex.EncodeToString(sum[:])

	return "objects/" + encoded[:2] + "/" + encoded
}
