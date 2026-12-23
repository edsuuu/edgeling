package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/edsuuu/edgeling/internal/config"
	"github.com/edsuuu/edgeling/internal/guard"
	"github.com/edsuuu/edgeling/internal/origin"
	"github.com/edsuuu/edgeling/internal/rfc9111"
	"github.com/edsuuu/edgeling/internal/store"
)

// bodyTimeout é quanto a origem pode ficar sem mandar nada no meio de um corpo que está sendo gravado. O voo não
// depende de nenhum cliente, então sem este limite uma origem parada prenderia todos os que chegassem depois. É também
// quanto um cliente pode levar para receber um pedaço, porque os outros da mesma busca podem estar esperando por ele.
const bodyTimeout = 60 * time.Second

// exchange é uma requisição que pode ser atendida pelo cache. w é nil na revalidação em segundo plano.
type exchange struct {
	w         http.ResponseWriter
	r         *http.Request
	admission guard.Admission

	// honorClient vira false depois de esperar por outra busca: ela já atendeu o no-cache do cliente.
	honorClient bool

	// arrived é o carimbo da chegada, anterior a qualquer leitura do cache: purge feito antes dele vale para este
	// cliente, mesmo numa busca já em curso.
	arrived uint64
}

// lookup é o que o cache sabe sobre uma requisição.
type lookup struct {
	known   []string // nomes do Vary já vistos na URL
	variant string
	meta    store.Meta
	body    *os.File // nil sem objeto
	verdict rfc9111.Verdict

	// direct: a requisição tem cabeçalho que o edgeling não conhece e o Vary não cobre. O cache não é lido.
	direct bool
}

func (l *lookup) close() {
	if l.body != nil {
		l.body.Close()
	}
}

// fetchable diz se o veredito manda buscar na origem agora.
func (l *lookup) fetchable() bool {
	return l.verdict.Action == rfc9111.Revalidate || l.verdict.Action == rfc9111.Miss
}

func (l *lookup) coversFailure() bool {
	return l.body != nil && time.Now().Before(l.verdict.StaleIfErrorUntil)
}

func (l *lookup) mustRevalidate() bool {
	directives := rfc9111.ParseResponse(l.meta.Header)

	return directives.MustRevalidate || directives.ProxyRevalidate || directives.HasSMaxAge
}

// forward é o motivo da ida à origem no Cache-Status (RFC 9211).
func (l *lookup) forward() string {
	switch {
	case l.direct:
		return "edgeling; fwd=bypass"
	case l.body == nil:
		return "edgeling; fwd=miss"
	case l.verdict.TTL > 0:
		return "edgeling; fwd=request"
	}

	return "edgeling; fwd=stale"
}

func (e *Engine) cached(w http.ResponseWriter, r *http.Request, admission guard.Admission) string {
	x := &exchange{w: w, r: r, admission: admission, honorClient: !admission.Site.IgnoreClientCacheControl, arrived: e.marks.Stamp()}

	for {
		if result, done := e.attempt(x); done {
			return result
		}
	}
}

// attempt devolve done=false quando o cache mudou enquanto a requisição esperava.
func (e *Engine) attempt(x *exchange) (result string, done bool) {
	found, err := e.lookup(x)

	if err != nil {
		return e.fail(x.w, x.admission.Site, err, "edgeling; fwd=miss"), true
	}

	defer found.close()

	switch found.verdict.Action {
	case rfc9111.Serve:
		serveStored(x, found.meta, found.body, hitStatus(found))

		return "hit", true
	case rfc9111.ServeStaleRevalidate:
		e.refresh(x, found.variant)
		serveStored(x, found.meta, found.body, hitStatus(found))

		return "stale", true
	case rfc9111.GatewayTimeout:
		x.w.Header().Set("Cache-Status", `edgeling; detail="only-if-cached"`)
		http.Error(x.w, http.StatusText(http.StatusGatewayTimeout), http.StatusGatewayTimeout)

		return "miss", true
	}

	if found.direct || x.partial(found) || x.r.Method != http.MethodGet {
		return e.lone(x, found), true
	}

	f, leader := e.flights.join(x.admission.Key, found.variant, x.aloneKey(found.variant))

	switch {
	case f == nil:
		return e.lone(x, found), true
	case leader:
		return e.lead(x, f)
	}

	return e.follow(x, found, f)
}

func hitStatus(found *lookup) string {
	return "edgeling; hit; ttl=" + strconv.Itoa(int(found.verdict.TTL.Seconds()))
}

// partial: Range sem objeto que o atenda vai à origem como veio, e a resposta é só de quem pediu.
func (x *exchange) partial(found *lookup) bool {
	return x.r.Header.Get("Range") != "" && found.verdict.Action == rfc9111.Miss
}

func (x *exchange) credentialed() bool {
	return len(x.r.Header.Values("Authorization")) > 0
}

// impersonal diz se a resposta da origem pode desmentir o objeto de todos: pedido inteiro e sem credencial.
func (x *exchange) impersonal(found *lookup) bool {
	return x.r.Method == http.MethodGet && !x.partial(found) && !x.credentialed()
}

// aloneKey separa a marca de quem manda credencial: a recusa dela não diz se a resposta dos outros se divide.
func (x *exchange) aloneKey(variant string) string {
	if x.credentialed() {
		return variant + "\ncredential"
	}

	return variant
}

func (e *Engine) lookup(x *exchange) (*lookup, error) {
	known, _ := e.store.VaryNames(x.admission.Key)
	found := &lookup{known: known, direct: !containsAll(known, x.admission.Unknown)}

	// Sem objeto, Decide responde Miss, ou GatewayTimeout ao only-if-cached.
	if !found.direct {
		names := keyedNames(x.admission.Site, known)
		out, err := origin.NewRequest(x.r.Context(), x.r, x.admission.Site, names)

		if err != nil {
			return nil, err
		}

		found.variant = rfc9111.VariantKey(x.admission.Key, names, out.Header)
		e.load(x, found)
	}

	found.verdict = rfc9111.Decide(x.r.Header, x.honorClient, storedOf(found.meta), time.Now())

	return found, nil
}

// load põe em found o objeto guardado. O purgado não existe: não serve, não cobre falha e não é revalidado.
func (e *Engine) load(x *exchange, found *lookup) {
	if e.ready != nil && !e.ready() {
		return
	}

	meta, body, ok := e.store.Get(found.variant)

	if !ok {
		return
	}

	if !e.marks.Valid(x.admission.Key, meta.Tags, meta.Stamp) {
		body.Close()
		e.store.Delete(found.variant)

		return
	}

	found.meta, found.body = meta, body
}

// lead busca em nome de todos os que pedirem a mesma variante enquanto isso.
func (e *Engine) lead(x *exchange, f *flight) (result string, done bool) {
	// Outra busca pode ter terminado entre a consulta e a entrada neste voo.
	found, err := e.lookup(x)

	if err != nil || found.variant != f.variant || !found.fetchable() {
		e.flights.land(f, landing{retry: true})

		if found != nil {
			found.close()
		}

		return "", false
	}

	defer found.close()

	return e.deliver(x, found, e.fetch(x, found, f), ""), true
}

// follow espera a busca de outro cliente.
func (e *Engine) follow(x *exchange, found *lookup, f *flight) (result string, done bool) {
	select {
	case <-f.ready:
	case <-x.r.Context().Done():
		return "error", true
	}

	landed := f.landing

	switch {
	case landed.retry:
		return "", false
	case landed.err != nil:
		return e.deliver(x, found, landing{err: landed.err}, "; collapsed"), true
	case landed.credentialed && !landed.reusable:
		// Era só de quem mandou a credencial; a resposta dos outros ainda pode ser dividida.
		return "", false
	case !landed.reusable:
		return e.lone(x, found), true
	case landed.refreshed:
		x.honorClient = false

		return "", false
	}

	return e.tail(x, found, f)
}

// tail lê o corpo que outro cliente mandou buscar, enquanto ele é gravado.
func (e *Engine) tail(x *exchange, found *lookup, f *flight) (result string, done bool) {
	meta := f.landing.meta

	// A busca começou antes de este cliente chegar e um purge a alcança, o que só agora as tags mostraram.
	if meta.Stamp < x.arrived && !e.marks.Valid(x.admission.Key, meta.Tags, meta.Stamp) {
		return "", false
	}

	names := keyedNames(x.admission.Site, meta.VaryNames)
	out, err := origin.NewRequest(x.r.Context(), x.r, x.admission.Site, names)

	if err != nil || rfc9111.VariantKey(x.admission.Key, names, out.Header) != meta.Variant {
		// O Vary mostrou que este cliente é de outra variante; os nomes já estão no store.
		return "", false
	}

	if !usable(rfc9111.Decide(x.r.Header, false, storedOf(meta), time.Now())) {
		if usable(rfc9111.Decide(nil, false, storedOf(meta), time.Now())) {
			// Só este cliente não pode receber: mandou Authorization e a resposta não é public.
			return e.lone(x, found), true
		}

		// Venceu antes de terminar de chegar: os próximos precisam de outra busca.
		e.flights.leave(f)

		return "", false
	}

	x.honorClient = false
	body, ok := f.landing.writer.NewReader()

	if !ok {
		return "", false
	}

	defer body.Close()

	header := meta.Header.Clone()
	setAge(header, meta)
	stream(x.w, meta.Status, header, "edgeling; fwd=miss; collapsed", body)

	return "collapsed", true
}

// lone busca só para este cliente.
func (e *Engine) lone(x *exchange, found *lookup) string {
	return e.deliver(x, found, e.fetch(x, found, e.flights.open(x.admission.Key)), "")
}

// refresh revalida em segundo plano, a menos que alguém já esteja fazendo isso.
func (e *Engine) refresh(x *exchange, variant string) {
	f, leader := e.flights.join(x.admission.Key, variant, x.aloneKey(variant))

	if !leader {
		return
	}

	r := x.r.Clone(context.WithoutCancel(x.r.Context()))
	r.Method = http.MethodGet
	r.Header.Del("Range")
	background := &exchange{r: r, admission: x.admission, arrived: x.arrived}

	go func() {
		found, err := e.lookup(background)

		if err != nil || found.variant != variant || found.body == nil || found.verdict.Action == rfc9111.Serve {
			e.flights.land(f, landing{retry: true})

			if found != nil {
				found.close()
			}

			return
		}

		defer found.close()

		landed := e.fetch(background, found, f)

		if landed.err != nil {
			slog.Warn("revalidação em segundo plano falhou", "host", x.admission.Site.Hosts[0], "error", landed.err)
		}

		if landed.resp != nil {
			landed.resp.Body.Close()
		}

		if landed.body != nil {
			landed.body.Close()
		}
	}()
}

// deliver entrega o resultado da própria busca, ou o objeto antigo quando ele cobre a falha.
func (e *Engine) deliver(x *exchange, found *lookup, landed landing, parameters string) string {
	site := x.admission.Site
	cacheStatus := found.forward() + parameters
	result := "miss"

	if found.direct {
		cacheStatus += `; detail="header:` + x.admission.Unknown[0] + `"`
		result = "bypass"
	}

	switch {
	case landed.err != nil && found.coversFailure():
		slog.Warn("origem falhou, servindo o antigo", "host", site.Hosts[0], "error", landed.err)
		serveStored(x, found.meta, found.body, cacheStatus+`; detail="stale-if-error"`)

		return "stale"
	case landed.err != nil && found.body != nil && found.mustRevalidate():
		// §5.2.2.2: sem conseguir validar, o cache responde 504, nunca o antigo.
		return e.refuse(x.w, site, landed.err, cacheStatus, http.StatusGatewayTimeout)
	case landed.err != nil:
		return e.fail(x.w, site, landed.err, cacheStatus)
	case landed.refreshed:
		serveStored(x, landed.meta, found.body, cacheStatus+"; fwd-status=304")

		return "revalidated"
	case landed.writer != nil:
		defer landed.body.Close()

		stream(x.w, landed.meta.Status, landed.meta.Header, cacheStatus+"; stored", landed.body)
		e.measureStore()

		return result
	}

	defer landed.resp.Body.Close()

	stream(x.w, landed.resp.StatusCode, landed.resp.Header, cacheStatus, landed.resp.Body)

	return result
}

// answer é a resposta da origem depois de resolvidos o Vary e o 304.
type answer struct {
	resp      *http.Response
	out       *http.Request
	header    http.Header // do objeto: os da resposta, ou os guardados e atualizados pelo 304
	names     []string    // entram na chave, além de Origin e forward_headers
	requested time.Time
	stamp     uint64
	refreshed bool
	storable  bool
}

// fetch vai à origem e publica o resultado em f. A busca não morre com o cliente que a pediu, porque outros podem
// estar esperando; só a avulsa e a que não será gravada são dele.
func (e *Engine) fetch(x *exchange, found *lookup, f *flight) (landed landing) {
	ctx, cancel := context.WithCancel(context.WithoutCancel(x.r.Context()))
	landed.err = errInterrupted
	landed.credentialed = x.credentialed()

	defer func() {
		if landed.writer == nil && landed.resp == nil {
			cancel()
		}

		if landed.err == nil && !landed.reusable && f.variant != "" {
			e.flights.markAlone(x.aloneKey(f.variant))
		}

		e.flights.land(f, landed)
	}()

	keep := func() bool { return true }

	if f.variant == "" {
		keep = context.AfterFunc(x.r.Context(), cancel)
	}

	// O carimbo é o do começo da busca: purge que chegue durante ela a invalida.
	stamp := e.marks.Stamp()
	e.flights.started(f, stamp)

	reply, err := e.ask(ctx, x, found)

	if err != nil {
		landed.err = err

		return landed
	}

	reply.stamp = stamp
	status := reply.resp.StatusCode

	if serverFailure(status) && found.coversFailure() {
		reply.resp.Body.Close()
		landed.err = fmt.Errorf("origem respondeu %d", status)

		return landed
	}

	landed.err = nil

	if reply.refreshed {
		reply.resp.Body.Close()
		e.renew(&landed, x, found, reply)

		return landed
	}

	// Dentro do prazo vale o que a origem prometeu a todos; a resposta que não se guarda pode ser só de quem pediu.
	// Vencido, o objeto sai: o stale-while-revalidate continuaria servindo uma página que a origem já tirou.
	if found.body != nil && !reply.storable && found.verdict.TTL <= 0 && x.impersonal(found) && !serverFailure(status) {
		e.store.Delete(found.variant)
	}

	if reply.storable && keep() && e.record(ctx, cancel, &landed, x, f, reply) {
		return landed
	}

	context.AfterFunc(x.r.Context(), cancel)

	landed.resp = reply.resp
	landed.resp.Body = &canceler{ReadCloser: reply.resp.Body, cancel: cancel}

	return landed
}

// renew aplica o 304 ao objeto guardado, ou o apaga se a origem deixou de permitir.
func (e *Engine) renew(landed *landing, x *exchange, found *lookup, reply *answer) {
	meta := found.meta
	meta.Header = reply.header
	meta.VaryNames = reply.names
	meta.Tags = rfc9111.Tags(reply.header)
	meta.RequestTime = reply.requested
	meta.ResponseTime = time.Now()
	// O corpo é o que já existia, lido como válido depois da chegada do cliente. Com o carimbo da busca, um purge
	// entre a leitura e a ida à origem deixaria o 304 ressuscitá-lo.
	meta.Stamp = x.arrived

	landed.refreshed = true
	landed.meta = meta

	if !reply.storable {
		if x.impersonal(found) {
			e.store.Delete(found.variant)
		}

		return
	}

	if err := e.store.UpdateMeta(found.variant, meta); err != nil && !errors.Is(err, store.ErrReplaced) {
		e.storeFailed(err)

		return
	}

	landed.reusable = usable(rfc9111.Decide(nil, false, storedOf(meta), time.Now()))
}

// record começa a gravar o corpo; quem pediu o lê do arquivo, como os outros. Devolve false se não deu para começar.
func (e *Engine) record(ctx context.Context, cancel context.CancelFunc, landed *landing, x *exchange, f *flight, reply *answer) bool {
	names := keyedNames(x.admission.Site, reply.names)
	meta := store.Meta{
		Primary:      x.admission.Key,
		Variant:      rfc9111.VariantKey(x.admission.Key, names, reply.out.Header),
		Status:       reply.resp.StatusCode,
		Header:       reply.header,
		VaryNames:    reply.names,
		Tags:         rfc9111.Tags(reply.header),
		RequestTime:  reply.requested,
		ResponseTime: time.Now(),
		Stamp:        reply.stamp,
		Size:         max(reply.resp.ContentLength, 0),
	}
	writer, err := e.store.Begin(meta)

	if err != nil {
		e.storeFailed(err)

		return false
	}

	landed.body, _ = writer.NewReader()
	landed.writer = writer
	landed.meta = meta
	landed.reusable = usable(rfc9111.Decide(nil, false, storedOf(meta), time.Now()))

	// Nesta ordem: quem chega e já não acha o voo na chave antiga encontra os nomes para montar a nova.
	e.store.LearnVary(meta.Primary, meta.VaryNames)
	e.flights.attach(f, writer, meta.Variant, meta.Tags)

	go e.receive(ctx, cancel, f, reply.resp, writer)

	return true
}

// receive leva o corpo da origem até o fim, com ou sem clientes. Quando não dá mais para gravar, ele segue pela
// memória, só para quem já está lendo.
func (e *Engine) receive(ctx context.Context, cancel context.CancelFunc, f *flight, resp *http.Response, writer *store.Writer) {
	defer cancel()
	defer resp.Body.Close()
	defer e.flights.end(f)

	idle := time.AfterFunc(bodyTimeout, cancel)
	defer idle.Stop()

	buffer := make([]byte, 32<<10)
	recording := true
	total := int64(0)

	for {
		idle.Reset(bodyTimeout)
		read, readErr := resp.Body.Read(buffer)
		idle.Stop()

		chunk := buffer[:read]
		total += int64(read)

		if recording && e.MaxObjectSize > 0 && total > e.MaxObjectSize {
			recording = false
		}

		if recording && read > 0 {
			written, err := writer.Write(chunk)

			if err != nil {
				e.storeFailed(err)
				recording = false
			}

			chunk = chunk[written:]
		}

		if !recording && len(chunk) > 0 {
			e.flights.leave(f)

			if writer.Relay(chunk) != nil {
				writer.Abort()

				return
			}
		}

		if errors.Is(readErr, io.EOF) {
			break
		}

		if readErr != nil {
			slog.Error("origem cortou a resposta", "error", errors.Join(readErr, ctx.Err()))
			e.flights.leave(f)
			writer.Abort()

			return
		}
	}

	if err := writer.Commit(); err != nil {
		e.storeFailed(err)
	}

	e.measureStore()
}

// ask faz a requisição à origem. Refaz a busca, uma vez por motivo, quando o Vary cita um cabeçalho do cliente que a
// origem não recebeu e quando o 304 é de outra representação.
func (e *Engine) ask(ctx context.Context, x *exchange, found *lookup) (*answer, error) {
	site := x.admission.Site
	sent := slices.Concat(found.known, x.admission.Unknown)
	names := found.known
	complete := x.r.Method == http.MethodGet && !x.partial(found)
	learned := false

	var conditional http.Header

	if complete && found.body != nil && found.verdict.Action != rfc9111.Miss {
		conditional = rfc9111.Conditional(storedOf(found.meta))
	}

	for {
		extra := keyedNames(site, sent)

		if x.partial(found) {
			extra = append(extra, "Range", "If-Range")
		}

		interim, stop := forwardInterim(ctx, x.w, x.r)
		out, err := origin.NewRequest(interim, x.r, site, extra)

		if err != nil {
			return nil, err
		}

		maps.Copy(out.Header, conditional)

		requested := time.Now()
		resp, err := e.roundTrip(site, out)
		stop()

		if err != nil {
			return nil, err
		}

		stripHopByHop(resp.Header)

		// RFC 9110, §6.6.1. Sem Date, Expires não dá prazo.
		if resp.Header.Get("Date") == "" {
			resp.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
		}

		reply := &answer{resp: resp, out: out, header: resp.Header, requested: requested}
		status := resp.StatusCode

		if status == http.StatusNotModified && len(conditional) > 0 {
			status = found.meta.Status
			reply.header, reply.refreshed = rfc9111.Freshen(found.meta.Header, resp.Header)

			if !reply.refreshed {
				resp.Body.Close()
				conditional = nil

				continue
			}
		}

		vary, _ := rfc9111.VaryNames(reply.header)
		names = union(names, vary)
		missing := omitted(x.r, out, vary)

		if len(missing) > 0 && !learned {
			resp.Body.Close()
			e.store.LearnVary(x.admission.Key, missing)
			sent = append(sent, missing...)
			names = union(names, missing)
			conditional = nil
			learned = true

			continue
		}

		allowed, _ := rfc9111.Storable(out, status, reply.header)
		fits := e.MaxObjectSize == 0 || resp.ContentLength <= e.MaxObjectSize

		reply.names = names
		reply.storable = allowed && fits && complete && len(missing) == 0 && containsAll(names, x.admission.Unknown)

		return reply, nil
	}
}

// omitted são os nomes do Vary que o cliente enviou e a origem não recebeu. Os que nunca seguem e os que o cache
// resolve ficam de fora: para eles vale o que o edgeling enviou.
func omitted(in, out *http.Request, vary []string) []string {
	var names []string

	for _, name := range vary {
		class := config.ClassOfHeader(name)
		fixed := class == config.HeaderNeverForwarded || class == config.HeaderCacheControl
		lost := len(in.Header.Values(name)) > 0 && len(out.Header.Values(name)) == 0

		if lost && !fixed && !config.ListedInConnection(in.Header, name) {
			names = append(names, name)
		}
	}

	return names
}

// keyedNames são os cabeçalhos que vão à origem e entram na chave: Origin, forward_headers e os do Vary. Os que o
// cache resolve ficam de fora: uma condicional do cliente traria um 304 no lugar do corpo.
func keyedNames(site *config.Site, vary []string) []string {
	return slices.DeleteFunc(slices.Concat([]string{"origin"}, site.ForwardHeaders, vary), func(name string) bool {
		return config.ClassOfHeader(name) == config.HeaderCacheControl
	})
}

func union(names, more []string) []string {
	all := slices.Concat(names, more)
	slices.Sort(all)

	return slices.Compact(all)
}

func containsAll(names, wanted []string) bool {
	return !slices.ContainsFunc(wanted, func(name string) bool { return !slices.Contains(names, name) })
}

func storedOf(meta store.Meta) rfc9111.Stored {
	return rfc9111.Stored{Status: meta.Status, Header: meta.Header, RequestTime: meta.RequestTime, ResponseTime: meta.ResponseTime}
}

func usable(verdict rfc9111.Verdict) bool {
	return verdict.Action == rfc9111.Serve || verdict.Action == rfc9111.ServeStaleRevalidate
}

// serverFailure são os erros que stale-if-error cobre (RFC 5861, §4).
func serverFailure(status int) bool {
	switch status {
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}

	return false
}

// canceler encerra a busca junto com o corpo.
type canceler struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *canceler) Close() error {
	defer c.cancel()

	return c.ReadCloser.Close()
}
