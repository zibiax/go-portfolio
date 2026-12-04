# go-portfolio

Source for my personal site, [evenbom.se](https://evenbom.se): a portfolio
that lists my GitHub projects, a small blog with an admin panel for writing
posts, and a terminal version of the site you can reach with `ssh evenbom.se`.

## Stack

- **Go** (standard library `net/http` + `html/template`) for the web server.
- **Svelte**, bundled with Rollup, for the project cards on the front page.
- **SQLite** ([modernc.org/sqlite](https://modernc.org/sqlite), pure Go, no cgo)
  for blog posts and admin sessions.
- **Goldmark** to render blog posts written in Markdown.
- **GitHub API** ([go-github](https://github.com/google/go-github)) for the project list.
- **Docker** images built for `linux/amd64` and `linux/arm64`.

## Features

- **Projects:** the front page loads your public, owned GitHub repositories
  from `GET /projects?page=N`. That endpoint returns 15 repos per page, newest
  push first, with a "Load more" button for the rest. Each page is cached in
  memory for 15 minutes. If GitHub fails, the last cached copy is served instead.
- **Blog:** published posts are listed at `/blog` and shown at `/blog/{slug}`.
- **Admin:** log in at `/login` to create, edit, publish/unpublish and delete
  posts at `/admin`. Sessions last 7 days and are stored hashed in the database.
- **SSH site:** a [charmbracelet/wish](https://github.com/charmbracelet/wish)
  TUI in the `ssh-site` submodule ([zibiax/ssh-portfolio](https://github.com/zibiax/ssh-portfolio)).

## Project layout

```
main.go               server setup, routes, GitHub projects + cache
blog.go               public blog and admin handlers
auth.go               login, logout, sessions
db.go                 SQLite schema and queries
templates/            HTML templates
static/               CSS, images, and the built JS bundle (static/js/)
svelte-components/    Svelte source for the project cards
ssh-site/             git submodule: the SSH TUI
```

## Configuration

The server reads these environment variables (see `.env.example`):

| Variable              | Purpose                                                                 |
| --------------------- | ----------------------------------------------------------------------- |
| `GITHUB_TOKEN`        | GitHub token used to list repositories. If unset, the project list is empty. |
| `ADMIN_USERNAME`      | Username for the admin login.                                           |
| `ADMIN_PASSWORD_HASH` | bcrypt hash of the admin password. If either admin var is unset, login always fails. |
| `BLOG_DB_PATH`        | Path to the SQLite file. Defaults to `data/blog.db` (`/app/data/blog.db` in Docker). |
| `COOKIE_SECURE`       | Optional. Set to `true` to always mark the session cookie `Secure`. Only needed if your reverse proxy doesn't send `X-Forwarded-Proto`. |

Generate the password hash with the built-in helper:

```sh
go run . -genhash 'your-password'
```

bcrypt hashes contain `$`. Docker Compose treats `$` in `.env` as the start of
a variable, so either wrap the value in single quotes
(`ADMIN_PASSWORD_HASH='$2a$10$...'`) or write each `$` as `$$`.

## Local development

Clone with the submodule (or run `git submodule update --init` in an existing clone):

```sh
git clone --recurse-submodules https://github.com/zibiax/go-portfolio.git
```

The Svelte frontend compiles to `static/js/bundle.js` and `bundle.css`. These
are build output (gitignored), so build them once, and again after any
frontend change:

```sh
cd svelte-components && npm install && npm run build   # or `npm run dev` to rebuild on save
```

Then, from the repo root, export the variables above and start the server:

```sh
go run .
```

The site runs at <http://localhost:5000>. The server doesn't load `.env` by
itself, so when running outside Docker export the variables in your shell
(for example `set -a; . ./.env; set +a`).

## Running with Docker

```sh
cp .env.example .env    # then fill it in
docker compose up -d --build
```

`docker-compose.yml` runs two services:

- `portfolio`: the web app on port 5000. The blog database is stored in `./data`.
  Put a reverse proxy in front of it for ports 80/443 and TLS.
- `ssh-site`: the SSH TUI, mapped to host port 22 so visitors can run
  `ssh evenbom.se`. See the next section before deploying it.

The Dockerfile builds the Svelte bundle and the Go binary in their own stages,
so you don't need Node or Go installed to build the image.

### Moving the admin SSH daemon off port 22

Only one process can bind port 22 on the host, so before deploying `ssh-site`,
move the real admin SSH daemon to another port on the production server:

1. Edit `/etc/ssh/sshd_config` and change `Port 22` to e.g. `Port 2222`.
2. Validate the config: `sudo sshd -t`.
3. Open the new port in the firewall / cloud security group (keep 22 open too, since `ssh-site` will use it).
4. Restart sshd (`sudo systemctl restart sshd`), then **in a new terminal, without closing your current session**, confirm `ssh -p 2222 <user>@evenbom.se` still works before disconnecting.
5. `docker compose up -d --build` to bring up `ssh-site` bound to port 22.
6. Confirm `ssh evenbom.se` opens the TUI, and admin access is now `ssh -p 2222 <user>@evenbom.se`.

`ssh-site`'s host key and `access.log` persist in the `./ssh-site-data` volume
(gitignored). Its listen address, host key path and access log path are
configurable with the `SSH_SITE_ADDR`, `SSH_SITE_HOST_KEY_PATH` and
`SSH_SITE_ACCESS_LOG` env vars (see `ssh-site/Dockerfile` for the defaults
used in Docker).

## CI

`.github/workflows/docker-image.yml` builds the image for `linux/amd64` and
`linux/arm64` on every push and pull request to `master`. Pushes to `master`
also publish it to Docker Hub as `zibax/go-portfolio:latest` and
`zibax/go-portfolio:<commit sha>`. This needs the `DOCKERHUB_USERNAME` and
`DOCKERHUB_TOKEN` repository secrets.

## Contact

Martin Evenbom · [martin@evenbom.se](mailto:martin@evenbom.se) ·
[evenbom.se](https://evenbom.se) · [GitHub](https://github.com/zibiax)
