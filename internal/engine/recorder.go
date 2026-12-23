package engine

import (
	"io"
	"net/http"
)

// recorder anota status e bytes para o log e as métricas.
type recorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (r *recorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(p []byte) (int, error) {
	written, err := r.ResponseWriter.Write(p)
	r.bytes += int64(written)

	return written, err
}

// ReadFrom mantém o sendfile do acerto, que o embrulho esconderia.
func (r *recorder) ReadFrom(source io.Reader) (int64, error) {
	written, err := io.Copy(r.ResponseWriter, source)
	r.bytes += written

	return written, err
}

func (r *recorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}
