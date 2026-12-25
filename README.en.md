# edgeling

A self-hosted HTTP cache that sits in front of your site. One Go binary: HTTPS (files or ACME), RFC 9111 caching, purge by URL, tag or prefix, Prometheus metrics and multi-node clusters.

![Four requests drawn as loops on a time scale: 129.7 ms on a miss, 0.8 ms on a hit, 128.9 ms after a purge and 127.7 ms on a bypass](docs/evidencias/design/dark-1440-dobra.png)

Measured on a single machine against a test origin that waits 120 ms. Median of 21 requests with `curl`.

Only responses the origin marks with `s-maxage`, `max-age` or `Expires` are stored. Requests carrying headers edgeling does not know go straight to the origin unless you list them in `forward_headers` or `drop_headers`.

```sh
go build -trimpath -o edgeling ./cmd/edgeling
./edgeling check -c edgeling.toml
./edgeling run -c edgeling.toml
```

[Project page](https://edsuuu.github.io/edgeling/), in Portuguese. The full documentation is also in Portuguese: [README](README.md), [configuration](docs/configuracao.md), [known limits](README.md#limites-conhecidos). See `edgeling.example.toml` for a commented configuration.

Licensed under [Apache-2.0](LICENSE).
