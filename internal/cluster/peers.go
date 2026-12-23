// Package cluster divide o cache entre os nós de uma lista fixa, por hash rendezvous, e faz um purge ou uma escrita
// recebida por um nó valer em todos. A conversa é por mTLS, num listener próprio.
package cluster

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/engine"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/purge"
)

const (
	stateName = "cluster.json"

	pollEvery      = time.Second
	controlTimeout = 2 * time.Second

	// Duas consultas seguidas mudam a opinião sobre um nó, para uma falha solta não trocar o dono das chaves.
	enough = 2
)

// link é o que vale entre este nó e outro depois de um reinício. Epoch e Index são a posição já lida do diário dele.
// Delivered=false: ele deixou de receber alguma invalidação daqui e ainda não esvaziou o cache.
type link struct {
	Epoch     uint64 `json:"epoch"`
	Index     uint64 `json:"index"`
	Delivered bool   `json:"delivered"`
}

// peer é outro nó. Fora name, tudo é protegido por Cluster.mutex.
type peer struct {
	name string
	link *link

	// missed identifica a última invalidação não entregue. Começa no relógio, para o número de antes de um reinício
	// nunca valer como confirmação do de agora.
	missed uint64

	reachable bool // responde: recebe invalidação e purge
	good      int  // consultas seguidas em que respondeu pronto
	failures  int  // consultas seguidas sem resposta
	settled   bool // já foi sincronizado, ou está fora

	outage context.Context // termina quando o nó cai
	cut    context.CancelFunc
}

type Cluster struct {
	self    string
	routing bool
	engine  *engine.Engine
	marks   *purge.Marks
	server  *http.Server
	peers   []*peer

	transport *http.Transport
	control   *http.Client

	ready    atomic.Bool
	up       *metrics.Gauge
	forwards *metrics.Counter

	// saving serializa a gravação do estado, para o fsync ficar fora de mutex, que toda requisição usa.
	saving sync.Mutex
	path   string

	mutex sync.Mutex
	links map[string]*link // inclui nós que já saíram da configuração
}

// New liga o cluster ao engine, mas não abre porta nem fala com ninguém: quem faz isso é o dono de Server e Run.
// dir é o diretório do cache.
func New(cfg config.Cluster, dir string, marks *purge.Marks, front *engine.Engine, registry *metrics.Registry) (*Cluster, error) {
	serverTLS, clientTLS, err := loadTLS(cfg)

	if err != nil {
		return nil, err
	}

	c := &Cluster{
		self:     cfg.Self,
		routing:  cfg.Routing != "none",
		engine:   front,
		marks:    marks,
		path:     filepath.Join(dir, stateName),
		up:       registry.Gauge("edgeling_peer_up", "1 se o nó recebe requisições encaminhadas.", "peer"),
		forwards: registry.Counter("edgeling_peer_forward_total", "Requisições encaminhadas ao nó dono.", "peer", "result"),
		transport: &http.Transport{
			DialContext:         (&net.Dialer{Timeout: controlTimeout}).DialContext,
			TLSHandshakeTimeout: controlTimeout,
			TLSClientConfig:     clientTLS,
			DisableCompression:  true,
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     90 * time.Second,
		},
	}

	// Transporte próprio: o limite para os cabeçalhos não serve ao encaminhamento, que espera a origem do outro nó.
	control := c.transport.Clone()
	control.ResponseHeaderTimeout = controlTimeout
	c.control = &http.Client{Transport: control, Timeout: 5 * controlTimeout}

	c.server = &http.Server{
		Addr:              cfg.Self,
		Handler:           c.Handler(),
		TLSConfig:         serverTLS,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		// Acima dos 16 KB do listener público: o que ele aceitou tem de caber aqui.
		MaxHeaderBytes: 64 << 10,
	}

	if err := c.loadLinks(cfg.Peers); err != nil {
		return nil, fmt.Errorf("estado do cluster: %w", err)
	}

	front.SetRouter(c.Route, c.Forward, c.Ready)
	front.OnInvalidate(c.Invalidate)

	return c, nil
}

// loadLinks lê o que foi combinado com cada nó. Sem arquivo, este nó nunca falou com os outros e não deve nada a eles.
// Com arquivo, o nó que não está nele pode ter perdido algo, e o que saiu da configuração vai perder.
func (c *Cluster) loadLinks(names []string) error {
	content, err := os.ReadFile(c.path)
	first := errors.Is(err, fs.ErrNotExist)

	if err != nil && !first {
		return err
	}

	if !first && json.Unmarshal(content, &c.links) != nil {
		slog.Warn("estado do cluster ilegível; os outros nós vão esvaziar o cache", "path", c.path)
		c.links = nil
	}

	if c.links == nil {
		c.links = map[string]*link{}
	}

	maps.DeleteFunc(c.links, func(_ string, l *link) bool { return l == nil })

	for name, l := range c.links {
		l.Delivered = l.Delivered && slices.Contains(names, name)
	}

	for _, name := range names {
		if c.links[name] == nil {
			c.links[name] = &link{Delivered: first}
		}

		outage, cut := context.WithCancel(context.Background())
		c.peers = append(c.peers, &peer{name: name, link: c.links[name], missed: uint64(time.Now().UnixNano()), outage: outage, cut: cut})
		c.up.Set(0, name)
	}

	return c.writeLinks()
}

func (c *Cluster) writeLinks() error {
	c.saving.Lock()
	defer c.saving.Unlock()

	c.mutex.Lock()
	content, err := json.Marshal(c.links)
	c.mutex.Unlock()

	if err != nil {
		return err
	}

	return purge.ReplaceFile(c.path, content)
}

// save grava o estado. Se o disco não deixar, esvazia o arquivo: ilegível, ele faz os outros nós esvaziarem o cache
// depois de um reinício, em vez de confiarem no que está velho.
func (c *Cluster) save() {
	if err := c.writeLinks(); err != nil {
		slog.Error("estado do cluster não gravado", "error", errors.Join(err, os.Truncate(c.path, 0)))
	}
}

// Server é o listener do cluster, pronto para atender em Addr.
func (c *Cluster) Server() *http.Server {
	return c.server
}

// Run consulta cada nó até ctx acabar.
func (c *Cluster) Run(ctx context.Context) {
	c.each(func(p *peer) {
		ticker := time.NewTicker(pollEvery)
		defer ticker.Stop()

		for ctx.Err() == nil {
			c.sync(ctx, p)

			select {
			case <-ctx.Done():
			case <-ticker.C:
			}
		}
	})
}

// each roda work para todos os nós ao mesmo tempo e espera.
func (c *Cluster) each(work func(p *peer)) {
	var group sync.WaitGroup

	for _, p := range c.peers {
		group.Go(func() { work(p) })
	}

	group.Wait()
}

func (c *Cluster) find(name string) *peer {
	for _, p := range c.peers {
		if p.name == name {
			return p
		}
	}

	return nil
}

// Route diz quem é o dono da chave entre os nós de pé.
func (c *Cluster) Route(key string) (peer string, local bool) {
	if !c.routing {
		return "", true
	}

	alive := []string{c.self}

	c.mutex.Lock()

	for _, p := range c.peers {
		if p.good >= enough {
			alive = append(alive, p.name)
		}
	}

	c.mutex.Unlock()

	owner := Owner(key, alive)

	return owner, owner == c.self
}

// Ready vira verdadeiro quando cada nó já foi sincronizado ou está fora, e não volta atrás. Antes disso o cache não
// pode ser lido: algo pode ter sido invalidado enquanto este nó estava parado.
func (c *Cluster) Ready() bool {
	return c.ready.Load()
}

func (c *Cluster) outage(p *peer) context.Context {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	return p.outage
}

// answered anota uma consulta respondida. ready: o nó já lê o próprio cache. settled: não falta nada entre os dois.
func (c *Cluster) answered(p *peer, ready, settled bool) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	if !p.reachable {
		slog.Info("nó respondeu", "peer", p.name)
		p.reachable = true
		p.outage, p.cut = context.WithCancel(context.Background())
	}

	p.failures = 0
	p.good++

	if !ready {
		p.good = 0
	}

	c.settle(p, settled)
	c.measure(p)
}

// unanswered anota uma consulta sem resposta.
func (c *Cluster) unanswered(p *peer, err error) {
	c.mutex.Lock()
	p.failures++
	gone := p.failures >= enough

	if p.failures == enough && !p.reachable {
		slog.Warn("nó não responde", "peer", p.name, "error", err)
	}

	c.settle(p, gone)
	c.mutex.Unlock()

	if gone {
		c.down(p, err)
	}
}

// down tira o nó da divisão das chaves e solta quem esperava uma resposta dele.
func (c *Cluster) down(p *peer, reason error) {
	c.mutex.Lock()
	defer c.mutex.Unlock()

	if p.reachable {
		slog.Warn("nó fora", "peer", p.name, "error", reason)
	}

	p.reachable = false
	p.good = 0
	p.cut()
	c.measure(p)
}

func (c *Cluster) settle(p *peer, settled bool) {
	p.settled = p.settled || settled

	if !slices.ContainsFunc(c.peers, func(other *peer) bool { return !other.settled }) && !c.ready.Swap(true) {
		slog.Info("cluster sincronizado")
	}
}

func (c *Cluster) measure(p *peer) {
	value := 0.0

	if p.good >= enough {
		value = 1
	}

	c.up.Set(value, p.name)
}
