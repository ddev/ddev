# Additional Project Hostnames

You can add hostnames to a project by editing its [config file](../configuration/config.md#additional_hostnames) or using the [`ddev config`](../usage/commands.md#config) command.

Use the `additional_hostnames` array in `.ddev/config.yaml`:

```yaml
name: mysite

additional_hostnames:
  - "extraname"
  - "fr.mysite"
  - "es.mysite"
  - "it.mysite"
  - "*.lotsofnames"
```

This configuration would result in working hostnames of `mysite.ddev.site`, `extraname.ddev.site`, `fr.mysite.ddev.site`, `es.mysite.ddev.site`, and `it.mysite.ddev.site`, with full HTTP and HTTPS URLs for each.

You could accomplish the same thing by running the `ddev config` command:

```bash
ddev config --additional-hostnames extraname,fr.mysite,es.mysite,it.mysite,*.lotsofnames
```

In addition, the wildcard `*.lotsofnames` will result in anything `*.lotsofnames.ddev.site` being recognized by the project. This works only if you’re connected to the internet, using `ddev.site` for your top-level-domain, and using DNS for name lookups. (These are all the defaults.)

## Using the Project Name in Hostnames

In DDEV v1.26.0+, `additional_hostnames` and `additional_fqdns` can use these variables, so you don't have to repeat the project name:

| Variable | Value
| -- | --
| `${DDEV_SITENAME}` or `${DDEV_PROJECT}` | Project name, like `mysite`
| `${DDEV_TLD}` | Top-level project domain, like `ddev.site`

```yaml
additional_hostnames:
  - admin.${DDEV_SITENAME}
  - public-${DDEV_SITENAME}
```

A project named `mysite` gets `admin.mysite.ddev.site` and `public-mysite.ddev.site`. This is useful when:

* You run several checkouts of a project, such as Git worktrees, with no `name` in `.ddev/config.yaml`. Each checkout gets its own hostnames.
* An add-on needs a hostname in any project. Set `ddev_version_constraint: '>= v1.26.0'` in the add-on's `install.yaml`, because earlier versions report an invalid hostname.

On the command line, use single quotes, or your shell replaces the variable before DDEV sees it:

```bash
ddev config --additional-hostnames='admin.${DDEV_SITENAME},public-${DDEV_SITENAME}'
```

In a one-line YAML list, quote each name: `additional_hostnames: ["admin.${DDEV_SITENAME}"]`.

## Hostnames for Other Servers

These hostnames all lead to the project's main site. To give another server its own hostname, such as Storybook or Vite in the `web` container, see [Using a Hostname Instead of a Port](customization-extendibility.md#using-a-hostname-instead-of-a-port). For a service in another container, see [Using a Hostname Without a Port](custom-compose-files.md#using-a-hostname-without-a-port).

## Additional FQDNs

**Although we recommend extreme care with this feature**, you can also provide `additional_fqdns` entries, which don't use the `.ddev.site` top-level domain. **This feature populates your hosts file with entries which may hide the real DNS entries on the internet, causing way too much head-scratching.**

**If you use a FQDN which is resolvable on the internet, you must use `use_dns_when_possible: false` or configure that with `ddev config --use-dns-when-possible=false`.**

```yaml
name: somename

additional_fqdns:
- example.com
- somesite.example.com
- ${DDEV_SITENAME}.example.com
```

This configuration would result in working FQDNs of `somename.ddev.site`, `example.com`, `somesite.example.com`, and `somename.example.com`.

!!!warning "Don’t use the same `additional_fqdns` or `additional_hostnames` in two different projects."

    If you see `ddev-router` status become unhealthy in [`ddev list`](../usage/commands.md#list), it’s most often a result of trying to use conflicting FQDNs in more than one project. `example.com` can only be assigned to one project, or it will break `ddev-router`.

!!!warning "May not work predictably everywhere."

    This may not work predictably on all systems. There are operating systems and machines where `/etc/hosts` may not be the first or only resolution technique, especially if the `additional_fqdns` you use is also in DNS.

!!!warning "Don’t override a real domain name!"

    If you use an `additional_fqdns` that exists on the internet (like `www.google.com`), your hosts file will override access to the original (internet) site, and you’ll be sad and confused that you can’t get to it.
