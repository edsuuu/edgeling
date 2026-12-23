// Package purge guarda as marcas de invalidação e o diário delas. Um objeto ou um voo só pode ser usado se o
// carimbo de início da busca for maior que toda marca que se aplica a ele.
package purge

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	KindURL    = "url"
	KindTag    = "tag"
	KindPrefix = "prefix"
	KindAll    = "all"
)

// Record é um purge. Origin, Epoch e Seq dizem qual é: o mesmo registro aplicado de novo não purga outra vez.
// Value é a URL, o começo dela ou a tag.
type Record struct {
	Origin string `json:"origin,omitempty"`
	Epoch  uint64 `json:"epoch,omitempty"`
	Seq    uint64 `json:"seq,omitempty"`
	Kind   string `json:"kind"`
	Value  string `json:"value,omitempty"`
}

type identity struct {
	origin     string
	epoch, seq uint64
}

// entry é um registro aplicado neste nó, com o carimbo daqui.
type entry struct {
	Stamp uint64 `json:"stamp"`
	Record
}

// Marks é seguro para uso concorrente.
type Marks struct {
	path string
	now  func() time.Time

	// writing serializa Apply, para a ordem no diário ser a da memória. O fsync fica fora de mutex: acerto não
	// espera disco. dirty diz que o arquivo pode não ter tudo o que está em entries.
	writing sync.Mutex
	dirty   bool

	mutex    sync.RWMutex
	epoch    uint64
	base     uint64 // registros que a compactação já descartou
	floor    uint64 // o que começou até aqui é inválido
	all      uint64
	last     uint64
	entries  []entry
	urls     map[string]uint64
	tags     map[string]uint64
	prefixes map[string]uint64
	seen     map[identity]bool
}

// Open lê o diário de dir, ou cria um.
func Open(dir string) (*Marks, error) {
	m := &Marks{now: time.Now}
	m.reset()

	if err := m.load(dir); err != nil {
		return nil, fmt.Errorf("diário de purge: %w", err)
	}

	return m, nil
}

func (m *Marks) Epoch() uint64 {
	m.mutex.RLock()
	defer m.mutex.RUnlock()

	return m.epoch
}

// Stamp é o relógio em nanossegundos que nunca volta: um recuo do NTP deixaria objeto antigo valendo.
func (m *Marks) Stamp() uint64 {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	return m.next()
}

// Observe faz os próximos carimbos passarem de stamp, que já está gravado em algum objeto.
func (m *Marks) Observe(stamp uint64) {
	m.mutex.Lock()
	defer m.mutex.Unlock()

	m.last = max(m.last, stamp)
}

func (m *Marks) next() uint64 {
	m.last = max(uint64(m.now().UnixNano()), m.last+1)

	return m.last
}

// Apply marca e grava no diário com fsync antes de voltar. applied=false: o registro já tinha sido aplicado.
// Com err, a marca vale em memória, mas um reinício pode desfazê-la.
func (m *Marks) Apply(r Record) (applied bool, err error) {
	if !slices.Contains([]string{KindURL, KindTag, KindPrefix, KindAll}, r.Kind) {
		return false, fmt.Errorf("tipo de purge desconhecido %q", r.Kind)
	}

	m.writing.Lock()
	defer m.writing.Unlock()

	var added entry

	compacted := false

	m.mutex.Lock()

	if !m.seen[identity{r.Origin, r.Epoch, r.Seq}] {
		added = entry{Stamp: m.next(), Record: r}
		m.add(added)
		compacted = m.compact()
		applied = true
	}

	m.mutex.Unlock()

	// Só Apply muda entries, e writing está travado: daqui para baixo a leitura dispensa mutex.
	switch {
	case m.dirty || compacted:
		err = m.rewrite()
	case applied:
		err = m.append(added)
	}

	return applied, err
}

// Valid diz se o que começou a ser buscado em stamp ainda pode ser usado. O esquema de primary não conta.
func (m *Marks) Valid(primary string, tags []string, stamp uint64) bool {
	key := withoutScheme(primary)

	m.mutex.RLock()
	defer m.mutex.RUnlock()

	if stamp <= m.floor || stamp <= m.all || stamp <= m.urls[key] {
		return false
	}

	for _, tag := range tags {
		if stamp <= m.tags[tag] {
			return false
		}
	}

	// ponytail: varredura linear, a cada acerto. Com milhares de purges por prefixo, uma árvore de prefixos.
	for prefix, mark := range m.prefixes {
		if stamp <= mark && strings.HasPrefix(key, prefix) {
			return false
		}
	}

	return true
}

// Since devolve os registros a partir da posição index do diário e a posição seguinte. gap: o diário é outro
// (epoch) ou já descartou o que faltava ler. Espera a gravação em curso: outro nó não pode guardar uma posição que
// uma queda deste desfaria.
func (m *Marks) Since(epoch, index uint64) (recs []Record, next uint64, gap bool) {
	m.writing.Lock()
	defer m.writing.Unlock()

	m.mutex.RLock()
	defer m.mutex.RUnlock()

	next = m.base + uint64(len(m.entries))

	if epoch != m.epoch || index < m.base || index > next {
		return nil, next, true
	}

	for _, applied := range m.entries[index-m.base:] {
		recs = append(recs, applied.Record)
	}

	return recs, next, false
}

func (m *Marks) reset() {
	m.entries = nil
	m.all = 0
	m.urls = map[string]uint64{}
	m.tags = map[string]uint64{}
	m.prefixes = map[string]uint64{}
	m.seen = map[identity]bool{}
}

// add recebe os carimbos em ordem crescente: a marca mais nova substitui a anterior.
func (m *Marks) add(e entry) {
	switch e.Kind {
	case KindURL:
		m.urls[withoutScheme(e.Value)] = e.Stamp
	case KindTag:
		m.tags[e.Value] = e.Stamp
	case KindPrefix:
		m.prefixes[withoutScheme(e.Value)] = e.Stamp
	case KindAll:
		m.all = e.Stamp
	}

	m.seen[identity{e.Origin, e.Epoch, e.Seq}] = true
	m.entries = append(m.entries, e)
}

// compact descarta o décimo mais antigo quando o diário passa do limite. O carimbo do registro mais novo
// descartado vira piso: invalida a mais, nunca a menos.
func (m *Marks) compact() bool {
	if len(m.entries) <= maxRecords {
		return false
	}

	dropped := len(m.entries) - maxRecords/10*9
	m.floor = m.entries[dropped-1].Stamp
	m.base += uint64(dropped)
	kept := m.entries[dropped:]
	m.reset()

	for _, e := range kept {
		m.add(e)
	}

	return true
}

func newEpoch() uint64 {
	var random [8]byte

	rand.Read(random[:])

	return binary.LittleEndian.Uint64(random[:])
}

func withoutScheme(url string) string {
	if rest, found := strings.CutPrefix(url, "http://"); found {
		return rest
	}

	rest, _ := strings.CutPrefix(url, "https://")

	return rest
}
