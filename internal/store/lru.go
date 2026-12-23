package store

// reserve separa size bytes para uma escrita, expulsando o objeto usado há mais tempo. Chame com a trava.
func (s *Store) reserve(size int64) error {
	// Se nem o cache vazio comporta, não vale a pena esvaziá-lo.
	if s.inflight+size > s.maxBytes {
		return ErrFull
	}

	for s.used+s.inflight+size > s.maxBytes {
		s.forget(s.recency.Back().Value.(string))

		if s.OnEvict != nil {
			s.OnEvict()
		}
	}

	s.inflight += size

	return nil
}
