# Custom TLS Certificates

It’s possible to use “real” TLS certificates issued by a CA rather than the local-development-oriented `mkcert` command.

1. Obtain a certificate and key from Let’s Encrypt or another source.
2. Install the certificate and key in your project’s `.ddev/custom_certs` directory.
   * The files should be named `<projectname>.crt` and `<projectname>.key`, for example `exampleproj.crt` and `exampleproj.key`.
3. Run [`ddev start`](../usage/commands.md#start) and verify using a browser that you’re using the right certificate.

## Let's Encrypt Certificates for Local Projects With Your Own Domain

If you own a domain, the DDEV router can get a Let's Encrypt certificate for each local project, with no mkcert CA involved. Browsers, `curl`, PHP, Node.js, Java, and Python then trust your sites with no extra setup, on the host and in containers, and on every teammate's machine.

Let's Encrypt can't reach a router that only listens on `127.0.0.1`, so the TLS challenge DDEV uses for [hosting](../topics/hosting.md) doesn't work here. The DNS-01 challenge doesn't need to reach your machine: Traefik proves that you control the domain by creating a TXT record through your DNS provider's API. Traefik supports [many DNS providers](https://go-acme.github.io/lego/dns/). The example below uses Cloudflare and the subdomain `ddev.example.com`.

All of this is global configuration in `$HOME/.ddev`. Nothing changes in your projects.

1. Point the subdomain and a wildcard under it to `127.0.0.1` with public DNS records. In Cloudflare, set both records to **DNS only**, because Cloudflare's proxy can't forward to `127.0.0.1`.

    | Type | Name                 | Content     |
    | ---- | -------------------- | ----------- |
    | A    | `ddev.example.com`   | `127.0.0.1` |
    | A    | `*.ddev.example.com` | `127.0.0.1` |

2. Create an API token that can edit DNS records for the zone. In Cloudflare, use the "Edit zone DNS" template, limited to the zone `example.com`.
3. Give the router the token in `$HOME/.ddev/router-compose.cloudflare.yaml`. The variable name depends on the provider:

    ```yaml
    services:
      ddev-router:
        environment:
          - CF_DNS_API_TOKEN=<token>
    ```

4. Replace the challenge of DDEV's `acme-tlsChallenge` resolver in `$HOME/.ddev/traefik/static_config.cloudflare.yaml`. The merge keeps keys from DDEV's base configuration, so `tlsChallenge: null` is needed to remove the TLS challenge. The `resolvers` make Traefik check the TXT record against public DNS rather than your local resolver.

    ```yaml
    certificatesResolvers:
      acme-tlsChallenge:
        acme:
          tlsChallenge: null
          dnsChallenge:
            provider: cloudflare
            resolvers:
              - "1.1.1.1:53"
              - "1.0.0.1:53"
    ```

5. Set the global configuration, then restart the router with [`ddev poweroff`](../usage/commands.md#poweroff), since [`ddev restart`](../usage/commands.md#restart) doesn't recreate it:

    ```bash
    ddev config global --use-letsencrypt --project-tld=ddev.example.com --router-bind-all-interfaces=false
    ddev poweroff
    ddev start
    ```

The first start of each new hostname takes 10–20 seconds longer while Traefik gets the certificate. Until then, Traefik serves its own default certificate. Traefik renews certificates on its own.

Check the result with `curl` without `-k`:

```bash
curl -sv -o /dev/null https://myproject.ddev.example.com/ 2>&1 | grep -E "issuer|verify"
```

### One Wildcard Certificate

By default every project hostname gets its own certificate. Every name then appears in public [Certificate Transparency](https://certificate.transparency.dev/) logs, and many projects or machines can reach the Let's Encrypt [limit](https://letsencrypt.org/docs/rate-limits/) of 50 certificates per registered domain per week. A wildcard certificate avoids both. Add a router that requests it, in `$HOME/.ddev/traefik/custom-global-config/wildcard-cert.yaml`:

```yaml
http:
  routers:
    wildcard-ddev-example-com:
      rule: Host(`ddev.example.com`)
      entryPoints:
        - http-443
      service: ping@internal
      tls:
        certResolver: acme-tlsChallenge
        domains:
          - main: "*.ddev.example.com"
            sans:
              - ddev.example.com
```

Traefik only requests a certificate for a hostname that no stored certificate covers, so projects started after the wildcard is stored use it. The first time the router starts with this file, Traefik requests the wildcard at the same time as the certificates for the projects being started, so those projects may still get their own certificates. A wildcard covers one label: `*.ddev.example.com` doesn't cover a nested hostname such as `pgadmin.myproject.ddev.example.com`, which still gets its own certificate.

### Limitations

* Mailpit's HTTPS route works with this setup in DDEV v1.26.0 and later. Earlier versions omit it whenever `use_letsencrypt` is on.
* Wildcard [`additional_hostnames`](../configuration/config.md#additional_hostnames) such as `*.foo` don't work with `use_letsencrypt`.
* [`additional_fqdns`](../configuration/config.md#additional_fqdns) outside your domain can't get a certificate this way.
* Getting and renewing certificates needs internet access. Once a certificate is stored, sites work offline as long as their names resolve.
* Some routers and DNS servers block public names that resolve to `127.0.0.1`, as described in [DNS rebinding](../usage/troubleshooting.md#dns-rebinding-prohibited-mostly-on-fritzbox-routers). This affects `ddev.site` in the same way.
* Each machine creates its own private key. Never share the key or `acme.json` between machines: Let's Encrypt revokes certificates whose key has been distributed.
* Traefik keeps the certificates in `acme.json` after you turn `use_letsencrypt` off, and keeps serving them for those hostnames. To go back to mkcert certificates, remove `$HOME/.ddev/traefik/static_config.cloudflare.yaml` and `router-compose.cloudflare.yaml`, run `ddev poweroff`, delete the stored certificates with `docker volume rm ddev-router-traefik`, and start your project again.
