<p align="center"><img src="logo.svg" width="96" alt="Kutu logo"></p>

# Kutu

**English** | [Türkçe](README.tr.md)

A container platform, managed from a web panel, that makes low-end x64 servers useful. Drag a zip file onto the panel and Kutu builds it, runs it, watches it and backs it up.

Written in Go. Uses **Podman** for containers and **Kopia** for backups.


## Contents

- [Features](#features)
- [Requirements](#requirements)
- [Installation](#installation)
- [Initial setup](#initial-setup)
- [Your first app](#your-first-app)
- [kutu.yaml reference](#kutuyaml-reference)
- [Passwords and environment variables](#passwords-and-environment-variables)
- [Templates](#templates)
- [Updating](#updating)
- [Backup and restore](#backup-and-restore)
- [Networking and domains](#networking-and-domains)
- [Security](#security)
- [Command line](#command-line)
- [Troubleshooting](#troubleshooting)
- [Known limitations](#known-limitations)
- [Development](#development)

## Features

**App management**
- Install from a zip: `kutu.yaml`, `Dockerfile` and code
- Multiple services in a single zip
- Health checks and automatic restart
- RAM, CPU and process limits
- Approval before updates; return to the previous version
- Scheduled tasks inside containers

**Panel**
- Live build output and live log (search, download)
- Tabbed, full-screen terminal in the browser
- CPU, RAM, disk and network graphs (up to 30 days)
- Webhook and email notifications
- 16 interface languages, light/dark theme, mobile friendly

**Data safety**
- Manual, daily and pre-publish Kopia backups
- Copies to an external folder and backup verification
- Online dumps for PostgreSQL and MariaDB
- Download an app as a single zip and install it on another server

**Networking**
- 1–8 replicas per service with TCP load balancing
- Domain-based routing, HTTPS and Let's Encrypt
- Ports are bound to the local address by default

## Requirements

| Requirement | Details |
|---|---|
| CPU | x64 |
| Distribution | Debian/Ubuntu, Fedora, Arch, openSUSE or Alpine are targeted |
| Service manager | systemd or OpenRC |
| Privileges | root |
| Build | Go 1.22 or newer (dependencies are in `vendor/`) |
| Tools | Podman (installed by the script), Kopia |

**Kopia** is installed automatically on Debian/Ubuntu only. On other distributions install it manually from [kopia.io](https://kopia.io), otherwise backups and updates will not work.

Development happens on WSL Ubuntu under Windows. Other distributions are targeted but have not been verified.

## Installation

```sh
git clone https://github.com/onurelmas/kutu.git
cd kutu
sudo apt update && sudo apt install -y golang-go
go build -o kutud .
sudo sh install.sh
sh deploy.sh
```

`install.sh` installs Podman, copies `kutud` to `/usr/local/bin` and starts the service. It does not touch your SSH settings or disks.

Running the script again on an installed system asks whether to keep or reset the settings. Resetting does not delete apps or backups.

The script's prompts and most console messages are in Turkish.

## Initial setup

`install.sh` opens the setup page for **15 minutes** when the panel is not set up yet.

1. Open `https://your-domain/installkutu` (on the server: `https://localhost:8443/installkutu`). With the built-in self-signed certificate the browser will warn you.
2. Choose the interface language and set a panel password (at least 8 characters).
3. Scan the QR code with an authenticator app. Two-step sign-in is mandatory.
4. Store the **recovery codes** and the **backup recovery key** somewhere outside the server.
5. Define an external backup folder in Settings.

After setup, `/installkutu` returns 404 and you sign in at the main address. If the 15 minutes run out, run `install.sh` again or `sudo kutud kurulum-ac`.

> **Warning:** while the window is open, **whoever reaches the page first owns the panel and therefore the server**. Finish setup immediately. If a new installation says it is already set up and you did not do it, upload nothing: reinstall the server, or at least run `sudo kutud sifirla`.

By default the panel listens only on `https://localhost:8443`. To use a domain before setup, put a reverse proxy in front of it and pass the `Host` header unchanged (nginx):

```nginx
location / {
    proxy_pass https://127.0.0.1:8443;
    proxy_set_header Host $host;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
}
```

Behind a reverse proxy the panel sees every visitor as `127.0.0.1`, so the IP allow list does not apply and the failed sign-in limit is shared by everyone. Without a domain you can use an SSH tunnel: `ssh -L 8443:localhost:8443 user@server`.

## Your first app

`ornek.zip` in the repository serves a small web page:

```
ornek.zip
├── kutu.yaml
├── Dockerfile
└── index.html
```

`kutu.yaml`:

```yaml
ad: merhaba
servisler:
  - ad: web
    port: 8000
    ram: 128m
    cpu: 0.5
    saglik: /
```

`Dockerfile`:

```dockerfile
FROM docker.io/library/python:3-alpine
WORKDIR /app
COPY index.html .
CMD ["python", "-m", "http.server", "8000"]
```

Drop the zip on the **Apps** screen, choose a name and port, review the permission list and approve it.

## kutu.yaml reference

The keys are Turkish words and must be written exactly as shown.

Top-level keys:

| Key | Description |
|---|---|
| `ad` | App name: lowercase letters, digits and hyphens; up to 31 characters |
| `servisler` | List of services |
| `env_dosyasi` | Set to `kalsin` to keep the `.env` file in the code |

Service keys:

| Key | Description |
|---|---|
| `ad` | Service name; same rules as above |
| `imaj` | Prebuilt image. If empty, the `Dockerfile` is built |
| `dizin` | Folder containing the `Dockerfile` (inside the zip) |
| `port` | Port the container listens on |
| `disport` | Port opened on the server. Defaults to `port`; 8443 is reserved for the panel |
| `ram` | RAM limit, e.g. `256m` (default 512m) |
| `cpu` | CPU limit, e.g. `0.5` |
| `surec` | Maximum number of processes (default 512) |
| `veri` | Persistent data folders (absolute paths inside the container) |
| `env` | Environment variables. An empty value means it must be entered in the panel |
| `saglik` | Health check path, e.g. `/` |
| `kapanma` | Seconds to wait when stopping |
| `dokum` | `postgres` or `mariadb`; requires a data folder |
| `adet` | Number of replicas (up to 8). Services with data folders cannot be replicated |
| `alan` | Domain to publish on ports 80/443 |
| `bagli` | Other apps whose network this service joins |
| `kisit` | Set to `gevsek` to remove security restrictions (not recommended) |

### Multi-service example

```yaml
ad: notes
servisler:
  - ad: db
    imaj: docker.io/library/postgres:17-alpine
    veri: [/var/lib/postgresql/data]
    env:
      POSTGRES_PASSWORD: ""
    dokum: postgres
  - ad: web
    dizin: web
    port: 8000
    disport: 8100
    saglik: /
    env:
      POSTGRES_PASSWORD: ""
```

Services start in the listed order and stop in reverse order. Services in the same app reach each other by service name (`db:5432`). The address of a service in another app linked with `bagli` is `kutu-<app>-<service>`.

A zip may be at most 500 MB when extracted.

## Passwords and environment variables

- Variables whose names contain `PASSWORD`, `PASSWD`, `SECRET`, `TOKEN`, `KEY`, `CREDENTIAL`, `DSN` or `DATABASE_URL`, or end in `_PWD`, are treated as passwords. They are removed from `kutu.yaml` and passed as Podman secrets.
- A `.env` file in the zip is read on upload and deleted from the code. The root `.env` applies to all services; one in a service folder applies only to that service.
- Values entered in the panel and non-empty values in `kutu.yaml` take precedence over `.env`.
- Files such as `.env.production` are not imported; you only get a warning.
- Passwords are **not encrypted** on disk; the files are readable by root only.

## Templates

Available under **Apps > Install from template**: **nginx**, **PostgreSQL**, **MariaDB** and **WordPress**.

WordPress comes installed with MariaDB, with the setup wizard disabled. The first start may take a minute. Do not change `MARIADB_PASSWORD` or `WORDPRESS_DB_PASSWORD` after installation, or the site will not be able to connect to its database.

## Updating

- The upload area on the **Apps** screen always installs a **new** app.
- **Update with zip** inside an app updates that app.

An update keeps the name, external port, domain, resource limits, replica count, links and variable values. Code, image, container port and health check come from the zip. If a service is renamed, its data is not moved.

If an updated version fails to start, code and data are rolled back. **Return to previous version** in the panel reverts the code only.

To update Kutu itself:

```sh
git pull
go build -o kutud .
sudo sh install.sh
```

After updating, fix any failing items under **Resources > Health**.

## Backup and restore

- Backups are taken manually, daily and before every publish.
- The local repository is in `/var/lib/kutu/yedekler`. It is on the same disk, so be sure to set up an **external backup**.
- Restoring brings back both code and data. You can also open a backup as a separate copy.

**If you lose the server:** install Kutu on a new machine, choose **I am moving from an old server** on the setup screen, enter the external backup folder and recovery key, then use **Backups > Restore all**.

**Download zip:** the app stops while it is being copied, then starts again. The zip can be installed on another x64 server.

> ⚠️ The downloaded zip is **not encrypted** and contains all data and passwords. Linked apps must be downloaded separately.

## Networking and domains

| Service | Default | Environment variable |
|---|---|---|
| Panel | `127.0.0.1:8443` | `KUTU_ADDR` |
| Domain HTTP | `:80` | `KUTU_WEB` |
| Domain HTTPS | `:443` | `KUTU_TLS` |

- App ports are opened on `127.0.0.1` by default. Use the app's network settings to expose them.
- Apps with `alan` set are **publicly reachable** on ports 80/443.
- Your own certificate: `/var/lib/kutu/sertifika/<domain>.crt` and `.key`.
- Let's Encrypt: `sudo kutud letsencrypt you@example.com` (use `kapat` to disable). Works with public domains only.

## Security

- Mandatory two-step sign-in and 8 single-use recovery codes
- Failed sign-in rate limiting and idle logout
- Re-verification for sensitive actions
- Permission list and approval before installing
- Reduced container capabilities and `no-new-privileges`
- Build limits: 1 GB RAM, 20 minutes, 5 GB disk
- Activity log
- Host (root) terminal disabled by default

> **Important:** Kutu is not designed to run code from people you do not trust. Containers and builds run as root.

## Command line

Kutu is meant to be managed from the panel; the console is for initial setup and recovery. Run commands with `sudo`.

| Command | Action |
|---|---|
| `kutud kurulum-ac` | Open the setup page for 15 minutes |
| `kutud sifirla` | Reset panel settings; apps and backups are kept |
| `kutud parola` | Change the panel password |
| `kutud liste` | List containers |
| `kutud yukle <zip>` | Install an app from a zip; asks you to approve permissions |
| `kutud guncelle <app> <zip>` | Update an app |
| `kutud baslat <app>` / `durdur <app>` | Start or stop |
| `kutud log <app>` | Show the latest log lines |
| `kutud sil <app>` | Delete an app |
| `kutud yedekle <app>` | Take a backup |
| `kutud yedekler <app>` | List backups |
| `kutud geri-yukle <app> <backup-id>` | Restore a backup |
| `kutud dis-hedef <folder>` | Set the external backup folder |
| `kutud anahtar` | Print the backup recovery key |
| `kutud dogrula` | Verify backups |
| `kutud kapat` / `ac` | Stop or start all apps |
| `kutud sistem-terminali ac\|kapat` | Enable or disable the host terminal |

## Troubleshooting

| Problem | Solution |
|---|---|
| Panel does not open | `sudo journalctl -u kutud -n 50` |
| App does not start | Check the live log in the app's details, or `sudo podman ps -a` |
| Not reachable from another computer | Open the port to the network in the app's network settings |
| Build was stopped | It may have exceeded the build limits |
| Lost password or phone | Sign in with a recovery code; if you have none, `sudo kutud sifirla` |

## Known limitations

- The network is open during builds.
- Running containers have no disk quota; the disk threshold only warns.
- `FROM` lines using variables or `--platform`, and `COPY --from` images, are not pinned by digest.
- Browser cookies are not separated by port; an app on another port of the same host can see the panel cookie.
- External backups can be deleted from the server. Periodically copy them to a second disk that you disconnect.
- Network isolation depends on support in the installed Podman version.
- Clean container shutdown is not guaranteed if WSL is stopped abruptly.
- Some messages appear in English or Turkish depending on the selected language.

## Development

```sh
go vet ./...
go test ./...
sh deploy.sh
```

`deploy.sh` checks, tests and builds the code, then restarts the service. If the panel does not come up, it returns to the previous version. Requires systemd.

| Path | Contents |
|---|---|
| `*.go` | Server code |
| `web/` | Panel interface; translations are in `web/i18n.js` |
| `sablon/` | WordPress and migration templates |
| `BELGE.md` | Recovery and troubleshooting notes (Turkish) |
| `PROJE.md` | Project notes and changelog (Turkish) |

Command, setting and file names in the source code are in Turkish.
