package admin

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/metrics"
	"github.com/edsuuu/edgeling/internal/purge"
)

// maxBody é o bastante para qualquer URL que o listener público aceite (16 KB de cabeçalhos).
const maxBody = 32 << 10

type purger struct {
	guard     *guard.Guard
	marks     *purge.Marks
	token     string
	node      string
	broadcast Broadcast
	purges    *metrics.Counter
}

// purgeRequest tem exatamente um campo preenchido.
type purgeRequest struct {
	URL    string `json:"url"`
	Tag    string `json:"tag"`
	Prefix string `json:"prefix"`
	All    bool   `json:"all"`
}

func (p *purger) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !p.authorized(r) {
		reply(w, http.StatusUnauthorized, map[string]any{"error": "token ausente ou errado"})

		return
	}

	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	decoder.DisallowUnknownFields()

	var request purgeRequest

	if err := decoder.Decode(&request); err != nil {
		reply(w, http.StatusBadRequest, map[string]any{"error": "corpo inválido: " + err.Error()})

		return
	}

	record, status, problem := p.record(request)

	if status != http.StatusOK {
		reply(w, status, map[string]any{"error": problem})

		return
	}

	applied, err := p.marks.Apply(record)

	if applied {
		p.purges.Inc(record.Kind)
		slog.Info("purge", "kind", record.Kind, "value", record.Value)
	}

	answer := map[string]any{"applied": []string{p.node}}
	status = http.StatusOK

	// Mesmo sem ter gravado aqui: o conteúdo deixa de sair em todos agora.
	if p.broadcast != nil {
		others, pending := p.broadcast(record)
		answer["applied"] = append([]string{p.node}, others...)

		if len(pending) > 0 {
			answer["pending"] = pending
			status = http.StatusAccepted
		}
	}

	if err != nil {
		slog.Error("purge não gravado", "kind", record.Kind, "value", record.Value, "error", err)
		reply(w, http.StatusInternalServerError, map[string]any{
			"error": "o purge vale agora, mas não foi gravado e um reinício pode desfazê-lo: " + err.Error(),
		})

		return
	}

	reply(w, status, answer)
}

// authorized compara os resumos: o tempo não revela o token nem o tamanho dele. Sem token configurado, ninguém passa.
func (p *purger) authorized(r *http.Request) bool {
	given, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	got, want := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(p.token))

	return found && p.token != "" && subtle.ConstantTimeCompare(got[:], want[:]) == 1
}

// record valida o pedido e devolve o registro, ou o status e o motivo da recusa.
func (p *purger) record(request purgeRequest) (record purge.Record, status int, problem string) {
	filled := 0

	for _, set := range []bool{request.URL != "", request.Tag != "", request.Prefix != "", request.All} {
		if set {
			filled++
		}
	}

	if filled != 1 {
		return record, http.StatusBadRequest, "informe só um de url, tag, prefix ou all"
	}

	record = purge.Record{Origin: p.node, Epoch: p.marks.Epoch(), Seq: p.marks.Stamp()}

	switch {
	case request.All:
		record.Kind = purge.KindAll
	case request.Tag != "":
		record.Kind, record.Value = purge.KindTag, request.Tag
	case request.URL != "":
		record.Kind = purge.KindURL
		record.Value, status, problem = p.key(request.URL)

		return record, status, problem
	default:
		record.Kind = purge.KindPrefix
		record.Value, status, problem = p.key(request.Prefix)

		return record, status, problem
	}

	return record, http.StatusOK, ""
}

// key transforma a URL digitada na chave sem esquema, como o guard a montaria.
func (p *purger) key(address string) (string, int, string) {
	scheme, rest, found := strings.Cut(address, "://")

	if !found || (!strings.EqualFold(scheme, "http") && !strings.EqualFold(scheme, "https")) {
		return "", http.StatusBadRequest, "use uma URL inteira, com http:// ou https://"
	}

	rest, _, _ = strings.Cut(rest, "#")
	authority, target := rest, "/"

	if start := strings.IndexAny(rest, "/?"); start >= 0 {
		authority, target = rest[:start], rest[start:]
	}

	if strings.HasPrefix(target, "?") {
		target = "/" + target
	}

	if !p.guard.Known(authority) {
		return "", http.StatusNotFound, "host fora da configuração: " + authority
	}

	target, ok := guard.Target(target)

	if !ok {
		return "", http.StatusBadRequest, `caminho inválido: codifique espaço como %20 e não use "\"`
	}

	return guard.NormalizeHost(authority) + target, http.StatusOK, ""
}

func reply(w http.ResponseWriter, status int, body map[string]any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("resposta do purge não entregue", "error", err)
	}
}
