package rfc9111

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

const maxTags = 64

// VaryNames devolve os nomes em minúsculas, em ordem e sem repetição. Resposta com Content-Encoding
// varia por accept-encoding mesmo que a origem tenha esquecido o Vary.
func VaryNames(resp http.Header) (names []string, star bool) {
	names = listMembers(resp, "Vary")

	if slices.Contains(names, "*") {
		return nil, true
	}

	if resp.Get("Content-Encoding") != "" {
		names = append(names, "accept-encoding")
	}

	return normalizeNames(names), false
}

// VariantKey usa em sent os cabeçalhos da requisição montada para a origem: o que ela não recebeu
// não entra na chave. O valor vai entre aspas para não se confundir com o nome.
func VariantKey(primary string, names []string, sent http.Header) string {
	var key strings.Builder

	key.WriteString(primary)

	for _, name := range normalizeNames(names) {
		key.WriteString("\n" + name + ":" + strconv.Quote(normalizeValue(name, strings.Join(sent.Values(name), ","))))
	}

	return key.String()
}

// normalizeValue junta as grafias que o §4.1 deixa tratar como iguais. Com aspas o valor fica como veio: ali o
// espaço é conteúdo.
func normalizeValue(name, value string) string {
	if strings.Contains(value, `"`) {
		return value
	}

	if name == "accept-language" {
		value = strings.ToLower(value)
	}

	items := strings.Split(value, ",")

	for i, item := range items {
		items[i] = strings.TrimSpace(item)
	}

	return strings.Join(items, ",")
}

// Tags junta Surrogate-Key (por espaço) e Cache-Tag (por vírgula).
// ponytail: a partir da 65ª a tag é descartada e o purge por ela não alcança o objeto; se fizer
// falta, recusar o objeto em Storable.
func Tags(resp http.Header) []string {
	found := strings.Fields(strings.Join(resp.Values("Surrogate-Key"), " "))
	found = append(found, listMembers(resp, "Cache-Tag")...)

	var tags []string

	for _, tag := range found {
		if len(tags) < maxTags && !slices.Contains(tags, tag) {
			tags = append(tags, tag)
		}
	}

	return tags
}

func normalizeNames(names []string) []string {
	normalized := make([]string, 0, len(names))

	for _, name := range names {
		normalized = append(normalized, strings.ToLower(name))
	}

	slices.Sort(normalized)

	return slices.Compact(normalized)
}

func listMembers(header http.Header, name string) []string {
	var members []string

	for _, value := range header.Values(name) {
		for _, member := range strings.Split(value, ",") {
			member = strings.TrimSpace(member)

			if member != "" {
				members = append(members, member)
			}
		}
	}

	return members
}
