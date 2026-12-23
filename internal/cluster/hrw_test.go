package cluster

import (
	"fmt"
	"testing"
)

func TestOwnerStable(t *testing.T) {
	nodes := []string{"10.0.0.1:9181", "10.0.0.2:9181", "10.0.0.3:9181"}
	count := map[string]int{}

	for i := range 10_000 {
		key := fmt.Sprintf("https://site.test/artigo/%d", i)
		owner := Owner(key, nodes)
		count[owner]++

		if reordered := Owner(key, []string{nodes[2], nodes[0], nodes[1]}); reordered != owner {
			t.Fatalf("%s: owner depends on the order of the list", key)
		}

		if after := Owner(key, nodes[:2]); owner != nodes[2] && after != owner {
			t.Fatalf("%s: moved from %s to %s without need", key, owner, after)
		}
	}

	for _, node := range nodes {
		if count[node] < 2500 || count[node] > 4200 {
			t.Errorf("%s: %d of 10000 keys", node, count[node])
		}
	}
}
