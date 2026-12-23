package cluster

import (
	"bytes"
	"crypto/sha256"
)

// Owner escolhe o dono da chave por hash rendezvous: o maior sha256(nó + "\x00" + chave). Quando um nó sai, só as
// chaves dele mudam de dono.
func Owner(key string, alive []string) string {
	var owner string
	var highest [sha256.Size]byte

	for _, node := range alive {
		score := sha256.Sum256([]byte(node + "\x00" + key))

		if owner == "" || bytes.Compare(score[:], highest[:]) > 0 {
			owner, highest = node, score
		}
	}

	return owner
}
