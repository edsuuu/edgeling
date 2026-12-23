# edgeling

A self-hosted HTTP cache that sits in front of your site. One Go binary: HTTPS (files or ACME), RFC 9111 caching, purge by URL, tag or prefix, Prometheus metrics and multi-node clusters.

Only responses the origin marks with `s-maxage`, `max-age` or `Expires` are stored. Requests carrying headers edgeling does not know go straight to the origin unless you list them in `forward_headers` or `drop_headers`.

```sh
go build -trimpath -o edgeling ./cmd/edgeling
./edgeling check -c edgeling.toml
./edgeling run -c edgeling.toml
```

[Project page](https://edsuuu.github.io/edgeling/), in Portuguese. The full documentation is also in Portuguese: [README](README.md), [configuration](docs/configuracao.md), [known limits](README.md#limites-conhecidos). See `edgeling.example.toml` for a commented configuration.

Licensed under [Apache-2.0](LICENSE).
