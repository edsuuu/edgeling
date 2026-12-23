package cluster

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/edsuuu/edgeling/internal/purge"
)

const (
	maxMessage = 1 << 20

	// maxCatchUp é quantos purges um nó atrasado aplica um a um, cada um com fsync. Acima disso, esvazia o cache.
	maxCatchUp = 1000
)

// report é a resposta de /cluster/purges: o que falta do diário de quem responde e o que ele deve a quem pergunta.
type report struct {
	Epoch   uint64         `json:"epoch"`
	Next    uint64         `json:"next"`
	Gap     bool           `json:"gap,omitempty"`
	Records []purge.Record `json:"records,omitempty"`

	// Missed diferente de zero: quem pergunta perdeu invalidações. Ele devolve o número depois de esvaziar o cache.
	Missed uint64 `json:"missed,omitempty"`

	// Behind são os nós que perderam invalidações e ainda não confirmaram a quem responde.
	Behind []string `json:"behind,omitempty"`

	// Reaches: as próximas invalidações serão enviadas a quem pergunta.
	Reaches bool `json:"reaches"`
	Ready   bool `json:"ready"`
}

// Handler atende os outros nós. O salto de uma requisição é reconhecido pelo cabeçalho, e não pelo caminho: um site
// pode ter o próprio /cluster/purge.
func (c *Cluster) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /cluster/purge", c.receivePurge)
	mux.HandleFunc("GET /cluster/purges", c.report)
	mux.HandleFunc("POST /cluster/invalidate", c.receiveInvalidation)
	mux.HandleFunc("POST /cluster/behind", c.receiveBehind)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(headerProto) != "" {
			c.receive(w, r)

			return
		}

		mux.ServeHTTP(w, r)
	})
}

// Broadcast leva um purge já aplicado aqui aos outros nós. Quem ficou em pending o busca no diário deste nó.
func (c *Cluster) Broadcast(record purge.Record) (applied, pending []string) {
	var confirmed sync.Map

	c.each(func(p *peer) {
		c.mutex.Lock()
		reachable := p.reachable
		c.mutex.Unlock()

		if !reachable {
			return
		}

		if err := c.send(p, "/cluster/purge", record); err != nil {
			slog.Warn("purge não confirmado", "peer", p.name, "error", err)

			return
		}

		confirmed.Store(p.name, true)
	})

	for _, p := range c.peers {
		if _, ok := confirmed.Load(p.name); ok {
			applied = append(applied, p.name)
		} else {
			pending = append(pending, p.name)
		}
	}

	return applied, pending
}

// Invalidate avisa todos os nós de pé que uma escrita derrubou estas URLs. Vai a todos porque qualquer um pode ter
// guardado uma cópia enquanto o dono estava fora. Quem não recebeu esvazia o cache quando voltar a conversar, e quem
// recebeu fica sabendo quem não recebeu: este nó pode estar fora quando o outro voltar.
func (c *Cluster) Invalidate(primaries []string) {
	var (
		mutex  sync.Mutex
		behind []string
	)

	c.each(func(p *peer) {
		if !c.owe(p, false) {
			err := c.send(p, "/cluster/invalidate", primaries)

			if err == nil {
				return
			}

			c.down(p, err)
			c.owe(p, true)
		}

		mutex.Lock()
		behind = append(behind, p.name)
		mutex.Unlock()
	})

	if len(behind) == 0 {
		return
	}

	c.each(func(p *peer) {
		if slices.Contains(behind, p.name) {
			return
		}

		// Uma falha aqui é corrigida pela próxima consulta de p, que traz a mesma lista.
		if err := c.send(p, "/cluster/behind", behind); err != nil {
			slog.Warn("lista de nós atrasados não confirmada", "peer", p.name, "error", err)
		}
	})
}

// owe anota que p perdeu uma invalidação, se ele estiver fora ou se a perda já é certa (failed). Olhar e anotar são um passo só:
// entre os dois, p poderia voltar e ouvir que não perdeu nada.
func (c *Cluster) owe(p *peer, failed bool) (owed bool) {
	c.mutex.Lock()

	if p.reachable && !failed {
		c.mutex.Unlock()

		return false
	}

	p.missed++
	changed := p.link.Delivered
	p.link.Delivered = false
	c.mutex.Unlock()

	if changed {
		c.save()
	}

	return true
}

func (c *Cluster) send(p *peer, path string, message any) error {
	body, err := json.Marshal(message)

	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), controlTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+p.name+path, bytes.NewReader(body))

	if err != nil {
		return err
	}

	return c.call(req, nil)
}

// call lê a resposta em answer; nil a descarta.
func (c *Cluster) call(req *http.Request, answer any) error {
	response, err := c.control.Do(req)

	if err != nil {
		return err
	}

	defer response.Body.Close()

	if response.StatusCode != http.StatusOK {
		reason, _ := io.ReadAll(io.LimitReader(response.Body, 1<<10))

		return fmt.Errorf("respondeu %d: %s", response.StatusCode, strings.TrimSpace(string(reason)))
	}

	if answer == nil {
		return nil
	}

	// Lido até o fim, para a conexão servir à próxima consulta.
	body, err := io.ReadAll(response.Body)

	if err != nil {
		return err
	}

	return json.Unmarshal(body, answer)
}

// sync é uma consulta a p: serve de sonda, traz os purges que faltam e descobre se este nó perdeu invalidações.
func (c *Cluster) sync(ctx context.Context, p *peer) {
	var answer report

	acknowledged := uint64(0)

	// A segunda volta confirma o cache esvaziado. A terceira cobre uma escrita entre as duas; mais que isso fica para
	// a próxima consulta.
	for range 3 {
		answer = report{}

		if err := c.poll(ctx, p, acknowledged, &answer); err != nil {
			if ctx.Err() == nil {
				c.unanswered(p, err)
			}

			return
		}

		if answer.Gap || answer.Missed != 0 {
			slog.Warn("cache esvaziado: este nó perdeu purges ou invalidações", "peer", p.name)
			c.engine.InvalidateAll()
		}

		c.catchUp(p, answer)

		// Só quem também está fora daqui: o que responde acerta direto com p, e cobrar de novo esvaziaria o cache à toa.
		for _, name := range answer.Behind {
			if other := c.find(name); other != nil {
				c.owe(other, false)
			}
		}

		acknowledged = answer.Missed

		if acknowledged == 0 {
			break
		}
	}

	c.answered(p, answer.Ready, answer.Missed == 0 && answer.Reaches)
}

func (c *Cluster) poll(ctx context.Context, p *peer, acknowledged uint64, answer *report) error {
	c.mutex.Lock()
	position := *p.link
	c.mutex.Unlock()

	query := url.Values{
		"node":  {c.self},
		"epoch": {strconv.FormatUint(position.Epoch, 10)},
		"index": {strconv.FormatUint(position.Index, 10)},
		"ack":   {strconv.FormatUint(acknowledged, 10)},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+p.name+"/cluster/purges?"+query.Encode(), nil)

	if err != nil {
		return err
	}

	return c.call(req, answer)
}

// catchUp aplica os purges que faltavam e avança a posição. Se algum não foi gravado, ela fica onde está: a marca vale
// em memória e a próxima consulta tenta gravar de novo.
func (c *Cluster) catchUp(p *peer, answer report) {
	for _, record := range answer.Records {
		if _, err := c.marks.Apply(record); err != nil {
			slog.Error("purge de outro nó não gravado", "peer", p.name, "error", err)

			return
		}
	}

	c.mutex.Lock()
	changed := p.link.Epoch != answer.Epoch || p.link.Index != answer.Next
	p.link.Epoch, p.link.Index = answer.Epoch, answer.Next
	c.mutex.Unlock()

	if changed {
		c.save()
	}
}

func (c *Cluster) report(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	p := c.find(query.Get("node"))
	epoch, epochErr := strconv.ParseUint(query.Get("epoch"), 10, 64)
	index, indexErr := strconv.ParseUint(query.Get("index"), 10, 64)
	acknowledged, ackErr := strconv.ParseUint(query.Get("ack"), 10, 64)

	if p == nil {
		http.Error(w, fmt.Sprintf("%q não está em cluster.peers de %s", query.Get("node"), c.self), http.StatusForbidden)

		return
	}

	if err := errors.Join(epochErr, indexErr, ackErr); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return
	}

	answer := report{Epoch: c.marks.Epoch(), Ready: c.Ready()}

	// Primeiro contato: o diário desde o começo.
	if epoch == 0 {
		epoch, index = answer.Epoch, 0
	}

	answer.Records, answer.Next, answer.Gap = c.marks.Since(epoch, index)

	if len(answer.Records) > maxCatchUp {
		answer.Records, answer.Gap = nil, true
	}

	c.mutex.Lock()
	settled := !p.link.Delivered && acknowledged == p.missed

	if settled {
		p.link.Delivered = true
	}

	if !p.link.Delivered {
		answer.Missed = p.missed
	}

	for _, other := range c.peers {
		if other != p && !other.link.Delivered {
			answer.Behind = append(answer.Behind, other.name)
		}
	}

	answer.Reaches = p.reachable
	c.mutex.Unlock()

	if settled {
		c.save()
	}

	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(answer); err != nil {
		slog.Warn("consulta de outro nó não respondida", "peer", p.name, "error", err)
	}
}

func (c *Cluster) receivePurge(w http.ResponseWriter, r *http.Request) {
	var record purge.Record

	if !decode(w, r, &record) {
		return
	}

	if _, err := c.marks.Apply(record); err != nil {
		slog.Error("purge de outro nó não gravado", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (c *Cluster) receiveInvalidation(w http.ResponseWriter, r *http.Request) {
	var primaries []string

	if decode(w, r, &primaries) {
		c.engine.Invalidate(primaries...)
	}
}

// receiveBehind anota quem perdeu a escrita que outro nó atendeu, mesmo que daqui ele pareça de pé.
func (c *Cluster) receiveBehind(w http.ResponseWriter, r *http.Request) {
	var names []string

	if !decode(w, r, &names) {
		return
	}

	for _, name := range names {
		if p := c.find(name); p != nil {
			c.owe(p, true)
		}
	}
}

func decode(w http.ResponseWriter, r *http.Request, message any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMessage)).Decode(message); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)

		return false
	}

	return true
}
