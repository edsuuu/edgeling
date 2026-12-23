package origin

import (
	"context"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"syscall"

	"github.com/edsuuu/edgeling/internal/config"
)

// Faixas que os métodos de netip.Addr não cobrem. As duas 64:ff9b são NAT64: levam um IPv4 dentro.
var blockedRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
}

func blocked(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")

	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsMulticast() || addr.IsUnspecified() {
		return true
	}

	return slices.ContainsFunc(blockedRanges, func(prefix netip.Prefix) bool { return prefix.Contains(addr) })
}

// dialControl roda depois do DNS, com o IP que será de fato conectado: trocar a resposta do DNS não o engana.
func dialControl(allowPrivate bool) func(network, address string, c syscall.RawConn) error {
	return func(_, address string, _ syscall.RawConn) error {
		if allowPrivate {
			return nil
		}

		target, err := netip.ParseAddrPort(address)

		if err != nil || blocked(target.Addr()) {
			return fmt.Errorf("%w: %s", ErrBlockedAddress, address)
		}

		return nil
	}
}

// ResolveWarning devolve "" ou a frase que avisa o operador, antes do primeiro 502, de que a origem não será alcançada.
// É aviso, não proteção: quem bloqueia é dialControl.
func ResolveWarning(ctx context.Context, site config.Site, lookup func(context.Context, string) ([]netip.Addr, error)) string {
	if allowsPrivate(site) {
		return ""
	}

	host := originHost(site)
	addresses, err := lookup(ctx, host)

	if err != nil {
		return fmt.Sprintf("site %s: a origem %s não resolve agora: %v", site.Hosts[0], host, err)
	}

	index := slices.IndexFunc(addresses, blocked)

	if index < 0 {
		return ""
	}

	return fmt.Sprintf(
		"site %s: a origem %s resolve para %s, endereço interno que o edgeling recusa com 502; use o IP em origin ou ligue allow_private_origin = true",
		site.Hosts[0], host, addresses[index],
	)
}

// allowsPrivate aceita também o IP escrito na configuração, que é intenção explícita do operador.
func allowsPrivate(site config.Site) bool {
	_, err := netip.ParseAddr(originHost(site))

	return site.AllowPrivateOrigin || err == nil
}

func originHost(site config.Site) string {
	origin, err := url.Parse(site.Origin)

	if err != nil {
		return ""
	}

	return origin.Hostname()
}
